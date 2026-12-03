// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

// Command rfbench measures source-to-backend latency and loss of VITA 49
// context-change events through a running Carnyx Collector. It streams
// simulated VITA 49 at each packet rate (retuning every 50 ms), receives the
// Collector's OTLP/HTTP output, and reports per rate: tunes sent, events
// received, events lost, and p50/p95/p99/max latency.
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/carnyx/carnyx/bench"
	"github.com/carnyx/carnyx/internal/sim"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "rfbench:", err)
		os.Exit(1)
	}
}

func run() error {
	target := flag.String("collector-udp", "127.0.0.1:4991", "Collector vita49 receiver address")
	sinkAddr := flag.String("sink", "127.0.0.1:4320", "address for the OTLP/HTTP sink the Collector exports to")
	rates := flag.String("pps", "1000,10000,50000", "comma-separated data packet rates")
	duration := flag.Duration("duration", 30*time.Second, "time per rate")
	drain := flag.Duration("drain", 5*time.Second, "wait after each rate for in-flight events")
	spp := flag.Int("samples-per-packet", 256, "samples per data packet (4 bytes each)")
	out := flag.String("out", "", "write the markdown results here as well as stdout")
	flag.Parse()

	sink := bench.NewSink()
	ln, err := net.Listen("tcp", *sinkAddr)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/logs", sink)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	var b strings.Builder
	fmt.Fprintf(&b, "Run %s on %s/%s, %d CPUs; %s per rate, %d samples (%d B payload) per packet, retune every 50 ms.\n\n",
		time.Now().UTC().Format(time.RFC3339), runtime.GOOS, runtime.GOARCH, runtime.NumCPU(),
		*duration, *spp, *spp*4)
	b.WriteString("| Data packets/s | Packets sent | Send errors | Tunes sent | Events received | Lost | p50 | p95 | p99 | max |\n")
	b.WriteString("|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")

	for i, r := range strings.Split(*rates, ",") {
		pps, err := strconv.Atoi(strings.TrimSpace(r))
		if err != nil || pps <= 0 {
			return fmt.Errorf("bad rate %q", r)
		}
		sid := uint32(0xb0000 + i)
		fmt.Fprintf(os.Stderr, "rfbench: %d packets/s for %s...\n", pps, *duration)
		st, err := sim.Run(context.Background(), sim.Options{
			Target: *target, StreamID: sid, SampleRate: float64(pps * *spp), SamplesPerPacket: *spp,
			ContextEvery: 50 * time.Millisecond, RetuneEvery: 50 * time.Millisecond,
			Duration: *duration, Freqs: []float64{2.40e9, 2.45e9, 2.48e9}, PacketsPerSecond: pps,
		})
		if err != nil {
			return err
		}
		time.Sleep(*drain)
		lat := sink.Stats(sim.StreamName(sid))
		fmt.Fprintf(&b, "| %d | %d | %d | %d | %d | %d | %s | %s | %s | %s |\n",
			pps, st.DataPackets, st.SendErrors, st.ContextChanges, lat.Count, st.ContextChanges-int64(lat.Count),
			ms(lat.P50), ms(lat.P95), ms(lat.P99), ms(lat.Max))
	}

	fmt.Print(b.String())
	if *out != "" {
		if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
			return err
		}
		return os.WriteFile(*out, []byte(b.String()), 0o644)
	}
	return nil
}

func ms(d time.Duration) string { return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond)) }
