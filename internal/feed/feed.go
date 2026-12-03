// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package feed reads raw data for receivers from network sockets, serial
// devices and growing files, as Chunks on one channel.
package feed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"
)

// Chunk is data read from one source.
type Chunk struct {
	B    []byte
	From string // the source: "tcp://host:port", "udp://peer", a file path
	At   time.Time
	// Offset is the byte offset of B in a file source, or -1 for a socket.
	Offset int64
	// Datagram is true when B is one whole UDP datagram.
	Datagram bool
	// Reset is true on the first chunk after a file was (re)opened from the start.
	Reset bool
}

// Config names one source.
//
//	tcp://host:port         connect, and reconnect after errors
//	tcp-listen://host:port  accept connections
//	udp://host:port         listen for datagrams
//	udp://group:port?iface=eth0  join a multicast group
//	serial:///dev/ttyUSB0   read a serial device (set its speed with stty)
//	file:///var/log/x.json  follow a growing file; a glob follows every match
type Config struct {
	Endpoint string `mapstructure:"endpoint"`
	// StartAt is "beginning" or "end" for files.
	StartAt string `mapstructure:"start_at"`
}

// Validate checks the endpoint's form.
func (c Config) Validate() error {
	u, err := url.Parse(c.Endpoint)
	if err != nil {
		return fmt.Errorf("endpoint %q: %w", c.Endpoint, err)
	}
	switch u.Scheme {
	case "tcp", "tcp-listen", "udp":
		if _, _, err := net.SplitHostPort(u.Host); err != nil {
			return fmt.Errorf("endpoint %q: %w", c.Endpoint, err)
		}
	case "serial", "file":
		if u.Path == "" {
			return fmt.Errorf("endpoint %q: no path", c.Endpoint)
		}
		if _, err := filepath.Match(u.Path, ""); err != nil {
			return fmt.Errorf("endpoint %q: %w", c.Endpoint, err)
		}
	default:
		return fmt.Errorf("endpoint %q: scheme must be tcp, tcp-listen, udp, serial or file", c.Endpoint)
	}
	if c.StartAt != "" && c.StartAt != "beginning" && c.StartAt != "end" {
		return fmt.Errorf("start_at must be beginning or end")
	}
	return nil
}

// Run reads c until ctx ends, sending chunks to out. Errors are logged and
// retried; Run returns only when ctx is done.
func Run(ctx context.Context, c Config, log *zap.Logger, out chan<- Chunk) {
	u, err := url.Parse(c.Endpoint)
	if err != nil {
		log.Error("bad endpoint", zap.Error(err))
		return
	}
	switch u.Scheme {
	case "tcp":
		retry(ctx, log, c.Endpoint, func() error { return dialTCP(ctx, u.Host, c.Endpoint, out) })
	case "tcp-listen":
		retry(ctx, log, c.Endpoint, func() error { return listenTCP(ctx, u.Host, out) })
	case "udp":
		retry(ctx, log, c.Endpoint, func() error { return listenUDP(ctx, u, out) })
	case "serial":
		retry(ctx, log, c.Endpoint, func() error { return readStream(ctx, u.Path, out) })
	case "file":
		tailGlob(ctx, u.Path, c.StartAt == "end", log, out)
	}
}

func retry(ctx context.Context, log *zap.Logger, what string, f func() error) {
	backoff := 500 * time.Millisecond
	for ctx.Err() == nil {
		start := time.Now()
		err := f()
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > 10*time.Second {
			backoff = 500 * time.Millisecond
		}
		log.Warn("feed interrupted, retrying", zap.String("endpoint", what), zap.Duration("in", backoff), zap.Error(err))
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func send(ctx context.Context, out chan<- Chunk, c Chunk) bool {
	select {
	case out <- c:
		return true
	case <-ctx.Done():
		return false
	}
}

func pump(ctx context.Context, r io.Reader, from string, out chan<- Chunk) error {
	buf := make([]byte, 64<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 && !send(ctx, out, Chunk{B: append([]byte(nil), buf[:n]...), From: from, At: time.Now(), Offset: -1}) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func closeOnDone(ctx context.Context, c io.Closer) func() {
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			c.Close()
		case <-done:
		}
	}()
	return func() { close(done) }
}

func dialTCP(ctx context.Context, addr, from string, out chan<- Chunk) error {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer closeOnDone(ctx, conn)()
	err = pump(ctx, conn, from, out)
	if err == nil || errors.Is(err, io.EOF) {
		return errors.New("connection closed")
	}
	return err
}

func listenTCP(ctx context.Context, addr string, out chan<- Chunk) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	defer closeOnDone(ctx, ln)()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer conn.Close()
			defer closeOnDone(ctx, conn)()
			_ = pump(ctx, conn, "tcp://"+conn.RemoteAddr().String(), out)
		}()
	}
}

