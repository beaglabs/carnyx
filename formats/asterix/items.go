// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package asterix

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"time"
)

// SourceName is the data source as Carnyx names it: "sac12sic4".
func SourceName(sac, sic uint8) string { return fmt.Sprintf("sac%dsic%d", sac, sic) }

func sacSIC(r Record) (uint8, uint8, bool) {
	b := r.Items["010"]
	if len(b) != 2 {
		return 0, 0, false
	}
	return b[0], b[1], true
}

func tod(b []byte) (time.Duration, bool) {
	if len(b) != 3 {
		return 0, false
	}
	v := uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2])
	return time.Duration(float64(v) / 128 * float64(time.Second)), true
}

func putTOD(d time.Duration) []byte {
	v := uint32(math.Round(d.Seconds()*128)) & 0xFFFFFF
	return []byte{byte(v >> 16), byte(v >> 8), byte(v)}
}

func s24(b []byte) int32 {
	v := int32(uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2]))
	if v&0x800000 != 0 {
		v -= 1 << 24
	}
	return v
}

func put24(v int32) []byte { return []byte{byte(v >> 16), byte(v >> 8), byte(v)} }

// Service is a CAT 034 radar service message.
type Service struct {
	SAC, SIC    uint8
	MessageType uint8 // 1 north marker, 2 sector crossing, 3 geographical filtering, 4 jamming strobe
	TimeOfDay   time.Duration
	HasTime     bool
	SectorDeg   *float64
	RotationS   *float64
	NoGo        *bool       // COM: system is not operational
	Overload    *bool       // COM: RDP or transmission overload
	Position    *[3]float64 // lat, lon, height m (I034/120)
	Counters    map[string]int64
}

var counterNames = map[uint8]string{0: "no_detection", 1: "single_psr", 2: "single_ssr", 3: "ssr_psr", 4: "single_all_call", 5: "single_roll_call", 6: "all_call_psr", 7: "roll_call_psr", 8: "filter_weather", 9: "filter_jamming", 10: "filter_psr", 11: "filter_ssr_modes", 12: "filter_ssr_modes_psr", 13: "filter_enhanced", 14: "filter_psr_enhanced", 15: "filter_psr_enhanced_ssr"}

// MessageTypeName names a CAT 034 message type.
func MessageTypeName(t uint8) string {
	switch t {
	case 1:
		return "north_marker"
	case 2:
		return "sector_crossing"
	case 3:
		return "geographical_filtering"
	case 4:
		return "jamming_strobe"
	}
	return fmt.Sprintf("type_%d", t)
}

// Cat034 interprets a CAT 034 record.
func Cat034(r Record) (Service, bool) {
	var s Service
	var ok bool
	if s.SAC, s.SIC, ok = sacSIC(r); !ok {
		return s, false
	}
	if b := r.Items["000"]; len(b) == 1 {
		s.MessageType = b[0]
	}
	s.TimeOfDay, s.HasTime = tod(r.Items["030"])
	if b := r.Items["020"]; len(b) == 1 {
		v := float64(b[0]) * 360 / 256
		s.SectorDeg = &v
	}
	if b := r.Items["041"]; len(b) == 2 {
		v := float64(binary.BigEndian.Uint16(b)) / 128
		s.RotationS = &v
	}
	if b := r.Items["050/COM"]; len(b) == 1 {
		nogo, ovl := b[0]&0x80 != 0, b[0]&0x18 != 0
		s.NoGo, s.Overload = &nogo, &ovl
	}
	if b := r.Items["120"]; len(b) == 8 {
		h := float64(int16(binary.BigEndian.Uint16(b)))
		lat := float64(s24(b[2:5])) * 180 / (1 << 23)
		lon := float64(s24(b[5:8])) * 180 / (1 << 23)
		s.Position = &[3]float64{lat, lon, h}
	}
	if b := r.Items["070"]; len(b) >= 1 {
		s.Counters = map[string]int64{}
		for i := 0; i < int(b[0]) && 1+2*i+2 <= len(b); i++ {
			w := binary.BigEndian.Uint16(b[1+2*i:])
			name := counterNames[uint8(w>>11)]
			if name == "" {
				name = fmt.Sprintf("type_%d", w>>11)
			}
			s.Counters[name] += int64(w & 0x7FF)
		}
	}
	return s, true
}

// EncodeCat034 renders a service message's items.
func EncodeCat034(s Service) map[string][]byte {
	m := map[string][]byte{"010": {s.SAC, s.SIC}, "000": {s.MessageType}}
	if s.HasTime {
		m["030"] = putTOD(s.TimeOfDay)
	}
	if s.SectorDeg != nil {
		m["020"] = []byte{byte(math.Round(*s.SectorDeg * 256 / 360))}
	}
	if s.RotationS != nil {
		m["041"] = binary.BigEndian.AppendUint16(nil, uint16(math.Round(*s.RotationS*128)))
	}
	if s.NoGo != nil {
		var com byte
		if *s.NoGo {
			com |= 0x80
		}
		if s.Overload != nil && *s.Overload {
			com |= 0x10
		}
		m["050/COM"] = []byte{com}
	}
	if s.Position != nil {
		b := binary.BigEndian.AppendUint16(nil, uint16(int16(s.Position[2])))
		b = append(b, put24(int32(math.Round(s.Position[0]*(1<<23)/180)))...)
		b = append(b, put24(int32(math.Round(s.Position[1]*(1<<23)/180)))...)
		m["120"] = b
	}
	return m
}

