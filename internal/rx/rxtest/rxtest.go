// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package rxtest runs golden vectors through a stream receiver's mapper.
package rxtest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/contract/vectortest"
	"github.com/beaglabs/carnyx/internal/feed"
	"github.com/beaglabs/carnyx/internal/rx"
)

// Meta describes how a case's input is fed: in chunks of ChunkBytes (or as
// datagrams split on 4-byte big-endian length prefixes when Datagrams), each
// StepNS after the last starting at StartUnixNano, with a Tick after the
// chunk indexes in TicksAfter, and a final Tick at the end when FinalTick.
type Meta struct {
	From          string `json:"from"`
	ChunkBytes    int    `json:"chunk_bytes"`
	Datagrams     bool   `json:"datagrams"`
	Lines         bool   `json:"lines"`
	StartUnixNano int64  `json:"start_unix_nano"`
	StepNS        int64  `json:"step_ns"`
	TicksAfter    []int  `json:"ticks_after"`
	FinalTickNS   int64  `json:"final_tick_ns"`
	FileOffsets   bool   `json:"file_offsets"`
}

// Run feeds every case under dir (input file named input) to a fresh mapper.
func Run(t *testing.T, dir, input string, adapter string, newMapper func(t *testing.T, caseDir string) rx.Mapper) {
	vectortest.Run(t, dir, func(t *testing.T, caseDir string) plog.Logs {
		meta := Meta{From: "tcp://sensor:1", ChunkBytes: 1 << 20, StartUnixNano: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC).UnixNano(), StepNS: int64(time.Second)}
		if raw, err := os.ReadFile(filepath.Join(caseDir, "meta.json")); err == nil {
			if err := json.Unmarshal(raw, &meta); err != nil {
				t.Fatal(err)
			}
		}
		in, err := os.ReadFile(filepath.Join(caseDir, input))
		if err != nil {
			t.Fatal(err)
		}
		m := newMapper(t, caseDir)
		var chunks [][]byte
		switch {
		case meta.Datagrams:
			for len(in) >= 4 {
				n := int(in[0])<<24 | int(in[1])<<16 | int(in[2])<<8 | int(in[3])
				chunks = append(chunks, in[4:4+n])
				in = in[4+n:]
			}
		case meta.Lines:
			start := 0
			for i, c := range in {
				if c == '\n' {
					chunks = append(chunks, in[start:i+1])
					start = i + 1
				}
			}
			if start < len(in) {
				chunks = append(chunks, in[start:])
			}
		default:
			for len(in) > 0 {
				n := min(meta.ChunkBytes, len(in))
				chunks = append(chunks, in[:n])
				in = in[n:]
			}
		}
		var events []contract.Event
		var off int64
		now := time.Unix(0, meta.StartUnixNano).UTC()
		for i, c := range chunks {
			now = time.Unix(0, meta.StartUnixNano+int64(i)*meta.StepNS).UTC()
			ch := feed.Chunk{B: c, From: meta.From, At: now, Offset: -1, Datagram: meta.Datagrams}
			if meta.FileOffsets {
				ch.Offset = off
			}
			off += int64(len(c))
			events = append(events, m.Chunk(ch)...)
			if slices.Contains(meta.TicksAfter, i) {
				events = append(events, m.Tick(now)...)
			}
		}
		if meta.FinalTickNS > 0 {
			events = append(events, m.Tick(now.Add(time.Duration(meta.FinalTickNS)))...)
		}
		ld, err := contract.Build(contract.Adapter{Name: adapter, Version: "test", Scope: "test"}, events)
		if err != nil {
			t.Fatal(err)
		}
		return ld
	})
}
