// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package ubx decodes the u-blox UBX messages Carnyx reports on: NAV-PVT
// (position), NAV-STATUS (spoofing detection), NAV-SAT (signal strength)
// and MON-RF (jamming indicator and AGC).
package ubx

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// Sync bytes and message ids.
const (
	Sync1, Sync2 = 0xB5, 0x62

	ClassNAV = 0x01
	ClassMON = 0x0A

	IDNavPVT    = 0x07
	IDNavStatus = 0x03
	IDNavSat    = 0x35
	IDMonRF     = 0x38
)

// ErrChecksum is returned for a frame whose checksum does not match.
var ErrChecksum = errors.New("ubx: checksum mismatch")

// Frame is one UBX message.
type Frame struct {
	Class, ID byte
	Payload   []byte
}

// Name is the message's conventional name, e.g. "NAV-PVT".
func (f Frame) Name() string {
	switch [2]byte{f.Class, f.ID} {
	case [2]byte{ClassNAV, IDNavPVT}:
		return "NAV-PVT"
	case [2]byte{ClassNAV, IDNavStatus}:
		return "NAV-STATUS"
	case [2]byte{ClassNAV, IDNavSat}:
		return "NAV-SAT"
	case [2]byte{ClassMON, IDMonRF}:
		return "MON-RF"
	}
	return fmt.Sprintf("0x%02X-0x%02X", f.Class, f.ID)
}

// Len returns the total length of the frame starting at b[0] (which must be
// the sync bytes), or 0 if b is too short to tell.
func Len(b []byte) int {
	if len(b) < 6 {
		return 0
	}
	return 8 + int(binary.LittleEndian.Uint16(b[4:6]))
}

// Decode reads one whole frame.
func Decode(b []byte) (Frame, error) {
	if len(b) < 8 || b[0] != Sync1 || b[1] != Sync2 {
		return Frame{}, errors.New("ubx: not a frame")
	}
	n := Len(b)
	if len(b) < n {
		return Frame{}, fmt.Errorf("ubx: frame needs %d bytes, have %d", n, len(b))
	}
	a, c := checksum(b[2 : n-2])
	if a != b[n-2] || c != b[n-1] {
		return Frame{}, ErrChecksum
	}
	return Frame{Class: b[2], ID: b[3], Payload: b[6 : n-2]}, nil
}

// Encode frames a message.
func Encode(class, id byte, payload []byte) []byte {
	b := []byte{Sync1, Sync2, class, id, 0, 0}
	binary.LittleEndian.PutUint16(b[4:], uint16(len(payload)))
	b = append(b, payload...)
	a, c := checksum(b[2:])
	return append(b, a, c)
}

func checksum(b []byte) (byte, byte) {
	var a, c byte
	for _, x := range b {
		a += x
		c += a
	}
	return a, c
}

// PVT is NAV-PVT.
type PVT struct {
	Time       time.Time // zero unless date and time are valid
	FixType    uint8     // 0 none, 1 dead reckoning, 2 2D, 3 3D, 4 GNSS+DR, 5 time only
	NumSV      uint8
	Lat, Lon   float64 // degrees
	HeightMSLM float64
	HAccM      float64
	SpeedMps   float64
	HeadingDeg float64
	PDOP       float64
}

// DecodePVT reads a NAV-PVT payload.
func DecodePVT(p []byte) (PVT, error) {
	if len(p) < 92 {
		return PVT{}, fmt.Errorf("ubx: NAV-PVT is %d bytes, want 92", len(p))
	}
	le := binary.LittleEndian
	v := PVT{
		FixType:    p[20],
		NumSV:      p[23],
		Lon:        float64(int32(le.Uint32(p[24:]))) / 1e7,
		Lat:        float64(int32(le.Uint32(p[28:]))) / 1e7,
		HeightMSLM: float64(int32(le.Uint32(p[36:]))) / 1e3,
		HAccM:      float64(le.Uint32(p[40:])) / 1e3,
		SpeedMps:   float64(int32(le.Uint32(p[60:]))) / 1e3,
		HeadingDeg: float64(int32(le.Uint32(p[64:]))) / 1e5,
		PDOP:       float64(le.Uint16(p[76:])) / 100,
	}
	if p[11]&0x03 == 0x03 { // validDate and validTime
		v.Time = time.Date(int(le.Uint16(p[4:])), time.Month(p[6]), int(p[7]), int(p[8]), int(p[9]), int(p[10]), 0, time.UTC).
			Add(time.Duration(int32(le.Uint32(p[16:]))))
	}
	return v, nil
}

// EncodePVT writes a NAV-PVT payload (for simulators and tests).
func EncodePVT(v PVT) []byte {
	p := make([]byte, 92)
	le := binary.LittleEndian
	if !v.Time.IsZero() {
		t := v.Time.UTC()
		le.PutUint16(p[4:], uint16(t.Year()))
		p[6], p[7], p[8], p[9], p[10] = byte(t.Month()), byte(t.Day()), byte(t.Hour()), byte(t.Minute()), byte(t.Second())
		p[11] = 0x07
		le.PutUint32(p[16:], uint32(int32(t.Nanosecond())))
	}
	p[20], p[23] = v.FixType, v.NumSV
	le.PutUint32(p[24:], uint32(int32(v.Lon*1e7)))
	le.PutUint32(p[28:], uint32(int32(v.Lat*1e7)))
	le.PutUint32(p[32:], uint32(int32(v.HeightMSLM*1e3)))
	le.PutUint32(p[36:], uint32(int32(v.HeightMSLM*1e3)))
	le.PutUint32(p[40:], uint32(v.HAccM*1e3))
	le.PutUint32(p[60:], uint32(int32(v.SpeedMps*1e3)))
	le.PutUint32(p[64:], uint32(int32(v.HeadingDeg*1e5)))
	le.PutUint16(p[76:], uint16(v.PDOP*100))
	return p
}

