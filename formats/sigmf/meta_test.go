// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sigmf

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parse(t *testing.T, s string) *Meta {
	t.Helper()
	m, err := Parse(strings.NewReader(s))
	require.NoError(t, err)
	return m
}

func TestParseMinimal(t *testing.T) {
	m := parse(t, `{"global":{"core:datatype":"cf32_le","core:version":"1.2.0"},"captures":[],"annotations":[]}`)
	assert.Equal(t, "1.2.0", m.Version())
	assert.Equal(t, "cf32_le", m.Global["core:datatype"])
	assert.Empty(t, m.Captures)
	assert.Empty(t, m.Annotations)
	_, ok := m.SampleRate()
	assert.False(t, ok)
}

func TestParseMissingGlobal(t *testing.T) {
	_, err := Parse(strings.NewReader(`{"captures":[]}`))
	assert.Error(t, err)
}

func TestParseUnknownNamespacesKept(t *testing.T) {
	m := parse(t, `{"global":{"core:datatype":"ri8","my:thing":{"a":[1,2]}},"captures":[{"core:sample_start":0,"x:y":"z"}],"annotations":[]}`)
	assert.Equal(t, map[string]any{"a": []any{int64(1), int64(2)}}, m.Global["my:thing"])
	assert.Equal(t, "z", m.Captures[0]["x:y"])
}

func TestIntegersAreInt64(t *testing.T) {
	m := parse(t, `{"global":{"core:datatype":"ri8","core:sample_rate":1000000.5},"captures":[{"core:sample_start":5}],"annotations":[{"core:sample_start":7,"core:sample_count":3}]}`)
	assert.Equal(t, int64(5), m.Captures[0]["core:sample_start"])
	assert.Equal(t, int64(3), m.Annotations[0]["core:sample_count"])
	r, ok := m.SampleRate()
	assert.True(t, ok)
	assert.Equal(t, 1000000.5, r)
}

func TestRawKeptForHashing(t *testing.T) {
	m := parse(t, `{"global":{"core:datatype":"ri8"},"captures":[{"core:sample_start":0}],"annotations":[{"core:sample_start":1}]}`)
	assert.JSONEq(t, `{"core:datatype":"ri8"}`, string(m.Raw.Global))
	assert.Len(t, m.Raw.Captures, 1)
	assert.Len(t, m.Raw.Annotations, 1)
}

func TestTimeAt(t *testing.T) {
	m := parse(t, `{"global":{"core:datatype":"ci16_le","core:sample_rate":1000},
		"captures":[{"core:sample_start":0},{"core:sample_start":100,"core:datetime":"2026-01-01T00:00:00Z"}],
		"annotations":[]}`)
	ts, ok := m.TimeAt(150)
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 50_000_000, time.UTC), ts)
	ts, ok = m.TimeAt(100)
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ts)
	_, ok = m.TimeAt(50)
	assert.False(t, ok)
}

func TestTimeAtWithoutRateOnlyAtCaptureStart(t *testing.T) {
	m := parse(t, `{"global":{"core:datatype":"ci16_le"},"captures":[{"core:sample_start":0,"core:datetime":"2026-01-01T00:00:00.25Z"}],"annotations":[]}`)
	ts, ok := m.TimeAt(0)
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 250_000_000, time.UTC), ts)
	_, ok = m.TimeAt(10)
	assert.False(t, ok)
}

func TestTimeAtBadDatetime(t *testing.T) {
	m := parse(t, `{"global":{"core:datatype":"ci16_le","core:sample_rate":1},"captures":[{"core:sample_start":0,"core:datetime":"yesterday"}],"annotations":[]}`)
	_, ok := m.TimeAt(0)
	assert.False(t, ok)
}

func TestCaptureCount(t *testing.T) {
	m := parse(t, `{"global":{"core:datatype":"ci16_le"},"captures":[{"core:sample_start":0},{"core:sample_start":100}],"annotations":[]}`)
	n, ok := m.CaptureCount(0, -1)
	assert.True(t, ok)
	assert.EqualValues(t, 100, n)
	_, ok = m.CaptureCount(1, -1)
	assert.False(t, ok)
	n, ok = m.CaptureCount(1, 250)
	assert.True(t, ok)
	assert.EqualValues(t, 150, n)
	_, ok = m.CaptureCount(5, 250)
	assert.False(t, ok)
}

func TestDatatype(t *testing.T) {
	cases := []struct {
		in      string
		complex bool
		comp    int
		perSamp int
	}{
		{"cf32_le", true, 4, 8},
		{"rf64_be", false, 8, 8},
		{"ri8", false, 1, 1},
		{"cu8", true, 1, 2},
		{"cu16_be", true, 2, 4},
		{"ci32_le", true, 4, 8},
	}
	for _, c := range cases {
		d, err := ParseDatatype(c.in)
		require.NoError(t, err, c.in)
		assert.Equal(t, c.complex, d.Complex, c.in)
		assert.Equal(t, c.comp, d.BytesPerComponent, c.in)
		assert.Equal(t, c.perSamp, d.BytesPerSample(1), c.in)
	}
	d, _ := ParseDatatype("ci16_le")
	assert.Equal(t, 8, d.BytesPerSample(2))
	for _, bad := range []string{"xx", "cf32", "ci16", "cf16_le", ""} {
		_, err := ParseDatatype(bad)
		assert.Error(t, err, bad)
	}
}

func TestDataPath(t *testing.T) {
	m := parse(t, `{"global":{"core:datatype":"ri8"},"captures":[],"annotations":[]}`)
	assert.Equal(t, "/r/rec.sigmf-data", m.DataPath("/r/rec.sigmf-meta"))
	m = parse(t, `{"global":{"core:datatype":"ri8","core:dataset":"raw.bin"},"captures":[],"annotations":[]}`)
	assert.Equal(t, "/r/raw.bin", m.DataPath("/r/rec.sigmf-meta"))
}

func TestParseTruncated(t *testing.T) {
	_, err := Parse(strings.NewReader(`{"global":{"core:datatype":"ri8"},"captures":[{"core:sam`))
	assert.Error(t, err)
}
