// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

//go:build ignore

package main

import (
	"time"

	"github.com/beaglabs/carnyx/internal/scenario"
)

func radarVectors() {
	r := scenario.NorfolkRadar(t0)
	var parts [][]byte
	var tick []int
	for n := range 30 { // 144 s of turns
		dgs, _ := r.Turn(n)
		parts = append(parts, dgs...)
		if n%2 == 1 {
			tick = append(tick, len(parts)-1)
		}
	}
	writeCase("asterix", "norfolk", "input.bin", datagrams(parts), map[string]any{"from": "udp://239.1.2.3:8600", "datagrams": true, "start_unix_nano": t0.UnixNano(), "step_ns": int64(1600 * time.Millisecond), "ticks_after": tick})
	trunc := parts[2][:len(parts[2])-5]
	writeCase("asterix", "truncated", "input.bin", datagrams([][]byte{parts[0], trunc, {48, 0}}), map[string]any{"from": "udp://239.1.2.3:8600", "datagrams": true, "start_unix_nano": t0.UnixNano(), "step_ns": int64(time.Second), "final_tick_ns": int64(time.Second)})
}

func cyberVectors() {
	n := scenario.Network{Start: t0}
	lines := func(from string) map[string]any {
		return map[string]any{"from": from, "lines": true, "file_offsets": true, "start_unix_nano": t0.UnixNano(), "step_ns": int64(100 * time.Millisecond), "final_tick_ns": int64(time.Second)}
	}
	writeCase("suricata_eve", "beacon", "input.json", []byte(n.EVE(12)), lines("/var/log/suricata/eve.json"))
	writeCase("suricata_eve", "bad-line", "input.json", []byte("{\"event_type\":\"alert\"\n{not json}\n"), lines("/var/log/suricata/eve.json"))
	writeCase("zeek", "notice-tsv", "input.log", []byte(n.ZeekNoticeTSV()), lines("/opt/zeek/logs/current/notice.log"))
	writeCase("zeek", "weird-tsv", "input.log", []byte(n.ZeekWeirdTSV()), lines("/opt/zeek/logs/current/weird.log"))
	writeCase("zeek", "conn-json", "input.log", []byte(n.ZeekConnJSON(10)), lines("/opt/zeek/logs/current/conn.log"))
	writeCase("zeek", "ssl-ja4-json", "input.log", []byte(n.ZeekSSLJSON()), lines("/opt/zeek/logs/current/ssl.log"))
	writeCase("pcap", "idle-close", "input.pcap", n.Capture(25), nil)
	writeCase("pcap", "not-a-capture", "input.pcap", []byte("this is not a capture file, just text\n"), nil)
}
func acousticVectors() {
	h := scenario.Hydrophone{Start: t0, Rate: 8000, Seconds: 9}
	writeCase("bwf", "hydrophone", "H1.wav", h.Recording(), nil)
	writeCase("raven", "ship-and-whistle", "H1.wav", h.Recording(), nil)
	writeCase("raven", "ship-and-whistle", "H1.Table.1.selections.txt", []byte(h.Selections("H1.wav")), nil)
}
