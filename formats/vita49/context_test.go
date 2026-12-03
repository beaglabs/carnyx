// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package vita49

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var contextHandVector = mustHex(`
4000000A  type=4 (IF context) no TS count=0 size=10 words
0000002A  stream ID
A9200000  CIF0: bits 31 (change), 29 (bandwidth), 27 (RF ref), 24 (ref level), 21 (sample rate)
00001312  bandwidth high: 20 MHz * 2^20
D0000000  bandwidth low
0008F0D1  RF reference high: 2.4 GHz * 2^20
80000000  RF reference low
0000FB00  reference level: -10 dBm * 2^7 in low 16 bits
000017D7  sample rate high: 25 MHz * 2^20
84000000  sample rate low
`)

func TestDecodeContextHand(t *testing.T) {
	p, err := Decode(contextHandVector)
	require.NoError(t, err)
	c, err := DecodeContext(p)
	require.NoError(t, err)
	assert.True(t, c.ChangeIndicator)
	assert.Equal(t, map[string]any{
		"bandwidth_hz":              20e6,
		"rf_reference_frequency_hz": 2.4e9,
		"reference_level_dbm":       -10.0,
		"sample_rate_hz":            25e6,
	}, c.Fields)
	assert.Empty(t, c.Present)
	assert.False(t, c.HasCIFExtensions)
}

func allFixedFields() map[string]any {
	return map[string]any{
		"reference_point_id":               int64(77),
		"bandwidth_hz":                     20e6,
		"if_reference_frequency_hz":        -1.5e6,
		"rf_reference_frequency_hz":        2.4e9,
		"rf_reference_frequency_offset_hz": -250.5,
		"if_band_offset_hz":                1000.25,
		"reference_level_dbm":              -10.5,
		"gain_stage1_db":                   12.25,
		"gain_stage2_db":                   -3.5,
		"over_range_count":                 int64(4),
		"sample_rate_hz":                   25e6,
		"timestamp_adjustment_fs":          int64(-42),
		"timestamp_calibration_time":       int64(1767225600),
		"temperature_c":                    36.5,
		"device_oui":                       int64(0xFFFFFA),
		"device_code":                      int64(0x1234),
		"state_event_indicators":           int64(0xA0000000),
		"data_payload_format":              "0x0000123456789abc",
	}
}

func contextPacket(t *testing.T, c Context) Packet {
	payload, err := EncodeContextPayload(c)
	require.NoError(t, err)
	b, err := Encode(Packet{Header: Header{Type: IFContext}, StreamID: 1, HasStreamID: true, Payload: payload})
	require.NoError(t, err)
	p, err := Decode(b)
	require.NoError(t, err)
	return p
}

func TestContextRoundTrip(t *testing.T) {
	want := Context{ChangeIndicator: true, Fields: allFixedFields()}
	got, err := DecodeContext(contextPacket(t, want))
	require.NoError(t, err)
	assert.Equal(t, want.Fields, got.Fields)
	assert.True(t, got.ChangeIndicator)
}

func TestEncodeContextRejectsUnknownField(t *testing.T) {
	_, err := EncodeContextPayload(Context{Fields: map[string]any{"nope": 1.0}})
	assert.Error(t, err)
}

// payload builds a CIF0 payload by hand: cif0 followed by words.
func payload(cif0 uint32, words ...uint32) []byte {
	b := binary.BigEndian.AppendUint32(nil, cif0)
	for _, w := range words {
		b = binary.BigEndian.AppendUint32(b, w)
	}
	return b
}

func TestContextSkipsINS(t *testing.T) {
	words := []uint32{0x000017D7, 0x84000000} // sample rate 25 MHz
	words = append(words, make([]uint32, 11)...)
	p := Packet{Header: Header{Type: IFContext}, Payload: payload(1<<21|1<<13, words...)}
	c, err := DecodeContext(p)
	require.NoError(t, err)
	assert.Equal(t, 25e6, c.Fields["sample_rate_hz"])
	assert.Equal(t, []string{"formatted_ins"}, c.Present)
}

