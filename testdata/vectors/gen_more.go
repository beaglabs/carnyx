// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

//go:build ignore

package main

import (
	"time"

	"github.com/beaglabs/carnyx/formats/nmea"
	"github.com/beaglabs/carnyx/internal/scenario"
)

func ticks(n, every int) []int {
	var out []int
	for i := every - 1; i < n; i += every {
		out = append(out, i)
	}
	return out
}

// moreVectors writes the ais, adsb, radar, cyber and acoustic cases.
func moreVectors() {
	// AIS: three ships for 7 minutes, one second per datagram, a summary a minute.
	var parts [][]byte
	ships := scenario.Harbor()
	for i := range 420 {
		parts = append(parts, []byte(scenario.AIS(t0, ships, time.Duration(i)*time.Second)))
	}
	writeCase("aivdm", "harbor", "input.bin", datagrams(parts), map[string]any{"from": "tcp://ais-1:10110", "datagrams": true, "start_unix_nano": t0.UnixNano(), "step_ns": int64(time.Second), "ticks_after": ticks(420, 60)})
	// A second fragment with no first, a good sentence, a bad payload character, a bad checksum.
	bad := nmea.Format('!', "AIVDM", "2", "2", "7", "A", "0000", "2") + "!AIVDM,1,1,,B,15M67FC000G?ufbE`FepT@3n00Sa,0*5C\r\n" +
		nmea.Format('!', "AIVDM", "1", "1", "", "B", "1~~~", "0") + "!AIVDM,1,1,,B,15M67FC000G?ufbE`FepT@3n00Sa,0*00\r\n"
	writeCase("aivdm", "fragments-and-errors", "input.bin", []byte(bad), map[string]any{"from": "udp://10.0.0.5:5050", "lines": true, "start_unix_nano": t0.UnixNano(), "step_ns": int64(time.Second), "final_tick_ns": int64(time.Second)})

	// ADS-B: three aircraft for 150 s, a summary every 10 s.
	parts = nil
	planes := scenario.Airspace()
	for i := range 150 {
		parts = append(parts, []byte(scenario.SBS(t0, planes, time.Duration(i)*time.Second)))
	}
	writeCase("sbs1", "airspace", "input.bin", datagrams(parts), map[string]any{"from": "tcp://adsb-1:30003", "datagrams": true, "start_unix_nano": t0.UnixNano(), "step_ns": int64(time.Second), "ticks_after": ticks(150, 10)})
	emerg := "MSG,1,1,1,A1B2C3,1,2026/12/03,12:00:00.000,2026/12/03,12:00:00.000,AAL1942,,,,,,,,,,,\r\nMSG,6,1,1,A1B2C3,1,2026/12/03,12:00:01.000,2026/12/03,12:00:01.000,,,,,,,,7700,-1,-1,0,0\r\nSTA,,5,179,400AE7,10103,2008/11/28,14:58:51.153,2008/11/28,14:58:51.153,RM\r\nMSG,9,1,1,A1B2C3\r\n"
	writeCase("sbs1", "emergency-squawk", "input.bin", []byte(emerg), map[string]any{"from": "tcp://adsb-1:30003", "lines": true, "start_unix_nano": t0.UnixNano(), "step_ns": int64(time.Second), "final_tick_ns": int64(time.Second)})

	radarVectors()
	cyberVectors()
	acousticVectors()
}
