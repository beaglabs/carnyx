// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package pcap

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClassicInChunks(t *testing.T) {
	t0 := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	file := WriteHeader(1, 65535)
	for i := range 5 {
		file = append(file, WriteRecord(t0.Add(time.Duration(i)*time.Millisecond), make([]byte, 60+i))...)
	}
	r := NewReader()
	for i := 0; i < len(file); i += 7 {
		r.Write(file[i:min(len(file), i+7)])
	}
	require.NoError(t, r.Err())
	assert.Equal(t, "pcap", r.Format)
	assert.Equal(t, "ethernet", LinkTypeName(r.LinkType))
	assert.EqualValues(t, 5, r.Packets)
	assert.EqualValues(t, 310, r.Bytes)
	assert.Equal(t, t0, r.First)
	assert.Equal(t, t0.Add(4*time.Millisecond), r.Last)
	sum := sha256.Sum256(file)
	assert.Equal(t, hex.EncodeToString(sum[:]), r.SHA256())
}

func block(typ uint32, body []byte) []byte {
	for len(body)%4 != 0 {
		body = append(body, 0)
	}
	n := uint32(12 + len(body))
	b := binary.LittleEndian.AppendUint32(nil, typ)
	b = binary.LittleEndian.AppendUint32(b, n)
	b = append(b, body...)
	return binary.LittleEndian.AppendUint32(b, n)
}

func TestPcapng(t *testing.T) {
	shb := binary.LittleEndian.AppendUint32(nil, 0x1A2B3C4D)
	shb = binary.LittleEndian.AppendUint16(shb, 1)
	shb = binary.LittleEndian.AppendUint16(shb, 0)
	shb = append(shb, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF)
	idb := binary.LittleEndian.AppendUint16(nil, 1)
	idb = binary.LittleEndian.AppendUint16(idb, 0)
	idb = binary.LittleEndian.AppendUint32(idb, 262144)
	idb = append(idb, 9, 0, 1, 0, 9, 0, 0, 0, 0, 0, 0, 0) // if_tsresol = 10^-9, then end of options
	at := time.Date(2026, 12, 3, 12, 0, 1, 500, time.UTC)
	ts := uint64(at.UnixNano())
	epb := binary.LittleEndian.AppendUint32(nil, 0)
	epb = binary.LittleEndian.AppendUint32(epb, uint32(ts>>32))
	epb = binary.LittleEndian.AppendUint32(epb, uint32(ts))
	epb = binary.LittleEndian.AppendUint32(epb, 3)
	epb = binary.LittleEndian.AppendUint32(epb, 3)
	epb = append(epb, 1, 2, 3)
	file := append(append(block(0x0A0D0D0A, shb), block(1, idb)...), block(6, epb)...)
	r := NewReader()
	r.Write(file)
	require.NoError(t, r.Err())
	assert.Equal(t, "pcapng", r.Format)
	assert.EqualValues(t, 1, r.Packets)
	assert.Equal(t, at, r.First)
	assert.EqualValues(t, 262144, r.SnapLen)
}

func TestNotACapture(t *testing.T) {
	r := NewReader()
	r.Write([]byte("hello, world, not a capture"))
	assert.Error(t, r.Err())
}
