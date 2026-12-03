// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package ais

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A published type 1 example (gpsd AIVDM documentation).
func TestDecodeType1(t *testing.T) {
	a := NewAssembler()
	s, err := a.Add("!AIVDM,1,1,,B,15M67FC000G?ufbE`FepT@3n00Sa,0*5C")
	require.NoError(t, err)
	require.True(t, s.Complete)
	m, err := Decode(s.Payload, s.Fill)
	require.NoError(t, err)
	assert.Equal(t, 1, m.Type)
	assert.EqualValues(t, 366053209, m.MMSI)
	require.NotNil(t, m.Lat)
	assert.InDelta(t, 37.80, *m.Lat, 0.01)
	assert.InDelta(t, -122.34, *m.Lon, 0.01)
}

func TestRoundTripStaticTwoFragments(t *testing.T) {
	w := (&Writer{}).U(5, 6).U(0, 2).U(366999000, 30).U(0, 2).U(9123456, 30).T("WDC1234", 42).T("ATLANTIC STAR", 120).U(80, 8).
		U(150, 9).U(30, 9).U(10, 6).U(12, 6).U(1, 4).U(12, 4).U(3, 5).U(14, 5).U(0, 6).U(95, 8).T("NORFOLK", 120).U(0, 1).U(0, 1)
	payload, fill := w.Armor()
	lines := Sentences(payload, fill, 3, "A", time.Unix(1796299200, 0))
	a := NewAssembler()
	var got Sentence
	for _, l := range strings.Split(strings.TrimSpace(lines), "\r\n") {
		s, err := a.Add(l)
		require.NoError(t, err)
		if s.Complete {
			got = s
		}
	}
	require.True(t, got.Complete)
	m, err := Decode(got.Payload, got.Fill)
	require.NoError(t, err)
	assert.Equal(t, 5, m.Type)
	assert.Equal(t, "ATLANTIC STAR", m.Name)
	assert.Equal(t, "WDC1234", m.Callsign)
	assert.Equal(t, 80, m.ShipType)
	assert.Equal(t, "Tanker", ShipTypeName(m.ShipType))
	assert.Equal(t, 180, m.LengthM)
	assert.Equal(t, 9.5, m.DraughtM)
	assert.Equal(t, "NORFOLK", m.Dest)
}

func TestTagBlockTime(t *testing.T) {
	w := (&Writer{}).U(18, 6).U(0, 2).U(338000111, 30).U(0, 8).U(52, 10).U(0, 1).S(-45797400, 28).S(22168200, 27).U(2700, 12).U(270, 9).U(0, 6).U(0, 29)
	payload, fill := w.Armor()
	line := strings.TrimSpace(Sentences(payload, fill, 0, "B", time.Unix(1796299260, 0)))
	s, err := NewAssembler().Add(line)
	require.NoError(t, err)
	assert.Equal(t, time.Unix(1796299260, 0).UTC(), s.Time)
	m, err := Decode(s.Payload, s.Fill)
	require.NoError(t, err)
	assert.Equal(t, 18, m.Type)
	assert.InDelta(t, -76.329, *m.Lon, 1e-4)
	assert.InDelta(t, 36.947, *m.Lat, 1e-4)
	assert.Equal(t, 5.2, *m.SOGKt)
	assert.Equal(t, 270.0, *m.Heading)
}