// Plot is a CAT 048 target report.
type Plot struct {
	SAC, SIC   uint8
	TimeOfDay  time.Duration
	HasTime    bool
	Type       uint8 // I048/020 TYP
	RangeNM    float64
	AzimuthDeg float64
	ModeS      string // ICAO address, lowercase hex
	Mode3A     string // octal
	FL         *float64
}

// PlotTypeName names a CAT 048 detection type.
func PlotTypeName(t uint8) string {
	return [...]string{"no_detection", "psr", "ssr", "ssr_psr", "all_call", "roll_call", "all_call_psr", "roll_call_psr"}[t&7]
}

// Cat048 interprets a CAT 048 record.
func Cat048(r Record) (Plot, bool) {
	var p Plot
	var ok bool
	if p.SAC, p.SIC, ok = sacSIC(r); !ok {
		return p, false
	}
	p.TimeOfDay, p.HasTime = tod(r.Items["140"])
	if b := r.Items["020"]; len(b) >= 1 {
		p.Type = b[0] >> 5
	}
	if b := r.Items["040"]; len(b) == 4 {
		p.RangeNM = float64(binary.BigEndian.Uint16(b)) / 256
		p.AzimuthDeg = float64(binary.BigEndian.Uint16(b[2:])) * 360 / 65536
	}
	if b := r.Items["220"]; len(b) == 3 {
		p.ModeS = fmt.Sprintf("%06x", uint32(b[0])<<16|uint32(b[1])<<8|uint32(b[2]))
	}
	if b := r.Items["070"]; len(b) == 2 {
		p.Mode3A = fmt.Sprintf("%04o", binary.BigEndian.Uint16(b)&0x0FFF)
	}
	if b := r.Items["090"]; len(b) == 2 {
		v := float64(int16(binary.BigEndian.Uint16(b)<<2)>>2) / 4
		p.FL = &v
	}
	return p, true
}

// EncodeCat048 renders a plot's items.
func EncodeCat048(p Plot) map[string][]byte {
	m := map[string][]byte{"010": {p.SAC, p.SIC}, "020": {p.Type << 5}}
	if p.HasTime {
		m["140"] = putTOD(p.TimeOfDay)
	}
	b := binary.BigEndian.AppendUint16(nil, uint16(p.RangeNM*256))
	m["040"] = binary.BigEndian.AppendUint16(b, uint16(p.AzimuthDeg*65536/360))
	if p.ModeS != "" {
		var a uint32
		fmt.Sscanf(p.ModeS, "%x", &a)
		m["220"] = put24(int32(a))[:3]
	}
	if p.Mode3A != "" {
		var o uint16
		fmt.Sscanf(p.Mode3A, "%o", &o)
		m["070"] = binary.BigEndian.AppendUint16(nil, o)
	}
	if p.FL != nil {
		m["090"] = binary.BigEndian.AppendUint16(nil, uint16(int16(*p.FL*4))&0x3FFF)
	}
	return m
}

// Track is a CAT 062 system track.
type Track struct {
	SAC, SIC   uint8
	TimeOfDay  time.Duration
	HasTime    bool
	Number     uint16
	Lat, Lon   *float64
	SpeedKt    *float64
	HeadingDeg *float64
	Mode3A     string
	Callsign   string
	ModeS      string
	FL         *float64
	GeoAltFt   *float64
	ClimbFpm   *float64
	Began      bool // TSB: first report of the track
	Ended      bool // TSE: last report of the track
	Coasting   bool // CST
	Monosensor bool
}

