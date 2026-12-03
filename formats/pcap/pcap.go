// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package pcap counts the packets of classic pcap and pcapng captures as
// they are written, without reading payloads, and hashes the file.
package pcap

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"time"
)

// Reader consumes a capture file's bytes in order, in any chunk sizes.
type Reader struct {
	Format   string // "pcap" or "pcapng"
	Version  string
	LinkType uint32
	SnapLen  uint32
	Packets  int64
	Bytes    int64 // captured packet bytes
	First    time.Time
	Last     time.Time
	Consumed int64 // bytes of the file read so far

	order  binary.ByteOrder
	nano   bool
	tsres  time.Duration // pcapng interface 0 timestamp unit
	header bool
	buf    []byte
	hash   hash.Hash
	err    error
}

// NewReader returns a Reader at the start of a file.
func NewReader() *Reader { return &Reader{hash: sha256.New(), tsres: time.Microsecond} }

// Err is the first format error seen; once set, Write only hashes.
func (r *Reader) Err() error { return r.err }

// Header reports whether the file header has been read.
func (r *Reader) Header() bool { return r.header }

// SHA256 is the hex hash of every byte written so far.
func (r *Reader) SHA256() string { return hex.EncodeToString(r.hash.Sum(nil)) }

// Write feeds the next bytes of the file.
func (r *Reader) Write(b []byte) {
	r.hash.Write(b)
	r.Consumed += int64(len(b))
	if r.err != nil {
		return
	}
	r.buf = append(r.buf, b...)
	for r.err == nil {
		n := r.step()
		if n == 0 {
			break
		}
		r.buf = r.buf[n:]
	}
	r.buf = append([]byte(nil), r.buf...)
}

func (r *Reader) step() int {
	if !r.header {
		return r.readHeader()
	}
	if r.Format == "pcap" {
		if len(r.buf) < 16 {
			return 0
		}
		incl := r.order.Uint32(r.buf[8:])
		if incl > 1<<26 {
			r.err = fmt.Errorf("pcap: record of %d bytes", incl)
			return 0
		}
		if len(r.buf) < 16+int(incl) {
			return 0
		}
		sec, frac := r.order.Uint32(r.buf), r.order.Uint32(r.buf[4:])
		unit := time.Microsecond
		if r.nano {
			unit = time.Nanosecond
		}
		r.packet(time.Unix(int64(sec), int64(frac)*int64(unit)).UTC(), incl)
		return 16 + int(incl)
	}
	if len(r.buf) < 12 {
		return 0
	}
	typ, n := r.order.Uint32(r.buf), r.order.Uint32(r.buf[4:])
	if n < 12 || n%4 != 0 || n > 1<<26 {
		r.err = fmt.Errorf("pcapng: block of %d bytes", n)
		return 0
	}
	if len(r.buf) < int(n) {
		return 0
	}
	blk := r.buf[8 : n-4]
	switch typ {
	case 0x0A0D0D0A: // another section
		r.header = false
		return 0 + r.readHeader()
	case 1: // interface description: link type, snap length, if_tsresol
		if len(blk) >= 8 && r.LinkType == 0 {
			r.LinkType = uint32(r.order.Uint16(blk))
			r.SnapLen = r.order.Uint32(blk[4:])
			r.tsres = tsresol(blk[8:], r.order)
		}
	case 6: // enhanced packet
		if len(blk) >= 20 {
			ts := uint64(r.order.Uint32(blk[4:]))<<32 | uint64(r.order.Uint32(blk[8:]))
			r.packet(time.Unix(0, 0).Add(time.Duration(ts)*r.tsres).UTC(), r.order.Uint32(blk[12:]))
		}
	case 3: // simple packet
		if len(blk) >= 4 {
			r.packet(time.Time{}, uint32(len(blk)-4))
		}
	case 2: // obsolete packet block
		if len(blk) >= 20 {
			ts := uint64(r.order.Uint32(blk[4:]))<<32 | uint64(r.order.Uint32(blk[8:]))
			r.packet(time.Unix(0, 0).Add(time.Duration(ts)*r.tsres).UTC(), r.order.Uint32(blk[12:]))
		}
	}
	return int(n)
}

