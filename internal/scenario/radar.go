// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package scenario

import (
	"math"
	"time"

	"github.com/beaglabs/carnyx/formats/asterix"
)

// Radar is a rotating surveillance radar (SAC/SIC RadarSAC/RadarSIC) and the
// tracker fed by it (TrackerSAC/TrackerSIC). Aircraft carry Mode S, so its
// tracks name the same aircraft ADS-B does; Drone is a primary-only target.
// Between JamFrom and JamUntil the radar reports a jamming strobe each turn.
type Radar struct {
	Start                  time.Time
	Lat, Lon, HeightM      float64
	RotationS              float64
	RadarSAC, RadarSIC     uint8
	TrackerSAC, TrackerSIC uint8
	Aircraft               []Aircraft
	Drone                  *Mover
	DroneUntil             time.Duration
	JamFrom, JamUntil      time.Duration
	JamBearing             float64
}

// NorfolkRadar is the demo radar.
func NorfolkRadar(start time.Time) Radar {
	return Radar{
		Start: start, Lat: 36.9466, Lon: -76.3290, HeightM: 30, RotationS: 4.8, RadarSAC: 12, RadarSIC: 4, TrackerSAC: 12, TrackerSIC: 100,
		Aircraft:   Airspace(),
		Drone:      &Mover{Lat: 36.97, Lon: -76.31, SpeedKt: 35, CourseDeg: 160, AltFt: 400, TurnAt: 40 * time.Second, TurnTo: 250},
		DroneUntil: 90 * time.Second,
		JamFrom:    60 * time.Second, JamUntil: 75 * time.Second, JamBearing: 118,
	}
}

func bearing(lat1, lon1, lat2, lon2 float64) (rangeNM, az float64) {
	dy := (lat2 - lat1) * 60
	dx := (lon2 - lon1) * 60 * math.Cos(lat1*math.Pi/180)
	return math.Hypot(dx, dy), math.Mod(math.Atan2(dx, dy)*180/math.Pi+360, 360)
}

// Turn returns the datagrams sent during antenna turn n: a north marker,
// one plot per target, and the tracker's update of every track.
func (r Radar) Turn(n int) ([][]byte, time.Duration) {
	d := time.Duration(float64(n) * r.RotationS * float64(time.Second))
	tod := r.Start.Add(d).Sub(r.Start.UTC().Truncate(24 * time.Hour))
	nogo, ovl := false, false
	rot := r.RotationS
	var out [][]byte
	svc := asterix.Service{SAC: r.RadarSAC, SIC: r.RadarSIC, MessageType: 1, TimeOfDay: tod, HasTime: true, RotationS: &rot, NoGo: &nogo, Overload: &ovl, Position: &[3]float64{r.Lat, r.Lon, r.HeightM}}
	msgs := []map[string][]byte{asterix.EncodeCat034(svc)}
	if d >= r.JamFrom && d < r.JamUntil {
		b := r.JamBearing
		msgs = append(msgs, asterix.EncodeCat034(asterix.Service{SAC: r.RadarSAC, SIC: r.RadarSIC, MessageType: 4, TimeOfDay: tod, HasTime: true, SectorDeg: &b}))
	}
	b34, _ := asterix.Encode(34, msgs)
	out = append(out, b34)

	var plots, tracks []map[string][]byte
	for i, a := range r.Aircraft {
		if !a.live(d) {
			if a.Vanish > 0 && d > a.Vanish && d-a.Vanish <= time.Duration(r.RotationS*float64(time.Second)) {
				tracks = append(tracks, asterix.EncodeCat062(asterix.Track{SAC: r.TrackerSAC, SIC: r.TrackerSIC, Number: uint16(100 + i), TimeOfDay: tod, HasTime: true, Ended: true}))
			}
			continue
		}
		lat, lon, course, alt := a.At(d)
		rng, az := bearing(r.Lat, r.Lon, lat, lon)
		fl := math.Round(alt / 100)
		hex := hex6(a.ICAO)
		plots = append(plots, asterix.EncodeCat048(asterix.Plot{SAC: r.RadarSAC, SIC: r.RadarSIC, TimeOfDay: tod, HasTime: true, Type: 7, RangeNM: rng, AzimuthDeg: az, ModeS: hex, Mode3A: a.Squawk, FL: &fl}))
		spd, hdg, climb := a.SpeedKt, course, a.ClimbFpm
		tracks = append(tracks, asterix.EncodeCat062(asterix.Track{SAC: r.TrackerSAC, SIC: r.TrackerSIC, Number: uint16(100 + i), TimeOfDay: tod, HasTime: true,
			Lat: &lat, Lon: &lon, SpeedKt: &spd, HeadingDeg: &hdg, Mode3A: a.Squawk, Callsign: a.Callsign, ModeS: hex, FL: &fl, ClimbFpm: &climb, Began: n == 0}))
	}
	if r.Drone != nil && d <= r.DroneUntil {
		lat, lon, course, alt := r.Drone.At(d)
		rng, az := bearing(r.Lat, r.Lon, lat, lon)
		plots = append(plots, asterix.EncodeCat048(asterix.Plot{SAC: r.RadarSAC, SIC: r.RadarSIC, TimeOfDay: tod, HasTime: true, Type: 1, RangeNM: rng, AzimuthDeg: az}))
		spd, hdg := r.Drone.SpeedKt, course
		altFL := alt / 100
		tracks = append(tracks, asterix.EncodeCat062(asterix.Track{SAC: r.TrackerSAC, SIC: r.TrackerSIC, Number: 900, TimeOfDay: tod, HasTime: true, Lat: &lat, Lon: &lon, SpeedKt: &spd, HeadingDeg: &hdg, FL: &altFL, Monosensor: true}))
	} else if r.Drone != nil && d-r.DroneUntil < time.Duration(r.RotationS*float64(time.Second)) {
		tracks = append(tracks, asterix.EncodeCat062(asterix.Track{SAC: r.TrackerSAC, SIC: r.TrackerSIC, Number: 900, TimeOfDay: tod, HasTime: true, Ended: true}))
	}
	if len(plots) > 0 {
		b, _ := asterix.Encode(48, plots)
		out = append(out, b)
	}
	if len(tracks) > 0 {
		b, _ := asterix.Encode(62, tracks)
		out = append(out, b)
	}
	return out, d
}

func hex6(v uint32) string {
	const digits = "0123456789abcdef"
	b := make([]byte, 6)
	for i := 5; i >= 0; i-- {
		b[i] = digits[v&0xF]
		v >>= 4
	}
	return string(b)
}
