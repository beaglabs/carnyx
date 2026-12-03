// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Command carnyxsim feeds the Carnyx receivers from internal/scenario, in
// real time, for demos and end-to-end tests:
//
//	carnyxsim all -dir demo/out/domains     # everything below, at once
//	carnyxsim gnss -listen 127.0.0.1:2947   # NMEA + UBX over TCP; jammed 60–90 s, spoofed 120–150 s
//	carnyxsim ais -target 127.0.0.1:10110   # AIVDM over UDP
//	carnyxsim adsb -listen 127.0.0.1:30003  # SBS-1 BaseStation over TCP
//	carnyxsim radar -target 127.0.0.1:8600  # ASTERIX CAT 034/048/062 over UDP
//	carnyxsim cyber -dir DIR                # eve.json, Zeek logs and rotating pcaps in DIR
//	carnyxsim acoustic -dir DIR             # a hydrophone recording and its Raven table in DIR
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"time"

	"github.com/beaglabs/carnyx/internal/scenario"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	dir := fs.String("dir", "demo/out/domains", "where cyber and acoustic files are written")
	gnssAddr := fs.String("gnss", "127.0.0.1:2947", "GNSS TCP listen address")
	aisAddr := fs.String("ais", "127.0.0.1:10110", "AIS UDP target")
	adsbAddr := fs.String("adsb", "127.0.0.1:30003", "SBS-1 TCP listen address")
	radarAddr := fs.String("radar", "127.0.0.1:8600", "ASTERIX UDP target")
	listen := fs.String("listen", "", "listen address (gnss, adsb)")
	target := fs.String("target", "", "UDP target (ais, radar)")
	duration := fs.Duration("duration", 0, "stop after this long (0: until interrupted)")
	_ = fs.Parse(os.Args[2:])
	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
	}
	pick := func(flagVal, def string) string {
		if flagVal != "" {
			return flagVal
		}
		return def
	}
	start := time.Now().UTC().Truncate(time.Second)
	run := map[string]func(){
		"gnss":     func() { check(gnss(ctx, pick(*listen, *gnssAddr), start)) },
		"ais":      func() { check(ais(ctx, pick(*target, *aisAddr), start)) },
		"adsb":     func() { check(adsb(ctx, pick(*listen, *adsbAddr), start)) },
		"radar":    func() { check(radar(ctx, pick(*target, *radarAddr), start)) },
		"cyber":    func() { check(cyber(ctx, filepath.Join(*dir, "cyber"), start)) },
		"acoustic": func() { check(acoustic(ctx, filepath.Join(*dir, "acoustic"), start)) },
	}
	if os.Args[1] == "all" {
		var wg sync.WaitGroup
		for _, f := range run {
			wg.Add(1)
			go func() { defer wg.Done(); f() }()
		}
		wg.Wait()
		return
	}
	f, ok := run[os.Args[1]]
	if !ok {
		usage()
	}
	f()
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: carnyxsim all|gnss|ais|adsb|radar|cyber|acoustic [flags]")
	os.Exit(2)
}

func check(err error) {
	if err != nil && err != context.Canceled && err != context.DeadlineExceeded {
		fmt.Fprintln(os.Stderr, "carnyxsim:", err)
		os.Exit(1)
	}
}

