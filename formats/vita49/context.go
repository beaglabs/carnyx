// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package vita49

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
)

// Context holds the decoded CIF0 portion of a context packet.
type Context struct {
	// ChangeIndicator is CIF0 bit 31: some context field changed.
	ChangeIndicator bool
	// Fields holds every decoded field, keyed by body field name. Numeric
	// values are float64 (scaled engineering units) or int64; raw 64-bit
	// words that may not fit a signed integer are hex strings.
	Fields map[string]any
	// Present lists CIF0 fields that were present but not decoded.
	Present []string
	// HasCIFExtensions is set when CIF1, CIF2, CIF3 or CIF7 are enabled.
	// Their fields are not decoded.
	HasCIFExtensions bool
}

const (
	radix20 = 1 << 20
	radix7  = 1 << 7
	radix6  = 1 << 6
)

type cifField struct {
	bit    uint
	words  int
	names  []string
	decode func(w []uint32, m map[string]any)
	encode func(m map[string]any) ([]uint32, error)
}

func u64(w []uint32) uint64     { return uint64(w[0])<<32 | uint64(w[1]) }
func split64(v uint64) []uint32 { return []uint32{uint32(v >> 32), uint32(v)} }

func num(m map[string]any, k string) (float64, error) {
	switch v := m[k].(type) {
	case float64:
		return v, nil
	case int64:
		return float64(v), nil
	case int:
		return float64(v), nil
	default:
		return 0, fmt.Errorf("field %s: want a number, got %T", k, m[k])
	}
}

func wordField(bit uint, name string) cifField {
	return cifField{bit: bit, words: 1, names: []string{name},
		decode: func(w []uint32, m map[string]any) { m[name] = int64(w[0]) },
		encode: func(m map[string]any) ([]uint32, error) {
			v, err := num(m, name)
			return []uint32{uint32(int64(v))}, err
		}}
}

func freqField(bit uint, name string, signed bool) cifField {
	return cifField{bit: bit, words: 2, names: []string{name},
		decode: func(w []uint32, m map[string]any) {
			if signed {
				m[name] = float64(int64(u64(w))) / radix20
			} else {
				m[name] = float64(u64(w)) / radix20
			}
		},
		encode: func(m map[string]any) ([]uint32, error) {
			v, err := num(m, name)
			return split64(uint64(int64(math.Round(v * radix20)))), err
		}}
}

func low16Field(bit uint, name string, radix float64) cifField {
	return cifField{bit: bit, words: 1, names: []string{name},
		decode: func(w []uint32, m map[string]any) { m[name] = float64(int16(w[0])) / radix },
		encode: func(m map[string]any) ([]uint32, error) {
			v, err := num(m, name)
			return []uint32{uint32(uint16(int16(math.Round(v * radix))))}, err
		}}
}

func skipField(bit uint, words int, name string) cifField {
	return cifField{bit: bit, words: words, names: []string{name}}
}

