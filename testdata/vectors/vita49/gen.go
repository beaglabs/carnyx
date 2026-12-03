// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

//go:build ignore

// gen writes the input.bin and meta.json of each vita49 golden vector.
// Run from the repository root: go run testdata/vectors/vita49/gen.go
package main

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/carnyx/carnyx/formats/vita49"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// handData is the hand-written data packet from formats/vita49/packet_test.go.
const handData = "1C630009 0000002A 00FFFFFA 00010002 6955B900 00000074 6A528800 DEADBEEF 00000000"

// handContext is the hand-written context packet from context_test.go.
const handContext = "4000000A 0000002A A9200000 00001312 D0000000 0008F0D1 80000000 0000FB00 000017D7 84000000"

func fromHex(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	must(err)
	return b
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func ctx(sid uint32, count uint8, at time.Time, change bool, fields map[string]any) []byte {
	payload, err := vita49.EncodeContextPayload(vita49.Context{ChangeIndicator: change, Fields: fields})
	must(err)
	b, err := vita49.Encode(vita49.Packet{
		Header:   vita49.Header{Type: vita49.IFContext, TSI: vita49.TSIUTC, TSF: vita49.TSFRealTime, Count: count},
		StreamID: sid, HasStreamID: true,
		IntegerTS: uint32(at.Unix()), FractionalTS: uint64(at.Nanosecond()) * 1000, Payload: payload,
	})
	must(err)
	return b
}

func data(typ vita49.PacketType, sid uint32, count uint8, at time.Time) []byte {
	b, err := vita49.Encode(vita49.Packet{
		Header:   vita49.Header{Type: typ, TSI: vita49.TSIUTC, TSF: vita49.TSFRealTime, Count: count},
		StreamID: sid, HasStreamID: typ == vita49.IFData,
		IntegerTS: uint32(at.Unix()), FractionalTS: uint64(at.Nanosecond()) * 1000,
		Payload: make([]byte, 16),
	})
	must(err)
	return b
}

type meta struct {
	StartUnixNano int64  `json:"start_unix_nano"`
	StepNS        int64  `json:"step_ns"`
	Sender        string `json:"sender"`
	TicksAfter    []int  `json:"ticks_after"`
	ArtifactID    string `json:"artifact_id,omitempty"`
}

func write(name string, m meta, datagrams ...[]byte) {
	dir := filepath.Join("testdata", "vectors", "vita49", name)
	must(os.MkdirAll(dir, 0o755))
	var buf []byte
	for _, d := range datagrams {
		buf = binary.BigEndian.AppendUint32(buf, uint32(len(d)))
		buf = append(buf, d...)
	}
	must(os.WriteFile(filepath.Join(dir, "input.bin"), buf, 0o644))
	j, err := json.MarshalIndent(m, "", "  ")
	must(err)
	must(os.WriteFile(filepath.Join(dir, "meta.json"), append(j, '\n'), 0o644))
}

func cat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func main() {
	base := meta{StartUnixNano: t0.UnixNano(), StepNS: int64(100 * time.Millisecond), Sender: "192.0.2.10:4991"}
	tuneA := map[string]any{"rf_reference_frequency_hz": 2.4e9, "sample_rate_hz": 1e6, "bandwidth_hz": 0.8e6}
	tuneB := map[string]any{"rf_reference_frequency_hz": 2.45e9, "sample_rate_hz": 1e6, "bandwidth_hz": 0.8e6}

	m := base
	m.TicksAfter = []int{4}
	write("context-retune", m,
		ctx(0x10, 0, t0, false, tuneA),                           // first: change
		ctx(0x10, 1, t0.Add(100*time.Millisecond), false, tuneA), // same: nothing
		ctx(0x10, 2, t0.Add(200*time.Millisecond), true, tuneB),  // retune
		fromHex(handContext),                                     // hand vector, stream 0x2a, no timestamp
		fromHex(handData),                                        // hand vector data, stream 0x2a
	)

	m = base
	m.TicksAfter = []int{1}
	write("data-gap-wrap", m,
		cat(data(vita49.IFData, 0x20, 13, t0), data(vita49.IFData, 0x20, 14, t0.Add(time.Millisecond)), data(vita49.IFData, 0x20, 15, t0.Add(2*time.Millisecond))),
		cat(data(vita49.IFData, 0x20, 1, t0.Add(3*time.Millisecond)), data(vita49.IFData, 0x20, 2, t0.Add(4*time.Millisecond))),
	)

	m = base
	var bad [][]byte
	bad = append(bad, []byte{1, 2, 3})                                            // unaligned
	bad = append(bad, cat(ctx(0x30, 0, t0, false, tuneA), []byte{0x40, 0, 0, 0})) // good then zero size
	bad = append(bad, fromHex(handData)[:20])                                     // truncated
	for range 10 {
		bad = append(bad, []byte{0, 0, 0, 0})
	}
	m.TicksAfter = []int{len(bad) - 1}
	write("malformed", m, bad...)

	m = base
	m.TicksAfter = []int{1}
	write("no-stream-id", m, data(vita49.IFDataNoSID, 0, 0, t0), data(vita49.IFDataNoSID, 0, 1, t0.Add(time.Millisecond)))

	m = base
	m.TicksAfter = []int{1}
	m.ArtifactID = "/recordings/{stream_id}.bin"
	write("time-range-artifact", m, ctx(0x40, 0, t0, false, tuneA), data(vita49.IFData, 0x40, 0, t0.Add(500*time.Millisecond)))
}