// every calls f(i) at start + i·period until ctx ends.
func every(ctx context.Context, period time.Duration, f func(i int) error) error {
	t := time.NewTicker(period)
	defer t.Stop()
	for i := 0; ; i++ {
		if err := f(i); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// broadcast serves the same byte stream to every TCP client.
type broadcast struct {
	mu    sync.Mutex
	conns map[net.Conn]bool
}

func serve(ctx context.Context, addr string) (*broadcast, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	b := &broadcast{conns: map[net.Conn]bool{}}
	go func() { <-ctx.Done(); ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			b.mu.Lock()
			b.conns[c] = true
			b.mu.Unlock()
		}
	}()
	return b, nil
}

func (b *broadcast) send(p []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.conns {
		c.SetWriteDeadline(time.Now().Add(time.Second))
		if _, err := c.Write(p); err != nil {
			c.Close()
			delete(b.conns, c)
		}
	}
}

func gnss(ctx context.Context, addr string, start time.Time) error {
	b, err := serve(ctx, addr)
	if err != nil {
		return err
	}
	g := scenario.GNSS{Start: start, Lat: 36.9466, Lon: -76.3290, AltM: 12, SpeedKt: 8, CourseDeg: 90, NMEA: true, UBX: true,
		JamFrom: 60 * time.Second, JamUntil: 90 * time.Second, SpoofFrom: 120 * time.Second, SpoofUntil: 150 * time.Second}
	return every(ctx, time.Second, func(i int) error {
		b.send(g.Epoch(time.Duration(i%180) * time.Second))
		return nil
	})
}

func udp(addr string) (net.Conn, error) { return net.Dial("udp", addr) }

func ais(ctx context.Context, addr string, start time.Time) error {
	c, err := udp(addr)
	if err != nil {
		return err
	}
	defer c.Close()
	ships := scenario.Harbor()
	return every(ctx, time.Second, func(i int) error {
		if s := scenario.AIS(start, ships, time.Duration(i)*time.Second); s != "" {
			_, _ = c.Write([]byte(s))
		}
		return nil
	})
}

func adsb(ctx context.Context, addr string, start time.Time) error {
	b, err := serve(ctx, addr)
	if err != nil {
		return err
	}
	planes := scenario.Airspace()
	return every(ctx, time.Second, func(i int) error {
		b.send([]byte(scenario.SBS(start, planes, time.Duration(i)*time.Second)))
		return nil
	})
}

func radar(ctx context.Context, addr string, start time.Time) error {
	c, err := udp(addr)
	if err != nil {
		return err
	}
	defer c.Close()
	r := scenario.NorfolkRadar(start)
	return every(ctx, time.Duration(r.RotationS*float64(time.Second)), func(i int) error {
		dgs, _ := r.Turn(i)
		for _, d := range dgs {
			_, _ = c.Write(d)
		}
		return nil
	})
}

func appendFile(path, s string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(s)
	return err
}

// cyber writes a second of EVE and Zeek logs each second, and a new
// capture file every 20 seconds.
func cyber(ctx context.Context, dir string, start time.Time) error {
	zeekDir, capDir := filepath.Join(dir, "zeek"), filepath.Join(dir, "pcap")
	for _, d := range []string{zeekDir, capDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return every(ctx, time.Second, func(i int) error {
		n := scenario.Network{Start: start.Add(time.Duration(i) * time.Second)}
		if err := appendFile(filepath.Join(dir, "eve.json"), scenario.Network{Start: start}.EVERange(i, i+1)); err != nil {
			return err
		}
		if err := appendFile(filepath.Join(zeekDir, "conn.log"), n.ZeekConnJSON(1)); err != nil {
			return err
		}
		if i%10 == 0 {
			if err := appendFile(filepath.Join(zeekDir, "ssl.log"), scenario.Network{Start: n.Start}.ZeekSSLJSON()); err != nil {
				return err
			}
		}
		if i == 3 {
			if err := os.WriteFile(filepath.Join(zeekDir, "notice.log"), []byte(scenario.Network{Start: start}.ZeekNoticeTSV()), 0o644); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(zeekDir, "weird.log"), []byte(scenario.Network{Start: start}.ZeekWeirdTSV()), 0o644); err != nil {
				return err
			}
		}
		if i%20 == 0 {
			name := filepath.Join(capDir, fmt.Sprintf("enclave-%s.pcap", n.Start.Format("20060102T150405Z")))
			return os.WriteFile(name, n.Capture(200), 0o644)
		}
		return nil
	})
}

// acoustic writes the hydrophone recording after 10 s (as a recorder that
// patches its header on close would), then the analyst's selection table.
func acoustic(ctx context.Context, dir string, start time.Time) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	h := scenario.Hydrophone{Start: start, Rate: 8000, Seconds: 9}
	return every(ctx, time.Second, func(i int) error {
		switch i {
		case 10:
			return os.WriteFile(filepath.Join(dir, "H1.wav"), h.Recording(), 0o644)
		case 25:
			return os.WriteFile(filepath.Join(dir, "H1.Table.1.selections.txt"), []byte(h.Selections("H1.wav")), 0o644)
		}
		return nil
	})
}

