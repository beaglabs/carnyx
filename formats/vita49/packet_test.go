// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package vita49

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// handVector is written word by word from the packet layout, not produced by
// Encode, so it checks the decoder against the format rather than against
// our own encoder.
var handVector = mustHex(`
1C630009  type=1 C=1 T=1 TSI=UTC TSF=real-time count=3 size=9 words
0000002A  stream ID
00FFFFFA  class ID word 1: OUI FF-FF-FA
00010002  class ID word 2: info class 1, packet class 2
6955B900  integer timestamp 1767225600 (2026-01-01T00:00:00Z)
00000074  fractional timestamp, high word
6A528800  fractional timestamp, low word (500_000_000_000 ps)
DEADBEEF  payload
00000000  trailer
`)

func mustHex(s string) []byte {
	var words []string
	for _, line := range strings.Split(s, "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			words = append(words, f[0])
		}
	}
	b, err := hex.DecodeString(strings.Join(words, ""))
	if err != nil {
		panic(err)
	}
	return b
}

func TestDecodeHandVector(t *testing.T) {
	p, err := Decode(handVector)
	require.NoError(t, err)
	assert.Equal(t, IFData, p.Header.Type)
	assert.True(t, p.Header.HasClassID)
	assert.True(t, p.Header.HasTrailer)
	assert.Equal(t, TSIUTC, p.Header.TSI)
	assert.Equal(t, TSFRealTime, p.Header.TSF)
	assert.EqualValues(t, 3, p.Header.Count)
	assert.EqualValues(t, 9, p.Header.SizeWords)
	assert.True(t, p.HasStreamID)
	assert.EqualValues(t, 0x2A, p.StreamID)
	require.NotNil(t, p.Class)
	assert.Equal(t, ClassID{OUI: 0xFFFFFA, InfoClass: 1, PacketClass: 2}, *p.Class)
	assert.EqualValues(t, 1767225600, p.IntegerTS)
	assert.EqualValues(t, 500_000_000_000, p.FractionalTS)
	assert.Equal(t, []byte{0xDE, 0xAD, 0xBE, 0xEF}, p.Payload)
	assert.EqualValues(t, 0, p.Trailer)

	ts, ok := p.Time()
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 500_000_000, time.UTC), ts.UTC())
}

func TestTimeOnlyForUTC(t *testing.T) {
	p := Packet{Header: Header{TSI: TSIGPS, TSF: TSFRealTime}, IntegerTS: 5}
	_, ok := p.Time()
	assert.False(t, ok)
	p.Header = Header{TSI: TSIUTC, TSF: TSFSampleCount}
	_, ok = p.Time()
	assert.False(t, ok)
	p.Header = Header{TSI: TSIUTC, TSF: TSFNone}
	ts, ok := p.Time()
	require.True(t, ok)
	assert.Equal(t, time.Unix(5, 0), ts)
}

func TestEncodeRoundTrip(t *testing.T) {
	payload := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	cases := map[string]Packet{
		"data no sid":       {Header: Header{Type: IFDataNoSID}, Payload: payload},
		"data utc realtime": {Header: Header{Type: IFData, TSI: TSIUTC, TSF: TSFRealTime, Count: 15}, StreamID: 7, HasStreamID: true, IntegerTS: 99, FractionalTS: 123, Payload: payload},
		"data gps samples":  {Header: Header{Type: IFData, TSI: TSIGPS, TSF: TSFSampleCount, HasTrailer: true}, StreamID: 1, HasStreamID: true, IntegerTS: 1, FractionalTS: 2, Payload: payload, Trailer: 0xABCD},
		"class id":          {Header: Header{Type: ExtData, HasClassID: true, TSI: TSIOther, TSF: TSFFreeRunning}, StreamID: 3, HasStreamID: true, Class: &ClassID{OUI: 0x123456, InfoClass: 9, PacketClass: 10}, IntegerTS: 4, FractionalTS: 5, Payload: payload},
		"context":           {Header: Header{Type: IFContext, TSI: TSIUTC, TSF: TSFRealTime, Count: 1}, StreamID: 0x2A, HasStreamID: true, IntegerTS: 10, FractionalTS: 11, Payload: payload},
		"context 49.2":      {Header: Header{Type: IFContext, Indicator49_2: true}, StreamID: 0x2A, HasStreamID: true, Payload: payload},
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			b, err := Encode(p)
			require.NoError(t, err)
			got, err := Decode(b)
			require.NoError(t, err)
			assert.EqualValues(t, len(b)/4, got.Header.SizeWords)
			p.Header.SizeWords = got.Header.SizeWords
			assert.Equal(t, p, got)
		})
	}
}

func TestEncodeMatchesHandVector(t *testing.T) {
	p, err := Decode(handVector)
	require.NoError(t, err)
	b, err := Encode(p)
	require.NoError(t, err)
	assert.Equal(t, handVector, b)
}

func TestEncodeRejectsUnalignedPayload(t *testing.T) {
	_, err := Encode(Packet{Header: Header{Type: IFDataNoSID}, Payload: []byte{1, 2, 3}})
	assert.ErrorIs(t, err, ErrUnaligned)
}

func TestSplit(t *testing.T) {
	two := append(append([]byte{}, handVector...), handVector...)
	pkts, err := Split(two)
	require.NoError(t, err)
	require.Len(t, pkts, 2)
	assert.Equal(t, handVector, pkts[1])
}

func TestSplitMalformed(t *testing.T) {
	_, err := Split(handVector[:len(handVector)-2])
	assert.ErrorIs(t, err, ErrUnaligned)

	zero := append(append([]byte{}, handVector...), 0x10, 0, 0, 0)
	pkts, err := Split(zero)
	assert.ErrorIs(t, err, ErrBadSize)
	assert.Len(t, pkts, 1)

	short := append(append([]byte{}, handVector...), handVector[:8]...)
	pkts, err = Split(short)
	assert.ErrorIs(t, err, ErrTruncated)
	assert.Len(t, pkts, 1)
}

func TestDecodeMalformed(t *testing.T) {
	_, err := Decode(handVector[:2])
	assert.ErrorIs(t, err, ErrTruncated)
	_, err = Decode(handVector[:8]) // header says 9 words
	assert.ErrorIs(t, err, ErrBadSize)
	// size 2 but prologue (sid, class, ts) needs 7 words
	b := append([]byte{}, handVector[:8]...)
	b[3] = 2
	_, err = Decode(b)
	assert.ErrorIs(t, err, ErrTruncated)
}
