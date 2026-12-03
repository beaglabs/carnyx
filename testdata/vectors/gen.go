// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

//go:build ignore

// gen writes the inputs of the golden vectors for the gnss, ais, adsb,
// radar, cyber and acoustic receivers from internal/scenario.
// Run from the repository root: go run testdata/vectors/gen.go
package main

import (
	"encoding/binary"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/beaglabs/carnyx/internal/scenario"
)

var t0 = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// writeCase writes input and meta.json under testdata/vectors/<format>/<name>.
func writeCase(format, name, input string, data []byte, meta map[string]any) {
	dir := filepath.Join("testdata", "vectors", format, name)
	must(os.MkdirAll(dir, 0o755))
	must(os.WriteFile(filepath.Join(dir, input), data, 0o644))
	if meta != nil {
		b, err := json.MarshalIndent(meta, "", "  ")
		must(err)
		must(os.WriteFile(filepath.Join(dir, "meta.json"), append(b, '\n'), 0o644))
	}
}

// datagrams length-prefixes each part, so the runner feeds them one by one.
func datagrams(parts [][]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = binary.BigEndian.AppendUint32(out, uint32(len(p)))
		out = append(out, p...)
	}
	return out
}

func every(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func gnssEpochs(g scenario.GNSS, n int) [][]byte {
	var parts [][]byte
	for i := range n {
		parts = append(parts, g.Epoch(time.Duration(i)*time.Second))
	}
	return parts
}

func main() {
	base := scenario.GNSS{Start: t0, Lat: 36.9466, Lon: -76.3290, AltM: 12, SpeedKt: 8, CourseDeg: 90}
	gm := func(n int, ticks []int) map[string]any {
		return map[string]any{"from": "tcp://gnss-1:2947", "datagrams": true, "start_unix_nano": t0.UnixNano(), "step_ns": int64(time.Second), "ticks_after": ticks}
	}

	g := base
	g.NMEA = true
	writeCase("nmea0183", "fix-and-signal", "input.bin", datagrams(gnssEpochs(g, 3)), gm(3, []int{2}))
	g.JamFrom, g.JamUntil = 6*time.Second, 14*time.Second
	writeCase("nmea0183", "cn0-jamming", "input.bin", datagrams(gnssEpochs(g, 20)), gm(20, every(20)))
	bad := scenario.GNSS{Start: t0, Lat: 36.9466, Lon: -76.3290, NMEA: true}.Epoch(0)
	bad = append(bad, []byte("$GPGGA,120001.00,3656.7960,N,07619.7400,W,1,08,0.9,12.0,M,-33.9,M,,*00\r\nnoise\x00\x01$GPGSV,1\r\n")...)
	writeCase("nmea0183", "bad-checksum", "input.bin", datagrams([][]byte{bad}), gm(1, []int{0}))

	u := base
	u.UBX = true
	writeCase("ubx", "pvt-fix", "input.bin", datagrams(gnssEpochs(u, 3)), gm(3, []int{2}))
	u.JamFrom, u.JamUntil = 4*time.Second, 8*time.Second
	writeCase("ubx", "jamming-monrf", "input.bin", datagrams(gnssEpochs(u, 12)), gm(12, []int{11}))
	u.JamFrom, u.JamUntil = 0, 0
	u.SpoofFrom, u.SpoofUntil = 3*time.Second, 9*time.Second
	writeCase("ubx", "spoofing", "input.bin", datagrams(gnssEpochs(u, 12)), gm(12, []int{11}))
	mixed := base
	mixed.UBX, mixed.NMEA = true, true
	stream := []byte{}
	for _, p := range gnssEpochs(mixed, 2) {
		stream = append(stream, p...)
	}
	// Split at odd sizes so sentences and frames straddle chunks.
	writeCase("ubx", "mixed-stream", "input.bin", stream, map[string]any{"from": "serial:///dev/ttyACM0", "chunk_bytes": 37, "start_unix_nano": t0.UnixNano(), "step_ns": int64(10 * time.Millisecond), "final_tick_ns": int64(time.Second)})

	moreVectors()
}
