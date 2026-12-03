// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package asterix decodes EUROCONTROL ASTERIX data blocks for categories
// 034 (radar service messages), 048 (monoradar target reports) and 062
// (system track data). Every data item of these categories is framed, so
// records can be walked item by item; the items Carnyx reports on are
// interpreted by the Cat* helpers.
package asterix

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// kind is how an item's length is found.
type kind int

const (
	fixed      kind = iota
	variable        // units of n octets; the last bit of each unit is FX
	repetitive      // a one-octet count, then that many n-octet elements
	compound        // a primary subfield (FX-extended bitmap), then present subfields
	explicit        // a one-octet length that includes itself
	spare           // never present
)

type itemSpec struct {
	id   string // "010", "RE", …
	kind kind
	n    int
	subs []itemSpec // compound subfields in bit order (spares as kind spare)
}

func f(id string, n int) itemSpec         { return itemSpec{id: id, kind: fixed, n: n} }
func v(id string, n int) itemSpec         { return itemSpec{id: id, kind: variable, n: n} }
func r(id string, n int) itemSpec         { return itemSpec{id: id, kind: repetitive, n: n} }
func c(id string, s ...itemSpec) itemSpec { return itemSpec{id: id, kind: compound, subs: s} }
func x(id string) itemSpec                { return itemSpec{id: id, kind: explicit} }

var sp = itemSpec{kind: spare}

// uaps are the user application profiles, in FRN order (FX bits implied).
var uaps = map[uint8][]itemSpec{
	34: {
		f("010", 2), f("000", 1), f("030", 3), f("020", 1), f("041", 2),
		c("050", f("COM", 1), sp, sp, f("PSR", 1), f("SSR", 1), f("MDS", 2)),
		r("070", 2),
		f("100", 8), f("110", 1), f("120", 8), f("090", 2), x("RE"), x("SP"),
	},
	48: {
		f("010", 2), f("140", 3), v("020", 1), f("040", 4), f("070", 2), f("090", 2),
		c("130", f("SRL", 1), f("SRR", 1), f("SAM", 1), f("PRL", 1), f("PAM", 1), f("RPD", 1), f("APD", 1)),
		f("220", 3), f("240", 6), r("250", 8), f("161", 2), f("042", 4), f("200", 4), v("170", 1),
		f("210", 4), v("030", 1), f("080", 2), f("100", 4), f("110", 2), c("120", f("CAL", 2), r("RDS", 6)), f("230", 2),
		f("260", 7), f("055", 1), f("050", 2), f("065", 1), f("060", 2), x("SP"), x("RE"),
	},
	62: {
		f("010", 2), sp, f("015", 1), f("070", 3), f("105", 8), f("100", 6), f("185", 4),
		f("210", 2), f("060", 2), f("245", 7),
		c("380",
			f("ADR", 3), f("ID", 6), f("MHG", 2), f("IAS", 2), f("TAS", 2), f("SAL", 2), f("FSS", 2),
			f("TIS", 1), r("TID", 15), f("COM", 2), f("SAB", 2), f("ACS", 7), f("BVR", 2), f("GVR", 2),
			f("RAN", 2), f("TAR", 2), f("TAN", 2), f("GSP", 2), f("VUN", 1), f("MET", 8), f("EMC", 1),
			f("POS", 6), f("GAL", 2), f("PUN", 1), r("MB", 8), f("IAR", 2), f("MAC", 2), f("BPS", 2)),
		f("040", 2), v("080", 1),
		c("290", f("TRK", 1), f("PSR", 1), f("SSR", 1), f("MDS", 1), f("ADS", 2), f("ES", 1), f("VDL", 1), f("UAT", 1), f("LOP", 1), f("MLT", 1)),
		f("200", 1),
		c("295", f("MFL", 1), f("MD1", 1), f("MD2", 1), f("MDA", 1), f("MD4", 1), f("MD5", 1), f("MHG", 1),
			f("IAS", 1), f("TAS", 1), f("SAL", 1), f("FSS", 1), f("TID", 1), f("COM", 1), f("SAB", 1),
			f("ACS", 1), f("BVR", 1), f("GVR", 1), f("RAN", 1), f("TAR", 1), f("TAN", 1), f("GSP", 1),
			f("VUN", 1), f("MET", 1), f("EMC", 1), f("POS", 1), f("GAL", 1), f("PUN", 1), f("MB", 1),
			f("IAR", 1), f("MAC", 1), f("BPS", 1)),
		f("136", 2), f("130", 2), f("135", 2), f("220", 2),
		c("390", f("TAG", 2), f("CSN", 7), f("IFI", 4), f("FCT", 1), f("TAC", 4), f("WTC", 1), f("DEP", 4),
			f("DST", 4), f("RDS", 3), f("CFL", 2), f("CTL", 2), r("TOD", 4), f("AST", 6), f("STS", 1),
			f("STD", 7), f("STA", 7), f("PEM", 3), f("PEC", 7)),
		v("270", 1), f("300", 1),
		c("110", f("SUM", 1), f("PMN", 4), f("POS", 6), f("GA", 2), f("EM1", 2), f("TOS", 1), f("XP", 1)),
		f("120", 2), v("510", 3),
		c("500", f("APC", 4), f("COV", 2), f("APW", 4), f("AGA", 1), f("ABA", 1), f("ATV", 2), f("AA", 2), f("ARC", 1)),
		c("340", f("SID", 2), f("POS", 4), f("HEI", 2), f("MDC", 2), f("MDA", 2), f("TYP", 1)),
		sp, sp, sp, sp, sp, x("RE"), x("SP"),
	},
}

