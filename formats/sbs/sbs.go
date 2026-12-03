// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package sbs parses SBS-1 "BaseStation" lines, the CSV ADS-B decoders
// such as dump1090 and readsb serve on TCP port 30003.
package sbs

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Message is one MSG line. Pointer fields are nil when the line leaves them empty.
type Message struct {
	Type      int // transmission type 1–8
	ICAO      string
	Generated time.Time // zero when absent
	Callsign  string
	AltFt     *float64
	SpeedKt   *float64
	TrackDeg  *float64
	Lat, Lon  *float64
	VRateFpm  *float64
	Squawk    string
	Alert     bool
	Emergency bool
	OnGround  bool
}

// Parse reads one line.
func Parse(line string) (Message, error) {
	f := strings.Split(strings.TrimRight(line, "\r\n"), ",")
	if len(f) < 11 || f[0] != "MSG" {
		if len(f) > 0 && (f[0] == "SEL" || f[0] == "ID" || f[0] == "AIR" || f[0] == "STA" || f[0] == "CLK") {
			return Message{}, ErrNotMessage
		}
		return Message{}, fmt.Errorf("sbs: not a MSG line: %.40q", line)
	}
	for len(f) < 22 {
		f = append(f, "")
	}
	t, err := strconv.Atoi(f[1])
	if err != nil || t < 1 || t > 8 {
		return Message{}, fmt.Errorf("sbs: bad transmission type %q", f[1])
	}
	icao := strings.ToLower(strings.TrimSpace(f[4]))
	if len(icao) != 6 {
		return Message{}, fmt.Errorf("sbs: bad hex ident %q", f[4])
	}
	if _, err := strconv.ParseUint(icao, 16, 32); err != nil {
		return Message{}, fmt.Errorf("sbs: bad hex ident %q", f[4])
	}
	m := Message{Type: t, ICAO: icao, Callsign: strings.TrimSpace(f[10]), Squawk: strings.TrimSpace(f[17])}
	if f[6] != "" && f[7] != "" {
		if at, err := time.Parse("2006/01/02 15:04:05.000", f[6]+" "+f[7]); err == nil {
			m.Generated = at
		}
	}
	m.AltFt = num(f[11])
	m.SpeedKt = num(f[12])
	m.TrackDeg = num(f[13])
	m.Lat, m.Lon = num(f[14]), num(f[15])
	if m.Lat == nil || m.Lon == nil {
		m.Lat, m.Lon = nil, nil
	}
	m.VRateFpm = num(f[16])
	m.Alert, m.Emergency, m.OnGround = flag(f[18]), flag(f[19]), flag(f[21])
	return m, nil
}

// ErrNotMessage is returned for valid non-MSG lines (SEL, ID, AIR, STA, CLK).
var ErrNotMessage = errors.New("sbs: not a MSG line")

func num(s string) *float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}

func flag(s string) bool { s = strings.TrimSpace(s); return s == "-1" || s == "1" }

// EmergencySquawk names the emergency squawks.
func EmergencySquawk(s string) string {
	switch s {
	case "7500":
		return "hijack"
	case "7600":
		return "radio_failure"
	case "7700":
		return "emergency"
	}
	return ""
}
