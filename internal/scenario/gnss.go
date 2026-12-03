// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package scenario generates the source data the demo simulators send and
// the golden vectors are made from: a GNSS receiver under jamming and
// spoofing, ships and aircraft, a radar, network sensors, and a hydrophone.
package scenario

import (
	"fmt"
	"math"
	"time"

	"github.com/beaglabs/carnyx/formats/nmea"
	"github.com/beaglabs/carnyx/formats/ubx"
)

// GNSS is a receiver on a slowly moving platform. Between JamFrom and
// JamUntil (offsets from Start) a jammer drowns the signals; between
// SpoofFrom and SpoofUntil a spoofer drags the solution north.
type GNSS struct {
	Start                 time.Time
	Lat, Lon, AltM        float64
	SpeedKt, CourseDeg    float64
	UBX                   bool // also emit UBX NAV-PVT, NAV-STATUS, NAV-SAT, MON-RF
	NMEA                  bool
	JamFrom, JamUntil     time.Duration
	SpoofFrom, SpoofUntil time.Duration
}

type gsat struct {
	system string
	talker string
	gnssID uint8
	sv     uint8
	cn0    float64
	elev   int
	azim   int
}

var gnssSky = []gsat{
	{"gps", "GP", 0, 2, 44, 63, 41}, {"gps", "GP", 0, 5, 41, 35, 120}, {"gps", "GP", 0, 12, 46, 71, 300},
	{"gps", "GP", 0, 15, 38, 18, 210}, {"gps", "GP", 0, 24, 43, 44, 88}, {"gps", "GP", 0, 29, 40, 27, 333},
	{"galileo", "GA", 2, 3, 42, 52, 160}, {"galileo", "GA", 2, 8, 39, 22, 260},
	{"galileo", "GA", 2, 13, 45, 66, 15}, {"galileo", "GA", 2, 26, 37, 15, 190},
}

func (g GNSS) in(d, from, until time.Duration) bool { return until > from && d >= from && d < until }

// Epoch returns one second of receiver output at Start+d.
func (g GNSS) Epoch(d time.Duration) []byte {
	t := g.Start.Add(d).UTC()
	jam := g.in(d, g.JamFrom, g.JamUntil)
	spoof := g.in(d, g.SpoofFrom, g.SpoofUntil)
	// Dead reckoning of the true position.
	hours := d.Hours()
	distNM := g.SpeedKt * hours
	lat := g.Lat + distNM/60*math.Cos(g.CourseDeg*math.Pi/180)
	lon := g.Lon + distNM/60*math.Sin(g.CourseDeg*math.Pi/180)/math.Cos(g.Lat*math.Pi/180)
	if spoof {
		// Walk-off: 2 m/s northward drift since the spoofer took over.
		lat += (d - g.SpoofFrom).Seconds() * 2 / 111320
	}
	quality, fixType := int64(1), uint8(3)
	tracked := 0
	var sats []gsat
	for i, s := range gnssSky {
		if jam {
			s.cn0 -= 17
		}
		s.cn0 += float64((int(d/time.Second)+i)%3) - 1
		if s.cn0 >= 25 {
			tracked++
		}
		sats = append(sats, s)
	}
	if tracked < 4 {
		quality, fixType = 0, 0
	}
	var out []byte
	if g.NMEA {
		out = append(out, g.nmeaEpoch(t, lat, lon, quality, tracked, sats)...)
	}
	if g.UBX {
		pvt := ubx.PVT{Time: t, FixType: fixType, NumSV: uint8(tracked), Lat: lat, Lon: lon, HeightMSLM: g.AltM, HAccM: 2.5, SpeedMps: g.SpeedKt / 1.943844, HeadingDeg: g.CourseDeg, PDOP: 1.6}
		out = append(out, ubx.Encode(ubx.ClassNAV, ubx.IDNavPVT, ubx.EncodePVT(pvt))...)
		spoofState := uint8(ubx.SpoofNone)
		if spoof {
			spoofState = ubx.SpoofDetected
		}
		out = append(out, ubx.Encode(ubx.ClassNAV, ubx.IDNavStatus, ubx.EncodeStatus(ubx.Status{GPSFix: fixType, FixOK: fixType >= 2, SpoofDet: spoofState}))...)
		var us []ubx.Sat
		for _, s := range sats {
			cn0 := uint8(0)
			if s.cn0 >= 25 {
				cn0 = uint8(s.cn0)
			}
			us = append(us, ubx.Sat{GNSS: s.gnssID, SV: s.sv, CN0: cn0, Elev: int8(s.elev), Azim: int16(s.azim), Used: cn0 > 0 && fixType >= 2})
		}
		out = append(out, ubx.Encode(ubx.ClassNAV, ubx.IDNavSat, ubx.EncodeSat(us))...)
		rf := ubx.RFBlock{BlockID: 0, JamState: ubx.JamOK, AGCCount: 5400, JamInd: 6, Noise: 82}
		if jam {
			rf = ubx.RFBlock{BlockID: 0, JamState: ubx.JamCritical, AGCCount: 900, JamInd: 212, Noise: 140}
		}
		out = append(out, ubx.Encode(ubx.ClassMON, ubx.IDMonRF, ubx.EncodeMonRF([]ubx.RFBlock{rf}))...)
	}
	return out
}

func (g GNSS) nmeaEpoch(t time.Time, lat, lon float64, quality int64, tracked int, sats []gsat) []byte {
	hms := t.Format("150405") + fmt.Sprintf(".%02d", t.Nanosecond()/1e7)
	la, ns := nmea.FormatCoord(lat, false)
	lo, ew := nmea.FormatCoord(lon, true)
	status := "A"
	if quality == 0 {
		status, la, ns, lo, ew = "V", "", "", "", ""
	}
	var s string
	s += nmea.Format('$', "GPRMC", hms, status, la, ns, lo, ew, fmt.Sprintf("%.1f", g.SpeedKt), fmt.Sprintf("%.1f", g.CourseDeg), t.Format("020106"), "", "")
	s += nmea.Format('$', "GPGGA", hms, la, ns, lo, ew, fmt.Sprint(quality), fmt.Sprintf("%02d", tracked), "0.9", fmt.Sprintf("%.1f", g.AltM), "M", "-33.9", "M", "", "")
	used := []string{}
	for _, sv := range sats {
		if sv.talker == "GP" && sv.cn0 >= 25 && quality > 0 {
			used = append(used, fmt.Sprintf("%02d", sv.sv))
		}
	}
	for len(used) < 12 {
		used = append(used, "")
	}
	fix := "3"
	if quality == 0 {
		fix = "1"
	}
	s += nmea.Format('$', "GPGSA", append(append([]string{"A", fix}, used...), "1.6", "0.9", "1.3")...)
	for _, talker := range []string{"GP", "GA"} {
		var group []gsat
		for _, sv := range sats {
			if sv.talker == talker {
				group = append(group, sv)
			}
		}
		pages := (len(group) + 3) / 4
		for p := range pages {
			f := []string{fmt.Sprint(pages), fmt.Sprint(p + 1), fmt.Sprintf("%02d", len(group))}
			for _, sv := range group[p*4 : min(len(group), p*4+4)] {
				cn0 := ""
				if sv.cn0 >= 25 {
					cn0 = fmt.Sprintf("%02.0f", sv.cn0)
				}
				f = append(f, fmt.Sprintf("%02d", sv.sv), fmt.Sprintf("%02d", sv.elev), fmt.Sprintf("%03d", sv.azim), cn0)
			}
			s += nmea.Format('$', talker+"GSV", f...)
		}
	}
	return []byte(s)
}
