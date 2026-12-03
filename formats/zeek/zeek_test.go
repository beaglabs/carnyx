// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package zeek

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTSV(t *testing.T) {
	var l Log
	for _, h := range []string{`#separator \x09`, "#set_separator\t,", "#empty_field\t(empty)", "#unset_field\t-", "#path\tnotice", "#fields\tts\tuid\tid.orig_h\tnote\tmsg"} {
		_, err := l.Line([]byte(h))
		assert.ErrorIs(t, err, ErrHeader)
	}
	assert.Equal(t, "notice", l.Path)
	rec, err := l.Line([]byte("1796299200.250000\tCx1\t10.1.2.3\tScan::Port_Scan\t10.1.2.3 scanned 25 ports"))
	require.NoError(t, err)
	assert.Equal(t, "Scan::Port_Scan", rec["note"])
	assert.Equal(t, time.Date(2026, 12, 3, 12, 0, 0, 250_000_000, time.UTC), Time(rec))
	rec, err = l.Line([]byte("1796299200.250000\t-\t10.1.2.3\tX\t(empty)"))
	require.NoError(t, err)
	_, has := rec["uid"]
	assert.False(t, has)
}

func TestJSON(t *testing.T) {
	var l Log
	rec, err := l.Line([]byte(`{"ts":"2026-12-03T12:00:00.5Z","id.orig_h":"10.1.2.3","orig_bytes":512,"ja4":"t13d1516h2_8daaf6152771_e5627efa2ab1"}`))
	require.NoError(t, err)
	assert.Equal(t, int64(512), rec["orig_bytes"])
	assert.Equal(t, time.Date(2026, 12, 3, 12, 0, 0, 500_000_000, time.UTC), Time(rec))
	assert.Equal(t, int64(512), Int(rec, "orig_bytes"))
}
