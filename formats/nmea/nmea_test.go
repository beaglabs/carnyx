// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package nmea

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseGGA(t *testing.T) {
	s, err := Parse("$GPGGA,123519,4807.038,N,01131.000,E,1,08,0.9,545.4,M,46.9,M,,*47")
	require.NoError(t, err)
	assert.Equal(t, "GP", s.Talker)
	assert.Equal(t, "GGA", s.Type)
	g := ParseGGA(s)
	assert.True(t, g.HasPos)
	assert.InDelta(t, 48.1173, g.Lat, 1e-4)
	assert.InDelta(t, 11.5167, g.Lon, 1e-4)
	assert.EqualValues(t, 1, g.Quality)
	assert.EqualValues(t, 8, g.Satellites)
	assert.Equal(t, 545.4, g.AltitudeM)
	assert.Equal(t, 12*time.Hour+35*time.Minute+19*time.Second, g.TimeOfDay)
}

func TestChecksum(t *testing.T) {
	_, err := Parse("$GPGGA,123519,4807.038,N,01131.000,E,1,08,0.9,545.4,M,46.9,M,,*48")
	assert.ErrorIs(t, err, ErrChecksum)
	line := Format('$', "GPRMC", "123519", "A", "4807.038", "N", "01131.000", "E", "022.4", "084.4", "230394", "003.1", "W")
	s, err := Parse(line)
	require.NoError(t, err)
	r := ParseRMC(s)
	assert.True(t, r.Valid)
	assert.Equal(t, 22.4, r.SpeedKt)
	assert.Equal(t, time.Date(1994, 3, 23, 0, 0, 0, 0, time.UTC), r.Date)
}

func TestGSV(t *testing.T) {
	s, err := Parse("$GPGSV,2,1,08,01,40,083,46,02,17,308,41,12,07,344,39,14,22,228,45*75")
	require.NoError(t, err)
	g := ParseGSV(s)
	assert.EqualValues(t, 8, g.InView)
	require.Len(t, g.Sats, 4)
	assert.Equal(t, "12", g.Sats[2].PRN)
	assert.Equal(t, 39.0, g.Sats[2].CN0)
}

func TestCoordRoundTrip(t *testing.T) {
	for _, d := range []float64{38.889484, -77.035278, 0.5, -0.25} {
		v, h := FormatCoord(d, true)
		got, ok := Coord(v, h)
		require.True(t, ok)
		assert.True(t, math.Abs(got-d) < 1e-5, "%v → %s %s → %v", d, v, h, got)
	}
}
