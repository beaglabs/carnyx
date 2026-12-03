// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package scenario

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/beaglabs/carnyx/formats/ais"
)

// Mover is something moving at constant speed that may turn once.
type Mover struct {
	Lat, Lon  float64
	SpeedKt   float64
	CourseDeg float64
	TurnAt    time.Duration // 0: never turns
	TurnTo    float64
	AltFt     float64
	ClimbFpm  float64
	Appear    time.Duration // first report
	Vanish    time.Duration // last report (0: never)
}

// At returns the position, course and altitude after d.
func (m Mover) At(d time.Duration) (lat, lon, course, alt float64) {
	leg := func(lat, lon, course float64, dt time.Duration) (float64, float64) {
		nm := m.SpeedKt * dt.Hours()
		lat2 := lat + nm/60*math.Cos(course*math.Pi/180)
		lon2 := lon + nm/60*math.Sin(course*math.Pi/180)/math.Cos(lat*math.Pi/180)
		return lat2, lon2
	}
	lat, lon, course = m.Lat, m.Lon, m.CourseDeg
	if m.TurnAt > 0 && d > m.TurnAt {
		lat, lon = leg(lat, lon, course, m.TurnAt)
		course = m.TurnTo
		lat, lon = leg(lat, lon, course, d-m.TurnAt)
	} else {
		lat, lon = leg(lat, lon, course, d)
	}
	return lat, lon, course, m.AltFt + m.ClimbFpm*d.Minutes()
}

func (m Mover) live(d time.Duration) bool { return d >= m.Appear && (m.Vanish == 0 || d <= m.Vanish) }

// Vessel is an AIS class A ship.
type Vessel struct {
	Mover
	MMSI     uint32
	Name     string
	Callsign string
	Type     int
	IMO      uint32
	Dest     string
}

// Harbor is a few ships off Norfolk, Virginia.
func Harbor() []Vessel {
	return []Vessel{
		{Mover: Mover{Lat: 36.9600, Lon: -76.3300, SpeedKt: 12, CourseDeg: 90, TurnAt: 4 * time.Minute, TurnTo: 135}, MMSI: 366999001, Name: "ATLANTIC STAR", Callsign: "WDC1234", Type: 80, IMO: 9123456, Dest: "NORFOLK"},
		{Mover: Mover{Lat: 36.9300, Lon: -76.2500, SpeedKt: 6, CourseDeg: 270}, MMSI: 366999002, Name: "CAPE HENRY", Callsign: "WDC5678", Type: 52, Dest: "LITTLE CREEK"},
		{Mover: Mover{Lat: 36.9800, Lon: -76.1000, SpeedKt: 18, CourseDeg: 225, Vanish: 3 * time.Minute}, MMSI: 538001234, Name: "MSC ADELE", Callsign: "V7AB3", Type: 71, IMO: 9700001, Dest: "USORF"},
	}
}

// AIS returns the sentences sent during second d: a position report from
// each ship every 10 s and its static data every 60 s, with TAG block times.
func AIS(start time.Time, vessels []Vessel, d time.Duration) string {
	var sb strings.Builder
	sec := int(d / time.Second)
	for i, v := range vessels {
		if !v.live(d) {
			continue
		}
		at := start.Add(d)
		if (sec+i)%10 == 0 {
			lat, lon, course, _ := v.At(d)
			w := (&ais.Writer{}).U(1, 6).U(0, 2).U(v.MMSI, 30).U(0, 4).U(128, 8).U(uint32(v.SpeedKt*10), 10).U(1, 1).
				S(int32(math.Round(lon*600000)), 28).S(int32(math.Round(lat*600000)), 27).U(uint32(course*10), 12).U(uint32(course), 9).U(uint32(sec%60), 6).U(0, 2).U(0, 3).U(0, 1).U(0, 19)
			p, f := w.Armor()
			sb.WriteString(ais.Sentences(p, f, 0, "A", at))
		}
		if (sec+3*i)%60 == 0 {
			w := (&ais.Writer{}).U(5, 6).U(0, 2).U(v.MMSI, 30).U(0, 2).U(v.IMO, 30).T(v.Callsign, 42).T(v.Name, 120).U(uint32(v.Type), 8).
				U(150, 9).U(30, 9).U(10, 6).U(12, 6).U(1, 4).U(12, 4).U(3, 5).U(14, 5).U(0, 6).U(95, 8).T(v.Dest, 120).U(0, 1).U(0, 1)
			p, f := w.Armor()
			sb.WriteString(ais.Sentences(p, f, (sec+i)%10, "B", at))
		}
	}
	return sb.String()
}

// Aircraft is an ADS-B equipped aircraft.
type Aircraft struct {
	Mover
	ICAO     uint32
	Callsign string
	Squawk   string
}

// Airspace is a few aircraft near Norfolk.
func Airspace() []Aircraft {
	return []Aircraft{
		{Mover: Mover{Lat: 36.80, Lon: -76.60, SpeedKt: 420, CourseDeg: 45, AltFt: 31000}, ICAO: 0xA1B2C3, Callsign: "AAL1942", Squawk: "4521"},
		{Mover: Mover{Lat: 36.90, Lon: -76.20, SpeedKt: 160, CourseDeg: 230, AltFt: 3000, ClimbFpm: 1500, TurnAt: 90 * time.Second, TurnTo: 300}, ICAO: 0xAE01CD, Callsign: "NAVY221", Squawk: "1200"},
		{Mover: Mover{Lat: 37.10, Lon: -76.40, SpeedKt: 95, CourseDeg: 180, AltFt: 1500, Vanish: 2 * time.Minute}, ICAO: 0xA00042, Callsign: "N42LT", Squawk: "1200"},
	}
}

// SBS returns the BaseStation lines sent during second d: positions and
// velocities every second, identification every 10 s.
func SBS(start time.Time, aircraft []Aircraft, d time.Duration) string {
	var sb strings.Builder
	at := start.Add(d).UTC()
	date, clock := at.Format("2006/01/02"), at.Format("15:04:05.000")
	line := func(typ int, hex string, f map[int]string) {
		fields := make([]string, 22)
		fields[0], fields[1], fields[2], fields[3], fields[4], fields[5] = "MSG", fmt.Sprint(typ), "1", "1", hex, "1"
		fields[6], fields[7], fields[8], fields[9] = date, clock, date, clock
		for k, v := range f {
			fields[k] = v
		}
		sb.WriteString(strings.Join(fields, ",") + "\r\n")
	}
	sec := int(d / time.Second)
	for i, a := range aircraft {
		if !a.live(d) {
			continue
		}
		hex := fmt.Sprintf("%06X", a.ICAO)
		lat, lon, course, alt := a.At(d)
		if (sec+i)%10 == 0 {
			line(1, hex, map[int]string{10: a.Callsign})
			line(6, hex, map[int]string{17: a.Squawk, 18: "0", 19: "0", 20: "0", 21: "0"})
		}
		line(3, hex, map[int]string{11: fmt.Sprintf("%.0f", math.Round(alt/25)*25), 14: fmt.Sprintf("%.5f", lat), 15: fmt.Sprintf("%.5f", lon), 18: "0", 19: "0", 20: "0", 21: "0"})
		line(4, hex, map[int]string{12: fmt.Sprintf("%.0f", a.SpeedKt), 13: fmt.Sprintf("%.0f", course), 16: fmt.Sprintf("%.0f", a.ClimbFpm)})
	}
	return sb.String()
}
