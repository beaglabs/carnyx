// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package vita49receiver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"

	"github.com/carnyx/carnyx/contract"
)

const maxDatagram = 64 << 10

type datagram struct {
	b    []byte
	from string
	at   time.Time
}

type udpReceiver struct {
	cfg  *Config
	set  receiver.Settings
	next consumer.Logs

	conn   net.PacketConn
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func (r *udpReceiver) listen() (net.PacketConn, error) {
	if r.cfg.MulticastGroup == "" {
		return net.ListenPacket("udp", r.cfg.Endpoint)
	}
	_, port, err := net.SplitHostPort(r.cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	group, err := net.ResolveUDPAddr("udp", net.JoinHostPort(r.cfg.MulticastGroup, port))
	if err != nil {
		return nil, err
	}
	var iface *net.Interface
	if r.cfg.MulticastIface != "" {
		if iface, err = net.InterfaceByName(r.cfg.MulticastIface); err != nil {
			return nil, err
		}
	}
	return net.ListenMulticastUDP("udp", iface, group)
}

func (r *udpReceiver) Start(_ context.Context, _ component.Host) error {
	conn, err := r.listen()
	if err != nil {
		return fmt.Errorf("vita49: listen: %w", err)
	}
	if uc, ok := conn.(*net.UDPConn); ok && r.cfg.ReadBufferBytes > 0 {
		if err := uc.SetReadBuffer(r.cfg.ReadBufferBytes); err != nil {
			r.set.Logger.Warn("could not set read buffer", zap.Error(err))
		}
	}
	r.conn = conn
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	ch := make(chan datagram, 1024)
	r.wg.Add(2)
	go r.read(ctx, ch)
	go r.process(ctx, ch)
	return nil
}

func (r *udpReceiver) Shutdown(context.Context) error {
	if r.cancel == nil {
		return nil
	}
	r.cancel()
	err := r.conn.Close()
	r.wg.Wait()
	return err
}

// read copies each datagram off the socket. It blocks when the processor is
// behind, so overload shows up as kernel drops and packet-count gaps.
func (r *udpReceiver) read(ctx context.Context, ch chan<- datagram) {
	defer r.wg.Done()
	buf := make([]byte, maxDatagram)
	for {
		n, from, err := r.conn.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			r.set.Logger.Warn("read failed", zap.Error(err))
			continue
		}
		d := datagram{b: append([]byte(nil), buf[:n]...), from: from.String(), at: time.Now()}
		select {
		case ch <- d:
		case <-ctx.Done():
			return
		}
	}
}

// process owns the mapper: every call to it happens on this goroutine.
func (r *udpReceiver) process(ctx context.Context, ch <-chan datagram) {
	defer r.wg.Done()
	m := newMapper(mapperConfig{
		SummaryInterval:  r.cfg.SummaryInterval,
		StreamTimeout:    r.cfg.StreamTimeout,
		DecodeErrorLimit: r.cfg.DecodeErrorLimit,
		MaxStreams:       r.cfg.MaxStreams,
		Artifact:         r.cfg.Artifact,
	})
	t := time.NewTicker(r.cfg.SummaryInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case d := <-ch:
			r.emit(ctx, m, m.Datagram(d.b, d.from, d.at))
		case now := <-t.C:
			r.emit(ctx, m, m.Tick(now))
		}
	}
}

func (r *udpReceiver) emit(ctx context.Context, m *mapper, events []contract.Event) {
	if len(events) == 0 {
		return
	}
	ld, err := contract.NewLogs(adapterName, adapterVersion, scopeName, events)
	if err == nil {
		err = r.next.ConsumeLogs(ctx, ld)
	}
	if err != nil {
		m.AddDropped(len(events))
		r.set.Logger.Warn("dropped events", zap.Int("count", len(events)), zap.Error(err))
	}
}