// Cat062 interprets a CAT 062 record.
func Cat062(r Record) (Track, bool) {
	var t Track
	var ok bool
	if t.SAC, t.SIC, ok = sacSIC(r); !ok {
		return t, false
	}
	b040 := r.Items["040"]
	if len(b040) != 2 {
		return t, false
	}
	t.Number = binary.BigEndian.Uint16(b040)
	t.TimeOfDay, t.HasTime = tod(r.Items["070"])
	if b := r.Items["105"]; len(b) == 8 {
		lat := float64(int32(binary.BigEndian.Uint32(b))) * 180 / (1 << 25)
		lon := float64(int32(binary.BigEndian.Uint32(b[4:]))) * 180 / (1 << 25)
		t.Lat, t.Lon = &lat, &lon
	}
	if b := r.Items["185"]; len(b) == 4 {
		vx := float64(int16(binary.BigEndian.Uint16(b))) * 0.25
		vy := float64(int16(binary.BigEndian.Uint16(b[2:]))) * 0.25
		kt := math.Round(math.Hypot(vx, vy)*1.943844*10) / 10
		hd := math.Mod(math.Atan2(vx, vy)*180/math.Pi+360, 360)
		hd = math.Round(hd*10) / 10
		t.SpeedKt, t.HeadingDeg = &kt, &hd
	}
	if b := r.Items["060"]; len(b) == 2 {
		t.Mode3A = fmt.Sprintf("%04o", binary.BigEndian.Uint16(b)&0x0FFF)
	}
	if b := r.Items["245"]; len(b) == 7 {
		t.Callsign = sixbit(b[1:])
	}
	if b := r.Items["380/ID"]; len(b) == 6 && t.Callsign == "" {
		t.Callsign = sixbit(b)
	}
	if b := r.Items["380/ADR"]; len(b) == 3 {
		t.ModeS = fmt.Sprintf("%06x", uint32(b[0])<<16|uint32(b[1])<<8|uint32(b[2]))
	}
	if b := r.Items["136"]; len(b) == 2 {
		v := float64(int16(binary.BigEndian.Uint16(b))) / 4
		t.FL = &v
	}
	if b := r.Items["130"]; len(b) == 2 {
		v := float64(int16(binary.BigEndian.Uint16(b))) * 6.25
		t.GeoAltFt = &v
	}
	if b := r.Items["220"]; len(b) == 2 {
		v := float64(int16(binary.BigEndian.Uint16(b))) * 6.25
		t.ClimbFpm = &v
	}
	if b := r.Items["080"]; len(b) >= 1 {
		t.Monosensor = b[0]&0x80 != 0
		if len(b) >= 2 {
			t.Ended = b[1]&0x40 != 0
			t.Began = b[1]&0x20 != 0
		}
		if len(b) >= 3 {
			t.Coasting = b[2]&0x08 != 0
		}
	}
	return t, true
}

// AltitudeFt is the best altitude a track carries, in feet.
func (t Track) AltitudeFt() *float64 {
	if t.GeoAltFt != nil {
		return t.GeoAltFt
	}
	if t.FL != nil {
		v := *t.FL * 100
		return &v
	}
	return nil
}

// EncodeCat062 renders a track's items.
func EncodeCat062(t Track) map[string][]byte {
	m := map[string][]byte{"010": {t.SAC, t.SIC}, "040": binary.BigEndian.AppendUint16(nil, t.Number)}
	if t.HasTime {
		m["070"] = putTOD(t.TimeOfDay)
	}
	if t.Lat != nil {
		b := binary.BigEndian.AppendUint32(nil, uint32(int32(math.Round(*t.Lat*(1<<25)/180))))
		m["105"] = binary.BigEndian.AppendUint32(b, uint32(int32(math.Round(*t.Lon*(1<<25)/180))))
	}
	if t.SpeedKt != nil && t.HeadingDeg != nil {
		ms := *t.SpeedKt / 1.943844
		rad := *t.HeadingDeg * math.Pi / 180
		b := binary.BigEndian.AppendUint16(nil, uint16(int16(math.Round(ms*math.Sin(rad)/0.25))))
		m["185"] = binary.BigEndian.AppendUint16(b, uint16(int16(math.Round(ms*math.Cos(rad)/0.25))))
	}
	if t.Mode3A != "" {
		var o uint16
		fmt.Sscanf(t.Mode3A, "%o", &o)
		m["060"] = binary.BigEndian.AppendUint16(nil, o)
	}
	if t.Callsign != "" {
		m["245"] = append([]byte{0}, putSixbit(t.Callsign)...)
	}
	if t.ModeS != "" {
		var a uint32
		fmt.Sscanf(t.ModeS, "%x", &a)
		m["380/ADR"] = []byte{byte(a >> 16), byte(a >> 8), byte(a)}
	}
	if t.FL != nil {
		m["136"] = binary.BigEndian.AppendUint16(nil, uint16(int16(*t.FL*4)))
	}
	if t.ClimbFpm != nil {
		m["220"] = binary.BigEndian.AppendUint16(nil, uint16(int16(*t.ClimbFpm/6.25)))
	}
	status := []byte{0x00 | 1, 0x00} // byte 1 with FX, byte 2
	if t.Monosensor {
		status[0] |= 0x80
	}
	if t.Ended {
		status[1] |= 0x40
	}
	if t.Began {
		status[1] |= 0x20
	}
	m["080"] = status
	return m
}

const sixbitChars = "@ABCDEFGHIJKLMNOPQRSTUVWXYZ????? ???????????????0123456789??????"

func sixbit(b []byte) string {
	var v uint64
	for _, x := range b {
		v = v<<8 | uint64(x)
	}
	var sb strings.Builder
	for i := 7; i >= 0; i-- {
		sb.WriteByte(sixbitChars[(v>>(6*uint(i)))&0x3F])
	}
	return strings.TrimRight(sb.String(), " ")
}

func putSixbit(s string) []byte {
	var v uint64
	for i := 0; i < 8; i++ {
		c := byte(' ')
		if i < len(s) {
			c = strings.ToUpper(s)[i]
		}
		idx := strings.IndexByte(sixbitChars, c)
		if idx < 0 {
			idx = 32
		}
		v = v<<6 | uint64(idx)
	}
	return []byte{byte(v >> 40), byte(v >> 32), byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}