// cif0Fields lists the fixed-length CIF0 fields in payload order.
var cif0Fields = []cifField{
	wordField(30, "reference_point_id"),
	freqField(29, "bandwidth_hz", false),
	freqField(28, "if_reference_frequency_hz", true),
	freqField(27, "rf_reference_frequency_hz", true),
	freqField(26, "rf_reference_frequency_offset_hz", true),
	freqField(25, "if_band_offset_hz", true),
	low16Field(24, "reference_level_dbm", radix7),
	{bit: 23, words: 1, names: []string{"gain_stage1_db", "gain_stage2_db"},
		decode: func(w []uint32, m map[string]any) {
			m["gain_stage1_db"] = float64(int16(w[0])) / radix7
			m["gain_stage2_db"] = float64(int16(w[0]>>16)) / radix7
		},
		encode: func(m map[string]any) ([]uint32, error) {
			s1, err1 := num(m, "gain_stage1_db")
			s2, err2 := num(m, "gain_stage2_db")
			lo := uint32(uint16(int16(math.Round(s1 * radix7))))
			hi := uint32(uint16(int16(math.Round(s2 * radix7))))
			return []uint32{hi<<16 | lo}, errors.Join(err1, err2)
		}},
	wordField(22, "over_range_count"),
	freqField(21, "sample_rate_hz", false),
	{bit: 20, words: 2, names: []string{"timestamp_adjustment_fs"},
		decode: func(w []uint32, m map[string]any) { m["timestamp_adjustment_fs"] = int64(u64(w)) },
		encode: func(m map[string]any) ([]uint32, error) {
			v, err := num(m, "timestamp_adjustment_fs")
			return split64(uint64(int64(v))), err
		}},
	wordField(19, "timestamp_calibration_time"),
	low16Field(18, "temperature_c", radix6),
	{bit: 17, words: 2, names: []string{"device_oui", "device_code"},
		decode: func(w []uint32, m map[string]any) {
			m["device_oui"] = int64(w[0] & 0xFFFFFF)
			m["device_code"] = int64(w[1] & 0xFFFF)
		},
		encode: func(m map[string]any) ([]uint32, error) {
			oui, err1 := num(m, "device_oui")
			code, err2 := num(m, "device_code")
			return []uint32{uint32(oui) & 0xFFFFFF, uint32(code) & 0xFFFF}, errors.Join(err1, err2)
		}},
	wordField(16, "state_event_indicators"),
	{bit: 15, words: 2, names: []string{"data_payload_format"},
		decode: func(w []uint32, m map[string]any) { m["data_payload_format"] = fmt.Sprintf("0x%016x", u64(w)) },
		encode: func(m map[string]any) ([]uint32, error) {
			s, ok := m["data_payload_format"].(string)
			if !ok {
				return nil, fmt.Errorf("field data_payload_format: want a hex string, got %T", m["data_payload_format"])
			}
			v, err := strconv.ParseUint(s, 0, 64)
			return split64(v), err
		}},
	{bit: 14, words: 11, names: append([]string{"gps_oui", "gps_fix_integer_timestamp"}, gpsNames...), decode: decodeGPS, encode: encodeGPS},
	skipField(13, 11, "formatted_ins"),
	skipField(12, 13, "ecef_ephemeris"),
	skipField(11, 13, "relative_ephemeris"),
	skipField(10, 1, "ephemeris_reference_id"),
}

// variableFields are CIF0 fields whose length depends on their content. They
// come after all fixed fields; decoding stops at the first one.
var variableFields = []struct {
	bit  uint
	name string
}{{9, "gps_ascii"}, {8, "context_association_lists"}}

// cifEnableBits are the CIF0 bits that enable CIF1, CIF2, CIF3 and CIF7.
var cifEnableBits = []uint{1, 2, 3, 7}

// DecodeContext decodes the CIF0 fields of an IF context packet. Extension
// context packets have vendor-defined payloads and are rejected.
func DecodeContext(p Packet) (Context, error) {
	if p.Header.Type != IFContext {
		return Context{}, fmt.Errorf("vita49: packet type %d is not an IF context packet", p.Header.Type)
	}
	b := p.Payload
	if len(b) < 4 {
		return Context{}, fmt.Errorf("%w: context packet has no CIF0 word", ErrTruncated)
	}
	cif0 := binary.BigEndian.Uint32(b)
	c := Context{ChangeIndicator: cif0&(1<<31) != 0, Fields: map[string]any{}}
	off := 4
	for _, bit := range cifEnableBits {
		if cif0&(1<<bit) != 0 {
			c.HasCIFExtensions = true
			off += 4
		}
	}
	for _, f := range cif0Fields {
		if cif0&(1<<f.bit) == 0 {
			continue
		}
		end := off + f.words*4
		if end > len(b) {
			return Context{}, fmt.Errorf("%w: field %s needs %d bytes, %d remain", ErrTruncated, f.names[0], f.words*4, len(b)-off)
		}
		if f.decode == nil {
			c.Present = append(c.Present, f.names[0])
		} else {
			w := make([]uint32, f.words)
			for i := range w {
				w[i] = binary.BigEndian.Uint32(b[off+4*i:])
			}
			f.decode(w, c.Fields)
		}
		off = end
	}
	for _, v := range variableFields {
		if cif0&(1<<v.bit) != 0 {
			c.Present = append(c.Present, v.name)
		}
	}
	return c, nil
}