// Spoofing detection states from NAV-STATUS flags2.
const (
	SpoofUnknown  = 0
	SpoofNone     = 1
	SpoofDetected = 2
	SpoofMultiple = 3
)

// Status is NAV-STATUS.
type Status struct {
	GPSFix   uint8
	SpoofDet uint8 // one of the Spoof* states
	TTFFMs   uint32
	UptimeMs uint32
	FixOK    bool
}

// DecodeStatus reads a NAV-STATUS payload.
func DecodeStatus(p []byte) (Status, error) {
	if len(p) < 16 {
		return Status{}, fmt.Errorf("ubx: NAV-STATUS is %d bytes, want 16", len(p))
	}
	le := binary.LittleEndian
	return Status{GPSFix: p[4], FixOK: p[5]&1 != 0, SpoofDet: (p[7] >> 3) & 0x03, TTFFMs: le.Uint32(p[8:]), UptimeMs: le.Uint32(p[12:])}, nil
}

// EncodeStatus writes a NAV-STATUS payload.
func EncodeStatus(s Status) []byte {
	p := make([]byte, 16)
	p[4] = s.GPSFix
	if s.FixOK {
		p[5] = 1
	}
	p[7] = (s.SpoofDet & 0x03) << 3
	binary.LittleEndian.PutUint32(p[8:], s.TTFFMs)
	binary.LittleEndian.PutUint32(p[12:], s.UptimeMs)
	return p
}

// Jamming states from MON-RF flags.
const (
	JamUnknown  = 0
	JamOK       = 1
	JamWarning  = 2
	JamCritical = 3
)

// RFBlock is one RF band of MON-RF.
type RFBlock struct {
	BlockID  uint8
	JamState uint8 // one of the Jam* states
	AGCCount uint16
	JamInd   uint8 // CW jamming indicator, 0 (none) to 255 (strong)
	Noise    uint16
}

// DecodeMonRF reads a MON-RF payload.
func DecodeMonRF(p []byte) ([]RFBlock, error) {
	if len(p) < 4 {
		return nil, errors.New("ubx: MON-RF too short")
	}
	n := int(p[1])
	if len(p) < 4+24*n {
		return nil, fmt.Errorf("ubx: MON-RF with %d blocks is %d bytes", n, len(p))
	}
	le := binary.LittleEndian
	out := make([]RFBlock, n)
	for i := range out {
		b := p[4+24*i:]
		out[i] = RFBlock{BlockID: b[0], JamState: b[1] & 0x03, Noise: le.Uint16(b[12:]), AGCCount: le.Uint16(b[14:]), JamInd: b[16]}
	}
	return out, nil
}

// EncodeMonRF writes a MON-RF payload.
func EncodeMonRF(blocks []RFBlock) []byte {
	p := make([]byte, 4+24*len(blocks))
	p[1] = byte(len(blocks))
	for i, b := range blocks {
		o := p[4+24*i:]
		o[0], o[1] = b.BlockID, b.JamState&0x03
		binary.LittleEndian.PutUint16(o[12:], b.Noise)
		binary.LittleEndian.PutUint16(o[14:], b.AGCCount)
		o[16] = b.JamInd
	}
	return p
}

// GNSS ids in NAV-SAT.
var gnssNames = map[uint8]string{0: "gps", 1: "sbas", 2: "galileo", 3: "beidou", 5: "qzss", 6: "glonass", 7: "navic"}

// GNSSName names a NAV-SAT gnssId.
func GNSSName(id uint8) string {
	if n, ok := gnssNames[id]; ok {
		return n
	}
	return fmt.Sprintf("gnss%d", id)
}

// Sat is one satellite of NAV-SAT.
type Sat struct {
	GNSS uint8
	SV   uint8
	CN0  uint8 // dB-Hz
	Elev int8
	Azim int16
	Used bool
}

// DecodeSat reads a NAV-SAT payload.
func DecodeSat(p []byte) ([]Sat, error) {
	if len(p) < 8 {
		return nil, errors.New("ubx: NAV-SAT too short")
	}
	n := int(p[5])
	if len(p) < 8+12*n {
		return nil, fmt.Errorf("ubx: NAV-SAT with %d satellites is %d bytes", n, len(p))
	}
	le := binary.LittleEndian
	out := make([]Sat, n)
	for i := range out {
		b := p[8+12*i:]
		out[i] = Sat{GNSS: b[0], SV: b[1], CN0: b[2], Elev: int8(b[3]), Azim: int16(le.Uint16(b[4:])), Used: le.Uint32(b[8:])&(1<<3) != 0}
	}
	return out, nil
}

// EncodeSat writes a NAV-SAT payload.
func EncodeSat(sats []Sat) []byte {
	p := make([]byte, 8+12*len(sats))
	p[4], p[5] = 1, byte(len(sats))
	for i, s := range sats {
		o := p[8+12*i:]
		o[0], o[1], o[2], o[3] = s.GNSS, s.SV, s.CN0, byte(s.Elev)
		binary.LittleEndian.PutUint16(o[4:], uint16(s.Azim))
		if s.Used {
			binary.LittleEndian.PutUint32(o[8:], 1<<3)
		}
	}
	return p
}