// Supported reports whether a category can be decoded.
func Supported(cat uint8) bool { _, ok := uaps[cat]; return ok }

// Record is one decoded record: its items' raw bytes by item id ("010").
// Compound items also have their subfields as "<item>/<sub>" ("380/ADR").
type Record struct {
	Category uint8
	Items    map[string][]byte
	// Raw is the record's bytes, FSPEC included.
	Raw []byte
	// Offset is where the record starts in its datagram.
	Offset int
}

// Block is one data block.
type Block struct {
	Category uint8
	Records  []Record
	// Offset is where the block starts in the datagram.
	Offset int
	Len    int
}

// ErrTruncated is wrapped by errors for data that ends too soon.
var ErrTruncated = errors.New("asterix: truncated")

// Split returns the data blocks in a datagram. Blocks of unsupported
// categories are returned without records.
func Split(b []byte) ([]Block, error) {
	var out []Block
	off := 0
	for off < len(b) {
		if len(b)-off < 3 {
			return out, fmt.Errorf("%w: block header", ErrTruncated)
		}
		cat := b[off]
		n := int(binary.BigEndian.Uint16(b[off+1:]))
		if n < 3 || off+n > len(b) {
			return out, fmt.Errorf("%w: block of %d bytes at %d, datagram is %d", ErrTruncated, n, off, len(b))
		}
		blk := Block{Category: cat, Offset: off, Len: n}
		if Supported(cat) {
			recs, err := decodeRecords(cat, b[off+3:off+n], off+3)
			blk.Records = recs
			if err != nil {
				return append(out, blk), fmt.Errorf("asterix: CAT %03d: %w", cat, err)
			}
		}
		out = append(out, blk)
		off += n
	}
	return out, nil
}

func decodeRecords(cat uint8, b []byte, at int) ([]Record, error) {
	uap := uaps[cat]
	var out []Record
	for len(b) > 0 {
		frns, n, err := fspec(b)
		if err != nil {
			return out, err
		}
		rec := Record{Category: cat, Items: map[string][]byte{}}
		off := n
		for _, frn := range frns {
			if frn > len(uap) {
				return out, fmt.Errorf("FRN %d beyond the UAP", frn)
			}
			spec := uap[frn-1]
			l, err := itemLen(spec, b[off:])
			if err != nil {
				return out, fmt.Errorf("item %s: %w", spec.id, err)
			}
			if spec.kind == spare {
				return out, fmt.Errorf("spare FRN %d set", frn)
			}
			rec.Items[spec.id] = b[off : off+l]
			if spec.kind == compound {
				splitCompound(spec, b[off:off+l], rec.Items)
			}
			off += l
		}
		rec.Raw, rec.Offset = b[:off], at
		out = append(out, rec)
		b = b[off:]
		at += off
	}
	return out, nil
}

