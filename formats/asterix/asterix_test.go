// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package asterix

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptr(v float64) *float64 { return &v }

func TestCat062RoundTrip(t *testing.T) {
	in := Track{SAC: 12, SIC: 4, TimeOfDay: 12*time.Hour + 30*time.Second, HasTime: true, Number: 118,
		Lat: ptr(36.9), Lon: ptr(-76.3), SpeedKt: ptr(250), HeadingDeg: ptr(90), Mode3A: "4521", Callsign: "AAL1942",
		ModeS: "a1b2c3", FL: ptr(310), ClimbFpm: ptr(-500), Began: true}
	items := EncodeCat062(in)
	items["380/TAS"] = []byte{0x01, 0x90} // a subfield Carnyx doesn't read, to prove framing skips it
	items["290/PSR"] = []byte{4}
	blk, err := Encode(62, []map[string][]byte{items, EncodeCat062(Track{SAC: 12, SIC: 4, Number: 7, Ended: true})})
	require.NoError(t, err)
	blocks, err := Split(blk)
	require.NoError(t, err)
	require.Len(t, blocks, 1)
	require.Len(t, blocks[0].Records, 2)
	got, ok := Cat062(blocks[0].Records[0])
	require.True(t, ok)
	assert.EqualValues(t, 118, got.Number)
	assert.InDelta(t, 36.9, *got.Lat, 1e-5)
	assert.InDelta(t, -76.3, *got.Lon, 1e-5)
	assert.InDelta(t, 250, *got.SpeedKt, 0.5)
	assert.InDelta(t, 90, *got.HeadingDeg, 0.2)
	assert.Equal(t, "4521", got.Mode3A)
	assert.Equal(t, "AAL1942", got.Callsign)
	assert.Equal(t, "a1b2c3", got.ModeS)
	assert.Equal(t, 31000.0, *got.AltitudeFt())
	assert.True(t, got.Began)
	assert.Equal(t, 12*time.Hour+30*time.Second, got.TimeOfDay)
	end, _ := Cat062(blocks[0].Records[1])
	assert.True(t, end.Ended)
}

func TestCat034And048(t *testing.T) {
	nogo, ovl := false, false
	svc := Service{SAC: 12, SIC: 4, MessageType: 1, HasTime: true, TimeOfDay: time.Hour, RotationS: ptr(4.8), NoGo: &nogo, Overload: &ovl, Position: &[3]float64{36.95, -76.33, 30}}
	b34, err := Encode(34, []map[string][]byte{EncodeCat034(svc)})
	require.NoError(t, err)
	b48, err := Encode(48, []map[string][]byte{EncodeCat048(Plot{SAC: 12, SIC: 4, Type: 5, RangeNM: 41.5, AzimuthDeg: 271, ModeS: "a1b2c3", Mode3A: "4521", FL: ptr(310)})})
	require.NoError(t, err)
	blocks, err := Split(append(b34, b48...))
	require.NoError(t, err)
	require.Len(t, blocks, 2)
	s, ok := Cat034(blocks[0].Records[0])
	require.True(t, ok)
	assert.Equal(t, "north_marker", MessageTypeName(s.MessageType))
	assert.InDelta(t, 4.8, *s.RotationS, 0.01)
	assert.False(t, *s.NoGo)
	assert.InDelta(t, 36.95, s.Position[0], 1e-4)
	p, ok := Cat048(blocks[1].Records[0])
	require.True(t, ok)
	assert.Equal(t, "roll_call", PlotTypeName(p.Type))
	assert.Equal(t, "a1b2c3", p.ModeS)
	assert.Equal(t, "4521", p.Mode3A)
	assert.Equal(t, 310.0, *p.FL)
	assert.InDelta(t, 41.5, p.RangeNM, 0.01)
}

func TestTruncated(t *testing.T) {
	blk, _ := Encode(62, []map[string][]byte{EncodeCat062(Track{SAC: 1, SIC: 2, Number: 3, Lat: ptr(1), Lon: ptr(2)})})
	_, err := Split(blk[:len(blk)-2])
	assert.ErrorIs(t, err, ErrTruncated)
	blk[1], blk[2] = 0, byte(len(blk)-2)
	_, err = Split(blk[:len(blk)-2])
	assert.Error(t, err)
}

func FuzzSplit(f *testing.F) {
	blk, _ := Encode(62, []map[string][]byte{EncodeCat062(Track{SAC: 1, SIC: 2, Number: 3})})
	f.Add(blk)
	f.Fuzz(func(t *testing.T, b []byte) {
		blocks, _ := Split(b)
		for _, bl := range blocks {
			for _, r := range bl.Records {
				Cat034(r)
				Cat048(r)
				Cat062(r)
			}
		}
	})
}