func tsresol(opts []byte, order binary.ByteOrder) time.Duration {
	for len(opts) >= 4 {
		code, l := order.Uint16(opts), int(order.Uint16(opts[2:]))
		if code == 0 || 4+l > len(opts) {
			break
		}
		if code == 9 && l >= 1 {
			v := opts[4]
			if v&0x80 == 0 {
				d := time.Second
				for range v {
					d /= 10
				}
				if d > 0 {
					return d
				}
			}
		}
		opts = opts[4+(l+3)/4*4:]
	}
	return time.Microsecond
}

func (r *Reader) packet(at time.Time, n uint32) {
	r.Packets++
	r.Bytes += int64(n)
	if !at.IsZero() {
		if r.First.IsZero() {
			r.First = at
		}
		r.Last = at
	}
}

func (r *Reader) readHeader() int {
	if len(r.buf) < 4 {
		return 0
	}
	switch m := binary.BigEndian.Uint32(r.buf); m {
	case 0xA1B2C3D4, 0xD4C3B2A1, 0xA1B23C4D, 0x4D3CB2A1:
		if len(r.buf) < 24 {
			return 0
		}
		r.order = binary.ByteOrder(binary.BigEndian)
		if m == 0xD4C3B2A1 || m == 0x4D3CB2A1 {
			r.order = binary.LittleEndian
		}
		r.nano = m == 0xA1B23C4D || m == 0x4D3CB2A1
		r.Format = "pcap"
		r.Version = fmt.Sprintf("%d.%d", r.order.Uint16(r.buf[4:]), r.order.Uint16(r.buf[6:]))
		r.SnapLen = r.order.Uint32(r.buf[16:])
		r.LinkType = r.order.Uint32(r.buf[20:]) & 0x0FFFFFFF
		r.header = true
		return 24
	case 0x0A0D0D0A:
		if len(r.buf) < 16 {
			return 0
		}
		switch binary.BigEndian.Uint32(r.buf[8:]) {
		case 0x1A2B3C4D:
			r.order = binary.BigEndian
		case 0x4D3C2B1A:
			r.order = binary.LittleEndian
		default:
			r.err = errors.New("pcapng: bad byte-order magic")
			return 0
		}
		n := r.order.Uint32(r.buf[4:])
		if n < 28 || n > 1<<20 {
			r.err = fmt.Errorf("pcapng: section header of %d bytes", n)
			return 0
		}
		if len(r.buf) < int(n) {
			return 0
		}
		r.Format = "pcapng"
		r.Version = fmt.Sprintf("%d.%d", r.order.Uint16(r.buf[12:]), r.order.Uint16(r.buf[14:]))
		r.header = true
		return int(n)
	default:
		r.err = fmt.Errorf("pcap: unknown file magic 0x%08x", m)
		return 0
	}
}

// LinkTypeName names common link types.
func LinkTypeName(t uint32) string {
	switch t {
	case 1:
		return "ethernet"
	case 101:
		return "raw"
	case 113:
		return "linux_sll"
	case 127:
		return "ieee802_11_radiotap"
	case 276:
		return "linux_sll2"
	}
	return fmt.Sprintf("linktype_%d", t)
}

// WriteHeader returns a classic little-endian microsecond pcap header.
func WriteHeader(linkType, snapLen uint32) []byte {
	b := make([]byte, 24)
	binary.LittleEndian.PutUint32(b, 0xA1B2C3D4)
	binary.LittleEndian.PutUint16(b[4:], 2)
	binary.LittleEndian.PutUint16(b[6:], 4)
	binary.LittleEndian.PutUint32(b[16:], snapLen)
	binary.LittleEndian.PutUint32(b[20:], linkType)
	return b
}

// WriteRecord returns one classic pcap record.
func WriteRecord(at time.Time, data []byte) []byte {
	b := make([]byte, 16, 16+len(data))
	binary.LittleEndian.PutUint32(b, uint32(at.Unix()))
	binary.LittleEndian.PutUint32(b[4:], uint32(at.Nanosecond()/1000))
	binary.LittleEndian.PutUint32(b[8:], uint32(len(data)))
	binary.LittleEndian.PutUint32(b[12:], uint32(len(data)))
	return append(b, data...)
}