// fspec returns the 1-based field reference numbers set, and the FSPEC length.
func fspec(b []byte) ([]int, int, error) {
	var frns []int
	for i := 0; ; i++ {
		if i >= len(b) {
			return nil, 0, fmt.Errorf("%w: FSPEC", ErrTruncated)
		}
		for bit := 0; bit < 7; bit++ {
			if b[i]&(0x80>>bit) != 0 {
				frns = append(frns, i*7+bit+1)
			}
		}
		if b[i]&1 == 0 {
			return frns, i + 1, nil
		}
	}
}

func itemLen(s itemSpec, b []byte) (int, error) {
	need := func(n int) (int, error) {
		if n > len(b) {
			return 0, fmt.Errorf("%w: need %d bytes, have %d", ErrTruncated, n, len(b))
		}
		return n, nil
	}
	switch s.kind {
	case fixed:
		return need(s.n)
	case variable:
		for l := s.n; ; l += s.n {
			if _, err := need(l); err != nil {
				return 0, err
			}
			if b[l-1]&1 == 0 {
				return l, nil
			}
		}
	case repetitive:
		if _, err := need(1); err != nil {
			return 0, err
		}
		return need(1 + int(b[0])*s.n)
	case explicit:
		if _, err := need(1); err != nil {
			return 0, err
		}
		if b[0] < 1 {
			return 0, errors.New("explicit length 0")
		}
		return need(int(b[0]))
	case compound:
		frns, off, err := fspec(b)
		if err != nil {
			return 0, err
		}
		for _, frn := range frns {
			if frn > len(s.subs) || s.subs[frn-1].kind == spare {
				return 0, fmt.Errorf("subfield %d not defined", frn)
			}
			l, err := itemLen(s.subs[frn-1], b[off:])
			if err != nil {
				return 0, err
			}
			off += l
		}
		return off, nil
	}
	return 0, errors.New("spare item")
}

func splitCompound(s itemSpec, b []byte, into map[string][]byte) {
	frns, off, _ := fspec(b)
	for _, frn := range frns {
		sub := s.subs[frn-1]
		l, _ := itemLen(sub, b[off:])
		into[s.id+"/"+sub.id] = b[off : off+l]
		off += l
	}
}

// Encode builds one data block from records given as item bytes by id. The
// caller supplies each item's bytes already framed (FX bits, counts,
// compound primary subfields); Encode orders them by the UAP and writes
// FSPECs. Compound items may instead be given as "<item>/<sub>" subfields.
func Encode(cat uint8, records []map[string][]byte) ([]byte, error) {
	uap, ok := uaps[cat]
	if !ok {
		return nil, fmt.Errorf("asterix: CAT %03d not supported", cat)
	}
	var body []byte
	for _, items := range records {
		var frns []int
		var data []byte
		used := 0
		for i, spec := range uap {
			item, have := items[spec.id]
			if !have && spec.kind == compound {
				item, have = encodeCompound(spec, items)
			}
			if !have || spec.kind == spare {
				continue
			}
			used++
			frns = append(frns, i+1)
			data = append(data, item...)
		}
		for k := range items {
			found := false
			for _, spec := range uap {
				if spec.id == k || (spec.kind == compound && len(k) > len(spec.id) && k[:len(spec.id)+1] == spec.id+"/") {
					found = true
				}
			}
			if !found {
				return nil, fmt.Errorf("asterix: CAT %03d has no item %s", cat, k)
			}
		}
		body = append(body, buildFSPEC(frns)...)
		body = append(body, data...)
	}
	out := []byte{cat, 0, 0}
	binary.BigEndian.PutUint16(out[1:], uint16(3+len(body)))
	return append(out, body...), nil
}

func encodeCompound(s itemSpec, items map[string][]byte) ([]byte, bool) {
	var frns []int
	var data []byte
	for i, sub := range s.subs {
		if b, ok := items[s.id+"/"+sub.id]; ok && sub.kind != spare {
			frns = append(frns, i+1)
			data = append(data, b...)
		}
	}
	if len(frns) == 0 {
		return nil, false
	}
	return append(buildFSPEC(frns), data...), true
}

func buildFSPEC(frns []int) []byte {
	maxFRN := 0
	for _, f := range frns {
		maxFRN = max(maxFRN, f)
	}
	n := max(1, (maxFRN+6)/7)
	b := make([]byte, n)
	for _, f := range frns {
		b[(f-1)/7] |= 0x80 >> ((f - 1) % 7)
	}
	for i := 0; i < n-1; i++ {
		b[i] |= 1
	}
	return b
}