func TestContextSkipsEphemerisThenReadsNothingElse(t *testing.T) {
	words := make([]uint32, 13+1)
	p := Packet{Header: Header{Type: IFContext}, Payload: payload(1<<12|1<<10, words...)}
	c, err := DecodeContext(p)
	require.NoError(t, err)
	assert.Equal(t, []string{"ecef_ephemeris", "ephemeris_reference_id"}, c.Present)
	assert.Empty(t, c.Fields)
}

func TestContextVariableStops(t *testing.T) {
	p := Packet{Header: Header{Type: IFContext}, Payload: payload(1<<21|1<<9|1<<8, 0x000017D7, 0x84000000, 0xFFFFFFFF, 0xFFFFFFFF)}
	c, err := DecodeContext(p)
	require.NoError(t, err)
	assert.Equal(t, 25e6, c.Fields["sample_rate_hz"])
	assert.Equal(t, []string{"gps_ascii", "context_association_lists"}, c.Present)
}

func TestContextCIF1Skipped(t *testing.T) {
	// CIF0 enables CIF1 (bit 1); the CIF1 word precedes the CIF0 fields.
	p := Packet{Header: Header{Type: IFContext}, Payload: payload(1<<21|1<<1, 0xFFFFFFFF, 0x000017D7, 0x84000000)}
	c, err := DecodeContext(p)
	require.NoError(t, err)
	assert.True(t, c.HasCIFExtensions)
	assert.Equal(t, 25e6, c.Fields["sample_rate_hz"])
}

func TestContextShortPayload(t *testing.T) {
	_, err := DecodeContext(Packet{Header: Header{Type: IFContext}, Payload: payload(1<<21, 0x000017D7)})
	assert.ErrorIs(t, err, ErrTruncated)
	_, err = DecodeContext(Packet{Header: Header{Type: IFContext}})
	assert.ErrorIs(t, err, ErrTruncated)
}

func TestDecodeContextRejectsDataPacket(t *testing.T) {
	_, err := DecodeContext(Packet{Header: Header{Type: IFData}, Payload: payload(0)})
	assert.Error(t, err)
	_, err = DecodeContext(Packet{Header: Header{Type: ExtContext}, Payload: payload(0)})
	assert.Error(t, err)
}

// VITA 49 defines Timestamp Adjustment (CIF0 bit 20) as a 64-bit
// two's-complement count of femtoseconds.
func TestTimestampAdjustmentIsFemtoseconds(t *testing.T) {
	c, err := DecodeContext(Packet{Header: Header{Type: IFContext}, Payload: payload(1<<20, 0xFFFFFFFF, 0xFFFFFC18)})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"timestamp_adjustment_fs": int64(-1000)}, c.Fields)
}

func TestFormattedGPSRoundTrip(t *testing.T) {
	in := Context{Fields: map[string]any{
		"gps_latitude_deg": 38.8895, "gps_longitude_deg": -77.0353, "gps_altitude_m": 12.5, "gps_fix_integer_timestamp": int64(1767225600),
	}}
	payload, err := EncodeContextPayload(in)
	if err != nil {
		t.Fatal(err)
	}
	c, err := DecodeContext(Packet{Header: Header{Type: IFContext}, Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]float64{"gps_latitude_deg": 38.8895, "gps_longitude_deg": -77.0353, "gps_altitude_m": 12.5} {
		got, _ := c.Fields[k].(float64)
		if math.Abs(got-want) > 1e-5 {
			t.Errorf("%s = %v, want %v", k, got, want)
		}
	}
	if _, ok := c.Fields["gps_speed_mps"]; ok {
		t.Error("unspecified speed should be left out")
	}
	if c.Fields["gps_fix_integer_timestamp"] != int64(1767225600) {
		t.Errorf("fix time = %v", c.Fields["gps_fix_integer_timestamp"])
	}
}
