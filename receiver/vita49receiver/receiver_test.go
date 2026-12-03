// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package vita49receiver

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/receiver/receivertest"
)

func startReceiver(t *testing.T, cfg *Config, next consumer.Logs) *udpReceiver {
	t.Helper()
	f := NewFactory()
	r, err := f.CreateLogs(context.Background(), receivertest.NewNopSettings(f.Type()), cfg, next)
	require.NoError(t, err)
	require.NoError(t, r.Start(context.Background(), componenttest.NewNopHost()))
	t.Cleanup(func() { _ = r.Shutdown(context.Background()) })
	return r.(*udpReceiver)
}

func localCfg() *Config {
	c := NewFactory().CreateDefaultConfig().(*Config)
	c.Endpoint = "127.0.0.1:0"
	c.SummaryInterval = 100 * time.Millisecond
	return c
}

func send(t *testing.T, addr net.Addr, b []byte) {
	t.Helper()
	conn, err := net.Dial("udp", addr.String())
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.Write(b)
	require.NoError(t, err)
}

type record struct {
	name     string
	sourceID string
	body     map[string]any
}

func records(sink *consumertest.LogsSink) []record {
	var out []record
	for _, ld := range sink.AllLogs() {
		for _, rl := range ld.ResourceLogs().All() {
			for _, sl := range rl.ScopeLogs().All() {
				for _, lr := range sl.LogRecords().All() {
					id, _ := lr.Attributes().Get("rf.source.id")
					out = append(out, record{lr.EventName(), id.Str(), lr.Body().Map().AsRaw()})
				}
			}
		}
	}
	return out
}

func find(sink *consumertest.LogsSink, name string) *record {
	for _, r := range records(sink) {
		if r.name == name {
			return &r
		}
	}
	return nil
}

func TestReceivesContextChange(t *testing.T) {
	sink := new(consumertest.LogsSink)
	r := startReceiver(t, localCfg(), sink)
	send(t, r.conn.LocalAddr(), ctxDatagram(t, 0x2a, t0, false, tuneA))
	require.Eventually(t, func() bool { return find(sink, "vita49.context_change") != nil }, 3*time.Second, 10*time.Millisecond)
	rec := find(sink, "vita49.context_change")
	assert.Equal(t, "0x0000002a", rec.sourceID)
	assert.Equal(t, "127.0.0.1", must(net.SplitHostPort(rec.body["sender"].(string))))

	rl := sink.AllLogs()[0].ResourceLogs().At(0)
	v, _ := rl.Resource().Attributes().Get("rf.adapter.name")
	assert.Equal(t, "vita49receiver", v.Str())
}

func must(host, _ string, err error) string {
	if err != nil {
		panic(err)
	}
	return host
}

func TestSummaryEmitted(t *testing.T) {
	sink := new(consumertest.LogsSink)
	r := startReceiver(t, localCfg(), sink)
	for i := range 3 {
		send(t, r.conn.LocalAddr(), dataPacket(t, 0x10, uint8(i), t0))
	}
	require.Eventually(t, func() bool { return find(sink, "vita49.stream_summary") != nil }, 3*time.Second, 10*time.Millisecond)
	total := int64(0)
	for _, rec := range records(sink) {
		if rec.name == "vita49.stream_summary" {
			total += rec.body["packets"].(int64)
		}
	}
	assert.EqualValues(t, 3, total)
}

func TestShutdownClosesSocket(t *testing.T) {
	f := NewFactory()
	r, err := f.CreateLogs(context.Background(), receivertest.NewNopSettings(f.Type()), localCfg(), new(consumertest.LogsSink))
	require.NoError(t, err)
	require.NoError(t, r.Start(context.Background(), componenttest.NewNopHost()))
	addr := r.(*udpReceiver).conn.LocalAddr().String()
	require.NoError(t, r.Shutdown(context.Background()))
	pc, err := net.ListenPacket("udp", addr)
	require.NoError(t, err)
	pc.Close()
}

func TestShutdownWithoutStart(t *testing.T) {
	f := NewFactory()
	r, err := f.CreateLogs(context.Background(), receivertest.NewNopSettings(f.Type()), localCfg(), new(consumertest.LogsSink))
	require.NoError(t, err)
	assert.NoError(t, r.Shutdown(context.Background()))
}

func TestStartFailsOnBusyPort(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	defer pc.Close()
	cfg := localCfg()
	cfg.Endpoint = pc.LocalAddr().String()
	f := NewFactory()
	r, err := f.CreateLogs(context.Background(), receivertest.NewNopSettings(f.Type()), cfg, new(consumertest.LogsSink))
	require.NoError(t, err)
	assert.Error(t, r.Start(context.Background(), componenttest.NewNopHost()))
}

func TestConsumerErrorCountedAsDropped(t *testing.T) {
	sink := new(consumertest.LogsSink)
	var failed atomic.Bool
	next, err := consumer.NewLogs(func(ctx context.Context, ld plog.Logs) error {
		lr := ld.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0)
		if lr.EventName() == "vita49.context_change" && !failed.Swap(true) {
			return errors.New("backend down")
		}
		return sink.ConsumeLogs(ctx, ld)
	})
	require.NoError(t, err)
	r := startReceiver(t, localCfg(), next)
	send(t, r.conn.LocalAddr(), ctxDatagram(t, 0x2a, t0, false, tuneA))
	require.Eventually(t, func() bool {
		rec := find(sink, "vita49.stream_summary")
		return rec != nil && rec.body["dropped_events"] == int64(1)
	}, 3*time.Second, 10*time.Millisecond)
}
