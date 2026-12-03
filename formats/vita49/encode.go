// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package vita49

import (
	"encoding/binary"
	"fmt"
)

// Encode serializes p, computing Header.SizeWords. It is the inverse of
// Decode and exists for the simulator and tests.
func Encode(p Packet) ([]byte, error) {
	h := p.Header
	if len(p.Payload)%4 != 0 {
		return nil, fmt.Errorf("%w: payload of %d bytes", ErrUnaligned, len(p.Payload))
	}
	words := 1 + len(p.Payload)/4
	if h.hasStreamID() {
		words++
	}
	if p.Class != nil {
		h.HasClassID = true
		words += 2
	} else {
		h.HasClassID = false
	}
	if h.TSI != TSINone {
		words++
	}
	if h.TSF != TSFNone {
		words += 2
	}
	if h.hasTrailer() {
		words++
	}
	if words > 0xFFFF {
		return nil, fmt.Errorf("%w: %d words exceeds 65535", ErrBadSize, words)
	}
	w := uint32(h.Type&0xF)<<28 | uint32(h.TSI&3)<<22 | uint32(h.TSF&3)<<20 | uint32(h.Count&0xF)<<16 | uint32(words)
	if h.HasClassID {
		w |= 1 << 27
	}
	if h.hasTrailer() {
		w |= 1 << 26
	}
	if h.Indicator49_2 {
		w |= 1 << 25
	}
	b := make([]byte, 0, words*4)
	b = binary.BigEndian.AppendUint32(b, w)
	if h.hasStreamID() {
		b = binary.BigEndian.AppendUint32(b, p.StreamID)
	}
	if p.Class != nil {
		b = binary.BigEndian.AppendUint32(b, p.Class.OUI&0xFFFFFF)
		b = binary.BigEndian.AppendUint32(b, uint32(p.Class.InfoClass)<<16|uint32(p.Class.PacketClass))
	}
	if h.TSI != TSINone {
		b = binary.BigEndian.AppendUint32(b, p.IntegerTS)
	}
	if h.TSF != TSFNone {
		b = binary.BigEndian.AppendUint64(b, p.FractionalTS)
	}
	b = append(b, p.Payload...)
	if h.hasTrailer() {
		b = binary.BigEndian.AppendUint32(b, p.Trailer)
	}
	return b, nil
}
