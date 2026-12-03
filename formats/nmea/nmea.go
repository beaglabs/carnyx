// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package nmea parses the NMEA 0183 sentences a GNSS receiver reports
// (GGA, RMC, GSA, GSV) and checks their checksums. AIS's !AIVDM sentences
// share the framing; see package ais.
package nmea

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ErrChecksum is returned for a sentence whose checksum does not match.
var ErrChecksum = errors.New("nmea: checksum mismatch")

// Sentence is one framed sentence: "$GPGGA,…*hh" → Talker "GP", Type "GGA".
type Sentence struct {
	Start  byte // '$' or '!'
	Talker string
	Type   string
	Fields []string // after the address field
}

// Parse checks framing and checksum (when present) and splits the fields.
func Parse(line string) (Sentence, error) {
	line = strings.TrimRight(line, "\r\n")
	if len(line) < 7 || (line[0] != '$' && line[0] != '!') {
		return Sentence{}, fmt.Errorf("nmea: not a sentence: %q", trunc(line))
	}
	body := line[1:]
	if i := strings.LastIndexByte(body, '*'); i >= 0 {
		want, err := strconv.ParseUint(body[i+1:], 16, 8)
		if err != nil || len(body)-i-1 != 2 {
			return Sentence{}, fmt.Errorf("nmea: bad checksum field in %q", trunc(line))
		}
		if byte(want) != Checksum(body[:i]) {
			return Sentence{}, ErrChecksum
		}
		body = body[:i]
	}
	parts := strings.Split(body, ",")
	addr := parts[0]
	if len(addr) < 5 {
		return Sentence{}, fmt.Errorf("nmea: bad address %q", addr)
	}
	return Sentence{Start: line[0], Talker: addr[:len(addr)-3], Type: addr[len(addr)-3:], Fields: parts[1:]}, nil
}

// Checksum is the XOR of the bytes between the start character and '*'.
func Checksum(s string) byte {
	var c byte
	for i := 0; i < len(s); i++ {
		c ^= s[i]
	}
	return c
}

// Format frames fields as a sentence with its checksum.
func Format(start byte, address string, fields ...string) string {
	body := address
	if len(fields) > 0 {
		body += "," + strings.Join(fields, ",")
	}
	return fmt.Sprintf("%c%s*%02X\r\n", start, body, Checksum(body))
}

func trunc(s string) string {
	if len(s) > 40 {
		return s[:40] + "…"
	}
	return s
}

// Field returns field i or "".
func (s Sentence) Field(i int) string {
	if i < len(s.Fields) {
		return s.Fields[i]
	}
	return ""
}

// Constellation names a talker ID's system.
func Constellation(talker string) string {
	switch talker {
	case "GP":
		return "gps"
	case "GL":
		return "glonass"
	case "GA":
		return "galileo"
	case "GB", "BD":
		return "beidou"
	case "GQ":
		return "qzss"
	case "GI":
		return "navic"
	case "GN":
		return "multi"
	}
	return strings.ToLower(talker)
}

// Coord parses ddmm.mmmm with its hemisphere into signed degrees.
func Coord(v, hemi string) (float64, bool) {
	if v == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, false
	}
	deg := float64(int(f / 100))
	d := deg + (f-deg*100)/60
	if hemi == "S" || hemi == "W" {
		d = -d
	}
	return d, true
}

// FormatCoord renders signed degrees as ddmm.mmmm (or dddmm.mmmm) and a hemisphere.
func FormatCoord(d float64, lon bool) (string, string) {
	hemi := "N"
	if lon {
		hemi = "E"
	}
	if d < 0 {
		d = -d
		if lon {
			hemi = "W"
		} else {
			hemi = "S"
		}
	}
	deg := int(d)
	min := (d - float64(deg)) * 60
	if lon {
		return fmt.Sprintf("%03d%07.4f", deg, min), hemi
	}
	return fmt.Sprintf("%02d%07.4f", deg, min), hemi
}

// Float parses a field, ok false when empty or bad.
func Float(v string) (float64, bool) {
	if v == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil
}

// Int parses a field, ok false when empty or bad.
func Int(v string) (int64, bool) {
	if v == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil
}

// TimeOfDay parses hhmmss.ss as a duration since midnight UTC.
func TimeOfDay(v string) (time.Duration, bool) {
	if len(v) < 6 {
		return 0, false
	}
	h, e1 := strconv.Atoi(v[0:2])
	m, e2 := strconv.Atoi(v[2:4])
	s, e3 := strconv.ParseFloat(v[4:], 64)
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, false
	}
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s*float64(time.Second)), true
}