func listenUDP(ctx context.Context, u *url.URL, out chan<- Chunk) error {
	var conn net.PacketConn
	host, port, _ := net.SplitHostPort(u.Host)
	if ip := net.ParseIP(host); ip != nil && ip.IsMulticast() {
		var iface *net.Interface
		if name := u.Query().Get("iface"); name != "" {
			var err error
			if iface, err = net.InterfaceByName(name); err != nil {
				return err
			}
		}
		uc, err := net.ListenMulticastUDP("udp", iface, &net.UDPAddr{IP: ip, Port: atoi(port)})
		if err != nil {
			return err
		}
		conn = uc
	} else {
		var err error
		if conn, err = net.ListenPacket("udp", u.Host); err != nil {
			return err
		}
	}
	defer conn.Close()
	defer closeOnDone(ctx, conn)()
	if uc, ok := conn.(*net.UDPConn); ok {
		_ = uc.SetReadBuffer(4 << 20)
	}
	buf := make([]byte, 64<<10)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			return err
		}
		if !send(ctx, out, Chunk{B: append([]byte(nil), buf[:n]...), From: "udp://" + from.String(), At: time.Now(), Offset: -1, Datagram: true}) {
			return nil
		}
	}
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func readStream(ctx context.Context, path string, out chan<- Chunk) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	defer closeOnDone(ctx, f)()
	err = pump(ctx, f, path, out)
	if err == nil || errors.Is(err, io.EOF) {
		return errors.New("device closed")
	}
	return err
}

type tailState struct {
	f      *os.File
	off    int64
	ino    os.FileInfo
	opened bool
}

// tailGlob follows every file matching pattern, polling every 250 ms. A file
// that shrinks or is replaced is read again from the start.
func tailGlob(ctx context.Context, pattern string, fromEnd bool, log *zap.Logger, out chan<- Chunk) {
	files := map[string]*tailState{}
	defer func() {
		for _, t := range files {
			if t.f != nil {
				t.f.Close()
			}
		}
	}()
	first := true
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	buf := make([]byte, 256<<10)
	for {
		matches, _ := filepath.Glob(pattern)
		sort.Strings(matches)
		present := map[string]bool{}
		for _, path := range matches {
			present[path] = true
			st, err := os.Stat(path)
			if err != nil || st.IsDir() {
				continue
			}
			ts := files[path]
			if ts == nil {
				ts = &tailState{}
				files[path] = ts
				if first && fromEnd {
					ts.off = st.Size()
				}
			}
			if ts.f != nil && (st.Size() < ts.off || !os.SameFile(st, ts.ino)) {
				ts.f.Close()
				*ts = tailState{}
			}
			if ts.f == nil {
				f, err := os.Open(path)
				if err != nil {
					log.Debug("open", zap.String("file", path), zap.Error(err))
					continue
				}
				ts.f, ts.ino, ts.opened = f, st, ts.off == 0
			}
			for st.Size() > ts.off {
				n, err := ts.f.ReadAt(buf, ts.off)
				if n > 0 {
					c := Chunk{B: append([]byte(nil), buf[:n]...), From: path, At: time.Now(), Offset: ts.off, Reset: ts.opened}
					ts.opened = false
					if !send(ctx, out, c) {
						return
					}
					ts.off += int64(n)
				}
				if err != nil {
					break
				}
			}
		}
		for path, ts := range files {
			if !present[path] {
				if ts.f != nil {
					ts.f.Close()
				}
				delete(files, path)
			}
		}
		first = false
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// SourceName is a short stable name for a source string, used as a source
// id: the endpoint for sockets, the path for files.
func SourceName(from string) string { return strings.TrimPrefix(from, "file://") }
