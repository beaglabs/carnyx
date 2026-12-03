// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package ubx

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFrameRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 3, 14, 0, 5, 250_000_000, time.UTC)
	b := Encode(ClassNAV, IDNavPVT, EncodePVT(PVT{Time: at, FixType: 3, NumSV: 11, Lat: 38.8895, Lon: -77.0353, HeightMSLM: 21.5, SpeedMps: 1.2, HeadingDeg: 270.5, PDOP: 1.4}))
	assert.Equal(t, 100, Len(b))
	f, err := Decode(b)
	require.NoError(t, err)
	assert.Equal(t, "NAV-PVT", f.Name())
	p, err := DecodePVT(f.Payload)
	require.NoError(t, err)
	assert.Equal(t, at, p.Time)
	assert.InDelta(t, 38.8895, p.Lat, 1e-7)
	assert.InDelta(t, -77.0353, p.Lon, 1e-7)
	assert.Equal(t, 21.5, p.HeightMSLM)
	assert.EqualValues(t, 3, p.FixType)
	assert.InDelta(t, 270.5, p.HeadingDeg, 1e-5)

	b[10] ^= 1
	_, err = Decode(b)
	assert.ErrorIs(t, err, ErrChecksum)
}

func TestStatusAndRF(t *testing.T) {
	s, err := DecodeStatus(EncodeStatus(Status{GPSFix: 3, FixOK: true, SpoofDet: SpoofDetected}))
	require.NoError(t, err)
	assert.EqualValues(t, SpoofDetected, s.SpoofDet)
	assert.True(t, s.FixOK)

	blocks, err := DecodeMonRF(EncodeMonRF([]RFBlock{{BlockID: 0, JamState: JamCritical, AGCCount: 1200, JamInd: 210}, {BlockID: 1, JamState: JamOK, AGCCount: 5000, JamInd: 3}}))
	require.NoError(t, err)
	require.Len(t, blocks, 2)
	assert.EqualValues(t, 210, blocks[0].JamInd)
	assert.EqualValues(t, JamCritical, blocks[0].JamState)
	assert.EqualValues(t, 5000, blocks[1].AGCCount)

	sats, err := DecodeSat(EncodeSat([]Sat{{GNSS: 0, SV: 12, CN0: 44, Elev: 40, Azim: 300, Used: true}, {GNSS: 2, SV: 3, CN0: 31}}))
	require.NoError(t, err)
	assert.Equal(t, Sat{GNSS: 0, SV: 12, CN0: 44, Elev: 40, Azim: 300, Used: true}, sats[0])
	assert.Equal(t, "galileo", GNSSName(sats[1].GNSS))
}
