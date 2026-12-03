// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package raven

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const table = "Selection\tView\tChannel\tBegin Time (s)\tEnd Time (s)\tLow Freq (Hz)\tHigh Freq (Hz)\tBegin File\tAnnotation\n" +
	"1\tWaveform 1\t1\t2.5\t4.0\t\t\tH1.wav\tcargo ship\n" +
	"1\tSpectrogram 1\t1\t2.5\t4.0\t40\t900\tH1.wav\tcargo ship\n" +
	"2\tSpectrogram 1\t2\t7.25\t7.5\t1200\t5200\tH1.wav\tdolphin\n"

func TestParse(t *testing.T) {
	sels, err := Parse(table)
	require.NoError(t, err)
	require.Len(t, sels, 2)
	assert.Equal(t, "Waveform 1", sels[0].View)
	assert.Equal(t, 2.5, sels[0].BeginS)
	assert.Equal(t, 40.0, *sels[0].LowHz, "the band comes from the spectrogram row")
	assert.EqualValues(t, 2, sels[1].Channel)
	assert.Equal(t, 5200.0, *sels[1].HighHz)
	assert.Equal(t, "dolphin", sels[1].Fields["Annotation"])
	assert.Equal(t, "H1.wav", sels[1].BeginFile)
	_, err = Parse("Selection\tView\n1\tx\n")
	assert.Error(t, err)
}
