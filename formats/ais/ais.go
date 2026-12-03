// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package ais decodes AIS position and static messages from !AIVDM/!AIVDO
// sentences (ITU-R M.1371): types 1, 2, 3 and 18 (positions), 5 and 24
// (static and voyage data), with multi-sentence assembly and NMEA 4.0 TAG
// block times.
package ais

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/beaglabs/carnyx/formats/nmea"
)

// Message is one decoded AIS message. Pointer fields are nil when the
// message does not carry them or says "not available".
type Message struct {
	Type      int
	MMSI      uint32
	Lat, Lon  *float64
	SOGKt     *float64
	COGDeg    *float64
	Heading   *float64
	NavStatus *int
	Name      string
	Callsign  string
	ShipType  int
	IMO       uint32
	Dest      string
	DraughtM  float64
	LengthM   int
	BeamM     int
}

// Assembler joins multi-sentence messages. Not safe for concurrent use.
type Assembler struct {
	parts map[string][]string
}

// NewAssembler returns an empty assembler.
func NewAssembler() *Assembler { return &Assembler{parts: map[string][]string{}} }

// Sentence is the result of one input line: a whole message once all its
// fragments are in, its TAG block time, and how many lines it took.
type Sentence struct {
	Payload  string
	Fill     int
	Channel  string
	Time     time.Time // from a TAG block "c:" field, else zero
	Complete bool
}

// Add reads one line, with an optional \tag-block\ prefix.
func (a *Assembler) Add(line string) (Sentence, error) {
	var at time.Time
	if strings.HasPrefix(line, `\`) {
		end := strings.Index(line[1:], `\`)
		if end < 0 {
			return Sentence{}, errors.New("ais: unterminated TAG block")
		}
		tag := line[1 : end+1]
		line = line[end+2:]
		if i := strings.LastIndexByte(tag, '*'); i >= 0 {
			tag = tag[:i]
		}
		for _, kv := range strings.Split(tag, ",") {
			if v, ok := strings.CutPrefix(kv, "c:"); ok {
				if n, err := strconv.ParseInt(v, 10, 64); err == nil {
					if n > 1e11 { // milliseconds
						at = time.UnixMilli(n).UTC()
					} else {
						at = time.Unix(n, 0).UTC()
					}
				}
			}
		}
	}
	s, err := nmea.Parse(line)
	if err != nil {
		return Sentence{}, err
	}
	if s.Type != "VDM" && s.Type != "VDO" {
		return Sentence{}, fmt.Errorf("ais: not a VDM/VDO sentence: %s%s", s.Talker, s.Type)
	}
	if len(s.Fields) < 6 {
		return Sentence{}, errors.New("ais: VDM with too few fields")
	}
	count, e1 := strconv.Atoi(s.Fields[0])
	num, e2 := strconv.Atoi(s.Fields[1])
	fill, _ := strconv.Atoi(s.Fields[5])
	if e1 != nil || e2 != nil || count < 1 || num < 1 || num > count {
		return Sentence{}, errors.New("ais: bad fragment numbers")
	}
	out := Sentence{Channel: s.Fields[3], Time: at, Fill: fill}
	if count == 1 {
		out.Payload, out.Complete = s.Fields[4], true
		return out, nil
	}
	key := s.Fields[2] + "|" + s.Fields[3]
	if num == 1 {
		a.parts[key] = nil
	}
	if len(a.parts[key]) != num-1 {
		delete(a.parts, key)
		return out, errors.New("ais: fragment out of order")
	}
	a.parts[key] = append(a.parts[key], s.Fields[4])
	if num == count {
		out.Payload, out.Complete = strings.Join(a.parts[key], ""), true
		delete(a.parts, key)
	}
	return out, nil
}

// bits is a dearmored payload.
type bits []byte // one bit per byte, for clarity over speed

func dearmor(payload string, fill int) (bits, error) {
	b := make(bits, 0, len(payload)*6)
	for i := 0; i < len(payload); i++ {
		c := int(payload[i]) - 48 // valid: '0'..'W' (0–39) and '`'..'w' (48–71, less 8)
		switch {
		case c >= 0 && c <= 39:
		case c >= 48 && c <= 71:
			c -= 8
		default:
			return nil, fmt.Errorf("ais: bad payload character %q", payload[i])
		}
		for k := 5; k >= 0; k-- {
			b = append(b, byte(c>>k)&1)
		}
	}
	if fill > 0 && fill <= len(b) {
		b = b[:len(b)-fill]
	}
	return b, nil
}

func (b bits) u(start, n int) uint32 {
	var v uint32
	for i := start; i < start+n; i++ {
		v <<= 1
		if i < len(b) {
			v |= uint32(b[i])
		}
	}
	return v
}

func (b bits) s(start, n int) int32 {
	v := b.u(start, n)
	if v&(1<<(n-1)) != 0 {
		return int32(v) - int32(1<<n)
	}
	return int32(v)
}

const sixbit = "@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_ !\"#$%&'()*+,-./0123456789:;<=>?"

func (b bits) text(start, n int) string {
	var sb strings.Builder
	for i := start; i+6 <= start+n && i+6 <= len(b); i += 6 {
		sb.WriteByte(sixbit[b.u(i, 6)])
	}
	return strings.TrimRight(strings.TrimRight(sb.String(), "@"), " ")
}

