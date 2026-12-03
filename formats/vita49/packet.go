// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

// Package vita49 decodes VITA 49.0 / 49.2 packets. It has no OpenTelemetry
// dependencies. Only publicly documented structure is decoded: the header,
// stream ID, class ID, timestamps, trailer and CIF0 context fields.
package vita49

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// PacketType is the 4-bit packet type field.
type PacketType uint8

// Packet types.
const (
	IFDataNoSID  PacketType = 0
	IFData       PacketType = 1
	ExtDataNoSID PacketType = 2
	ExtData      PacketType = 3
	IFContext    PacketType = 4
	ExtContext   PacketType = 5
	Command      PacketType = 6
	ExtCommand   PacketType = 7
)

// TSI is the integer-seconds timestamp type.
type TSI uint8

// Integer timestamp types.
const (
	TSINone  TSI = 0
	TSIUTC   TSI = 1
	TSIGPS   TSI = 2
	TSIOther TSI = 3
)

// TSF is the fractional timestamp type.
type TSF uint8

// Fractional timestamp types.
const (
	TSFNone        TSF = 0
	TSFSampleCount TSF = 1
	TSFRealTime    TSF = 2 // picoseconds
	TSFFreeRunning TSF = 3
)

// Errors returned for malformed input.
var (
	ErrTruncated = errors.New("vita49: truncated packet")
	ErrBadSize   = errors.New("vita49: packet size field does not match data")
	ErrUnaligned = errors.New("vita49: length is not a multiple of 4 bytes")
)

// ClassID is the optional class identifier.
type ClassID struct {
	OUI         uint32
	InfoClass   uint16
	PacketClass uint16
}

// Header is the first word of every packet.
type Header struct {
	Type       PacketType
	HasClassID bool
	// HasTrailer applies to data packets (types 0-3) only.
	HasTrailer bool
	TSI        TSI
	TSF        TSF
	Count      uint8
	SizeWords  uint16
	// Indicator49_2 is the "not a V49.0 packet" bit (bit 25), which only
	// VITA 49.2 defines. Command packets are 49.2-only regardless.
	Indicator49_2 bool
}

// IsContext reports whether the packet is a context packet.
func (h Header) IsContext() bool { return h.Type == IFContext || h.Type == ExtContext }

// IsData reports whether the packet is a signal or extension data packet.
func (h Header) IsData() bool { return h.Type <= ExtData }

// Is49_2 reports whether anything in the header is defined only by VITA 49.2.
func (h Header) Is49_2() bool { return h.Indicator49_2 || h.Type == Command || h.Type == ExtCommand }

func (h Header) hasStreamID() bool { return h.Type != IFDataNoSID && h.Type != ExtDataNoSID }

func (h Header) hasTrailer() bool { return h.IsData() && h.HasTrailer }

// Packet is one decoded packet. Payload aliases the input buffer.
type Packet struct {
	Header       Header
	StreamID     uint32
	HasStreamID  bool
	Class        *ClassID
	IntegerTS    uint32
	FractionalTS uint64
	Payload      []byte
	Trailer      uint32
}

// Time returns the packet's timestamp when it is UTC with no or real-time
// (picosecond) fraction. Other timestamp types cannot be placed on the UTC
// timeline without information the packet does not carry.
func (p Packet) Time() (time.Time, bool) {
	if p.Header.TSI != TSIUTC {
		return time.Time{}, false
	}
	switch p.Header.TSF {
	case TSFNone:
		return time.Unix(int64(p.IntegerTS), 0), true
	case TSFRealTime:
		if p.FractionalTS >= 1_000_000_000_000 {
			return time.Time{}, false
		}
		return time.Unix(int64(p.IntegerTS), int64(p.FractionalTS/1000)), true
	default:
		return time.Time{}, false
	}
}

func parseHeader(w uint32) Header {
	h := Header{
		Type:          PacketType(w >> 28),
		HasClassID:    w&(1<<27) != 0,
		TSI:           TSI((w >> 22) & 3),
		TSF:           TSF((w >> 20) & 3),
		Count:         uint8((w >> 16) & 0xF),
		SizeWords:     uint16(w),
		Indicator49_2: w&(1<<25) != 0,
	}
	if h.IsData() {
		h.HasTrailer = w&(1<<26) != 0
	}
	return h
}

// Decode decodes exactly one packet; len(b) must equal the header's size.
func Decode(b []byte) (Packet, error) {
	if len(b) < 4 {
		return Packet{}, ErrTruncated
	}
	if len(b)%4 != 0 {
		return Packet{}, ErrUnaligned
	}
	h := parseHeader(binary.BigEndian.Uint32(b))
	if int(h.SizeWords)*4 != len(b) {
		return Packet{}, fmt.Errorf("%w: header says %d words, have %d", ErrBadSize, h.SizeWords, len(b)/4)
	}
	p := Packet{Header: h}
	need := 1
	if h.hasStreamID() {
		need++
	}
	if h.HasClassID {
		need += 2
	}
	if h.TSI != TSINone {
		need++
	}
	if h.TSF != TSFNone {
		need += 2
	}
	if h.hasTrailer() {
		need++
	}
	if need > int(h.SizeWords) {
		return Packet{}, fmt.Errorf("%w: header fields need %d words, size is %d", ErrTruncated, need, h.SizeWords)
	}
	off := 4
	word := func() uint32 { v := binary.BigEndian.Uint32(b[off:]); off += 4; return v }
	if h.hasStreamID() {
		p.StreamID, p.HasStreamID = word(), true
	}
	if h.HasClassID {
		w1, w2 := word(), word()
		p.Class = &ClassID{OUI: w1 & 0xFFFFFF, InfoClass: uint16(w2 >> 16), PacketClass: uint16(w2)}
	}
	if h.TSI != TSINone {
		p.IntegerTS = word()
	}
	if h.TSF != TSFNone {
		hi, lo := word(), word()
		p.FractionalTS = uint64(hi)<<32 | uint64(lo)
	}
	end := len(b)
	if h.hasTrailer() {
		end -= 4
		p.Trailer = binary.BigEndian.Uint32(b[end:])
	}
	p.Payload = b[off:end]
	return p, nil
}

// Split cuts a datagram into packets using each header's size field. On the
// first malformed packet it returns the packets before it and the error.
func Split(datagram []byte) ([][]byte, error) {
	if len(datagram)%4 != 0 {
		return nil, ErrUnaligned
	}
	var out [][]byte
	for b := datagram; len(b) > 0; {
		size := int(binary.BigEndian.Uint32(b)&0xFFFF) * 4
		switch {
		case size == 0:
			return out, fmt.Errorf("%w: zero-length packet", ErrBadSize)
		case size > len(b):
			return out, fmt.Errorf("%w: packet of %d bytes, %d remain", ErrTruncated, size, len(b))
		}
		out = append(out, b[:size])
		b = b[size:]
	}
	return out, nil
}
