// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package bwf

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoundTrip(t *testing.T) {
	origin := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	frames := make([][]int16, 4800)
	for i := range frames {
		frames[i] = []int16{int16(i), int16(-i)}
	}
	file := Write(48000, 2, frames, origin, "Hydrophone H1 deployment 7", "Thimble Shoal", 36.98, -76.12)
	h, err := Read(bytes.NewReader(file))
	require.NoError(t, err)
	assert.EqualValues(t, 48000, h.SampleRate)
	assert.EqualValues(t, 2, h.Channels)
	assert.EqualValues(t, 4800, h.Samples())
	assert.Equal(t, "pcm", h.FormatName())
	assert.Equal(t, origin, h.Origination)
	assert.Equal(t, "Hydrophone H1 deployment 7", h.Description)
	assert.Equal(t, "Thimble Shoal", h.LocationName)
	assert.Equal(t, 36.98, *h.Lat)
	assert.True(t, h.Complete(int64(len(file))))
	assert.False(t, h.Complete(int64(len(file)-10)))
}

func TestNotWave(t *testing.T) {
	_, err := Read(bytes.NewReader([]byte("RIFF\x00\x00\x00\x00AVI LIST")))
	assert.Error(t, err)
}
