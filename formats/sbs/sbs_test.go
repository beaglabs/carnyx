// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package sbs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	m, err := Parse("MSG,3,1,1,A1B2C3,1,2026/12/03,12:00:01.000,2026/12/03,12:00:01.000,,31000,,,36.80000,-76.60000,,,0,0,0,0")
	require.NoError(t, err)
	assert.Equal(t, 3, m.Type)
	assert.Equal(t, "a1b2c3", m.ICAO)
	assert.Equal(t, 31000.0, *m.AltFt)
	assert.Equal(t, 36.8, *m.Lat)
	assert.Equal(t, time.Date(2026, 12, 3, 12, 0, 1, 0, time.UTC), m.Generated)
	m, err = Parse("MSG,1,1,1,A1B2C3,1,2026/12/03,12:00:01.000,2026/12/03,12:00:01.000,AAL1942 ,,,,,,,,,,,")
	require.NoError(t, err)
	assert.Equal(t, "AAL1942", m.Callsign)
	_, err = Parse("STA,,5,179,400AE7,10103,2008/11/28,14:58:51.153,2008/11/28,14:58:51.153,RM")
	assert.ErrorIs(t, err, ErrNotMessage)
	_, err = Parse("MSG,3,1,1,ZZZZZZ,1,,,,,,,,,,,,,,,,")
	assert.Error(t, err)
}