// EncodeContextPayload encodes the fixed CIF0 fields in c.Fields, plus the
// change indicator, as a context packet payload. Unknown or skipped field
// names are an error.
func EncodeContextPayload(c Context) ([]byte, error) {
	known := map[string]bool{}
	var cif0 uint32
	if c.ChangeIndicator {
		cif0 |= 1 << 31
	}
	var words []uint32
	for _, f := range cif0Fields {
		if f.encode == nil {
			continue
		}
		have := false
		for _, n := range f.names {
			known[n] = true
			if _, ok := c.Fields[n]; ok {
				have = true
			}
		}
		if !have {
			continue
		}
		w, err := f.encode(c.Fields)
		if err != nil {
			return nil, err
		}
		cif0 |= 1 << f.bit
		words = append(words, w...)
	}
	for k := range c.Fields {
		if !known[k] {
			return nil, fmt.Errorf("vita49: cannot encode context field %q", k)
		}
	}
	b := binary.BigEndian.AppendUint32(nil, cif0)
	for _, w := range words {
		b = binary.BigEndian.AppendUint32(b, w)
	}
	return b, nil
}

// Formatted GPS (CIF0 bit 14): position fix fields, in the field names below.
// Words holding 0x7FFFFFFF ("unspecified") are left out.
var gpsNames = []string{"gps_latitude_deg", "gps_longitude_deg", "gps_altitude_m", "gps_speed_mps", "gps_heading_deg", "gps_track_deg", "gps_magnetic_variation_deg"}

// gpsRadix is each name's fixed-point divisor: angles have 22 fractional
// bits, altitude 5 and speed 16.
var gpsRadix = []float64{1 << 22, 1 << 22, 1 << 5, 1 << 16, 1 << 22, 1 << 22, 1 << 22}

const gpsUnspecified = 0x7FFFFFFF

func decodeGPS(w []uint32, m map[string]any) {
	if oui := w[0] & 0xFFFFFF; oui != 0 {
		m["gps_oui"] = int64(oui)
	}
	if w[1] != 0xFFFFFFFF {
		m["gps_fix_integer_timestamp"] = int64(w[1])
	}
	for i, name := range gpsNames {
		if v := w[4+i]; v != gpsUnspecified {
			m[name] = float64(int32(v)) / gpsRadix[i]
		}
	}
}

func encodeGPS(m map[string]any) ([]uint32, error) {
	w := make([]uint32, 11)
	w[1] = 0xFFFFFFFF
	w[2], w[3] = 0xFFFFFFFF, 0xFFFFFFFF
	if _, ok := m["gps_oui"]; ok {
		oui, err := num(m, "gps_oui")
		if err != nil {
			return nil, err
		}
		w[0] = uint32(oui) & 0xFFFFFF
	}
	if _, ok := m["gps_fix_integer_timestamp"]; ok {
		ts, err := num(m, "gps_fix_integer_timestamp")
		if err != nil {
			return nil, err
		}
		w[1] = uint32(ts)
	}
	for i, name := range gpsNames {
		w[4+i] = gpsUnspecified
		if _, ok := m[name]; !ok {
			continue
		}
		v, err := num(m, name)
		if err != nil {
			return nil, err
		}
		w[4+i] = uint32(int32(math.Round(v * gpsRadix[i])))
	}
	return w, nil
}