// Date parses ddmmyy as midnight UTC.
func Date(v string) (time.Time, bool) {
	t, err := time.Parse("020106", v)
	return t, err == nil
}

// GGA is a fix: position, quality, satellites, HDOP, altitude.
type GGA struct {
	TimeOfDay  time.Duration
	HasTime    bool
	Lat, Lon   float64
	HasPos     bool
	Quality    int64 // 0 none, 1 GPS, 2 DGPS, 4 RTK fixed, 5 RTK float, 6 dead reckoning
	Satellites int64
	HDOP       float64
	AltitudeM  float64
	HasAlt     bool
}

// ParseGGA reads a GGA sentence.
func ParseGGA(s Sentence) GGA {
	var g GGA
	g.TimeOfDay, g.HasTime = TimeOfDay(s.Field(0))
	lat, ok1 := Coord(s.Field(1), s.Field(2))
	lon, ok2 := Coord(s.Field(3), s.Field(4))
	g.Lat, g.Lon, g.HasPos = lat, lon, ok1 && ok2
	g.Quality, _ = Int(s.Field(5))
	g.Satellites, _ = Int(s.Field(6))
	g.HDOP, _ = Float(s.Field(7))
	g.AltitudeM, g.HasAlt = Float(s.Field(8))
	return g
}

// RMC is the recommended minimum: time, date, validity, position, speed, course.
type RMC struct {
	TimeOfDay time.Duration
	HasTime   bool
	Date      time.Time
	HasDate   bool
	Valid     bool
	Lat, Lon  float64
	HasPos    bool
	SpeedKt   float64
	HasSpeed  bool
	CourseDeg float64
	HasCourse bool
}

// ParseRMC reads an RMC sentence.
func ParseRMC(s Sentence) RMC {
	var r RMC
	r.TimeOfDay, r.HasTime = TimeOfDay(s.Field(0))
	r.Valid = s.Field(1) == "A"
	lat, ok1 := Coord(s.Field(2), s.Field(3))
	lon, ok2 := Coord(s.Field(4), s.Field(5))
	r.Lat, r.Lon, r.HasPos = lat, lon, ok1 && ok2
	r.SpeedKt, r.HasSpeed = Float(s.Field(6))
	r.CourseDeg, r.HasCourse = Float(s.Field(7))
	r.Date, r.HasDate = Date(s.Field(8))
	return r
}

// GSA lists the satellites used in the fix.
type GSA struct {
	FixType int64 // 1 none, 2 2D, 3 3D
	Used    []string
	PDOP    float64
	HDOP    float64
	VDOP    float64
	System  string // NMEA 4.10 system id field, when present
}

// ParseGSA reads a GSA sentence.
func ParseGSA(s Sentence) GSA {
	var g GSA
	g.FixType, _ = Int(s.Field(1))
	for i := 2; i < 14; i++ {
		if v := s.Field(i); v != "" {
			g.Used = append(g.Used, v)
		}
	}
	g.PDOP, _ = Float(s.Field(14))
	g.HDOP, _ = Float(s.Field(15))
	g.VDOP, _ = Float(s.Field(16))
	g.System = s.Field(17)
	return g
}

// SatInView is one satellite from GSV.
type SatInView struct {
	PRN       string
	Elevation int64
	Azimuth   int64
	CN0       float64 // dB-Hz; HasCN0 false when not tracked
	HasCN0    bool
}

// GSV is one GSV sentence: part of the satellites in view.
type GSV struct {
	Total, Number, InView int64
	Sats                  []SatInView
}

// ParseGSV reads a GSV sentence.
func ParseGSV(s Sentence) GSV {
	var g GSV
	g.Total, _ = Int(s.Field(0))
	g.Number, _ = Int(s.Field(1))
	g.InView, _ = Int(s.Field(2))
	for i := 3; i+2 < len(s.Fields); i += 4 {
		prn := s.Field(i)
		if prn == "" {
			continue
		}
		sv := SatInView{PRN: prn}
		sv.Elevation, _ = Int(s.Field(i + 1))
		sv.Azimuth, _ = Int(s.Field(i + 2))
		sv.CN0, sv.HasCN0 = Float(s.Field(i + 3))
		g.Sats = append(g.Sats, sv)
	}
	return g
}