// Decode decodes a whole message payload.
func Decode(payload string, fill int) (Message, error) {
	b, err := dearmor(payload, fill)
	if err != nil {
		return Message{}, err
	}
	if len(b) < 38 {
		return Message{}, errors.New("ais: message too short")
	}
	m := Message{Type: int(b.u(0, 6)), MMSI: b.u(8, 30)}
	switch m.Type {
	case 1, 2, 3:
		if len(b) < 168 {
			return m, fmt.Errorf("ais: type %d is %d bits, want 168", m.Type, len(b))
		}
		ns := int(b.u(38, 4))
		m.NavStatus = &ns
		m.position(b, 50, 61, 89, 116, 128)
	case 18:
		if len(b) < 168 {
			return m, fmt.Errorf("ais: type 18 is %d bits, want 168", len(b))
		}
		m.position(b, 46, 57, 85, 112, 124)
	case 5:
		if len(b) < 420 {
			return m, fmt.Errorf("ais: type 5 is %d bits, want 424", len(b))
		}
		m.IMO = b.u(40, 30)
		m.Callsign = b.text(70, 42)
		m.Name = b.text(112, 120)
		m.ShipType = int(b.u(232, 8))
		m.LengthM = int(b.u(240, 9) + b.u(249, 9))
		m.BeamM = int(b.u(258, 6) + b.u(264, 6))
		m.DraughtM = float64(b.u(294, 8)) / 10
		m.Dest = b.text(302, 120)
	case 24:
		if b.u(38, 2) == 0 {
			m.Name = b.text(40, 120)
		} else {
			m.ShipType = int(b.u(40, 8))
			m.Callsign = b.text(90, 42)
			m.LengthM = int(b.u(132, 9) + b.u(141, 9))
			m.BeamM = int(b.u(150, 6) + b.u(156, 6))
		}
	}
	return m, nil
}

func (m *Message) position(b bits, sog, lon, lat, cog, hdg int) {
	if v := b.u(sog, 10); v != 1023 {
		f := float64(v) / 10
		m.SOGKt = &f
	}
	lo, la := float64(b.s(lon, 28))/600000, float64(b.s(lat, 27))/600000
	if lo != 181 && la != 91 && lo >= -180 && lo <= 180 && la >= -90 && la <= 90 {
		m.Lat, m.Lon = &la, &lo
	}
	if v := b.u(cog, 12); v < 3600 {
		f := float64(v) / 10
		m.COGDeg = &f
	}
	if v := b.u(hdg, 9); v < 360 {
		f := float64(v)
		m.Heading = &f
	}
}

// ShipTypeName names an AIS ship and cargo type code.
func ShipTypeName(t int) string {
	switch {
	case t == 30:
		return "Fishing"
	case t == 31 || t == 32:
		return "Towing"
	case t == 33:
		return "Dredger"
	case t == 34:
		return "Diving ops"
	case t == 35:
		return "Military ops"
	case t == 36:
		return "Sailing"
	case t == 37:
		return "Pleasure craft"
	case t >= 40 && t <= 49:
		return "High-speed craft"
	case t == 50:
		return "Pilot vessel"
	case t == 51:
		return "Search and rescue"
	case t == 52:
		return "Tug"
	case t == 53:
		return "Port tender"
	case t == 55:
		return "Law enforcement"
	case t == 58:
		return "Medical transport"
	case t >= 60 && t <= 69:
		return "Passenger"
	case t >= 70 && t <= 79:
		return "Cargo"
	case t >= 80 && t <= 89:
		return "Tanker"
	case t >= 90 && t <= 99:
		return "Other"
	}
	return ""
}

// Writer builds AIS payloads (for simulators and tests).
type Writer struct{ b bits }

// U appends an unsigned field.
func (w *Writer) U(v uint32, n int) *Writer {
	for k := n - 1; k >= 0; k-- {
		w.b = append(w.b, byte(v>>k)&1)
	}
	return w
}

// S appends a signed field.
func (w *Writer) S(v int32, n int) *Writer { return w.U(uint32(v)&(1<<n-1), n) }

// T appends six-bit text padded with "@" to n bits.
func (w *Writer) T(s string, n int) *Writer {
	for i := 0; i < n/6; i++ {
		c := byte('@')
		if i < len(s) {
			c = strings.ToUpper(s)[i]
		}
		w.U(uint32(strings.IndexByte(sixbit, c)), 6)
	}
	return w
}

// Armor returns the payload and fill bits.
func (w *Writer) Armor() (string, int) {
	b := w.b
	fill := (6 - len(b)%6) % 6
	for range fill {
		b = append(b, 0)
	}
	var sb strings.Builder
	for i := 0; i < len(b); i += 6 {
		c := b.u(i, 6) + 48
		if c > 87 {
			c += 8
		}
		sb.WriteByte(byte(c))
	}
	return sb.String(), fill
}

// Sentences frames a payload as !AIVDM sentences of at most 60 payload
// characters each, with an optional TAG block time on the first.
func Sentences(payload string, fill int, seq int, channel string, at time.Time) string {
	var chunks []string
	for len(payload) > 60 {
		chunks = append(chunks, payload[:60])
		payload = payload[60:]
	}
	chunks = append(chunks, payload)
	var out string
	for i, c := range chunks {
		f := 0
		if i == len(chunks)-1 {
			f = fill
		}
		sq := ""
		if len(chunks) > 1 {
			sq = strconv.Itoa(seq)
		}
		s := nmea.Format('!', "AIVDM", strconv.Itoa(len(chunks)), strconv.Itoa(i+1), sq, channel, c, strconv.Itoa(f))
		if i == 0 && !at.IsZero() {
			tag := fmt.Sprintf("c:%d", at.Unix())
			s = fmt.Sprintf("\\%s*%02X\\", tag, nmea.Checksum(tag)) + s
		}
		out += s
	}
	return out
}
