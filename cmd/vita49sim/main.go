// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

// Command vita49sim streams a simulated VITA 49 radio over UDP and can record
// the same samples as SigMF. See internal/sim.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/carnyx/carnyx/internal/sim"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "vita49sim:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("vita49sim", flag.ContinueOnError)
	target := fs.String("target", "127.0.0.1:4991", "UDP host:port to send to")
	stream := fs.String("stream", "0x2a", "stream ID (decimal or 0x hex)")
	rate := fs.Float64("rate", 1e6, "sample rate in samples/s")
	spp := fs.Int("samples-per-packet", 1000, "samples per data packet")
	ctxEvery := fs.Duration("context-every", 100*time.Millisecond, "context packet interval")
	retune := fs.Duration("retune-every", 5*time.Second, "retune interval (0 disables)")
	freqs := fs.String("freqs", "2.40e9,2.45e9,2.48e9", "comma-separated RF frequencies in Hz")
	record := fs.String("record", "", "directory to write a SigMF recording into")
	duration := fs.Duration("duration", 0, "how long to run (0 = until interrupted)")
	pps := fs.Int("pps", 0, "pace data packets at this rate instead of -rate (benchmarks)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	sid, err := strconv.ParseUint(*stream, 0, 32)
	if err != nil {
		return fmt.Errorf("-stream: %w", err)
	}
	var fl []float64
	for _, f := range strings.Split(*freqs, ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
		if err != nil {
			return fmt.Errorf("-freqs: %w", err)
		}
		fl = append(fl, v)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	st, err := sim.Run(ctx, sim.Options{
		Target: *target, StreamID: uint32(sid), SampleRate: *rate, SamplesPerPacket: *spp,
		ContextEvery: *ctxEvery, RetuneEvery: *retune, Duration: *duration, Freqs: fl,
		RecordDir: *record, PacketsPerSecond: *pps,
	})
	fmt.Fprintf(os.Stderr, "vita49sim: sent %d data, %d context packets (%d tunes), %d send errors\n",
		st.DataPackets, st.ContextPackets, st.ContextChanges, st.SendErrors)
	return err
}
