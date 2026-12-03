// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sigmfreceiver

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/carnyx/carnyx/contract"
	"github.com/carnyx/carnyx/formats/sigmf"
)

var now = time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)

const metaPath = "/recordings/rec.sigmf-meta"

const base = `{"global":{"core:datatype":"ci16_le","core:sample_rate":1000,"core:version":"1.2.0"},
"captures":[{"core:sample_start":0,"core:frequency":2.4e9,"core:datetime":"2026-01-01T00:00:00Z"},
            {"core:sample_start":1000,"core:frequency":2.45e9,"core:datetime":"2026-01-01T00:00:01Z"}],
"annotations":[{"core:sample_start":100,"core:sample_count":50,"core:label":"burst"}%s]}`

func meta(t *testing.T, extraAnnotations string) *sigmf.Meta {
	t.Helper()
	m, err := sigmf.Parse(strings.NewReader(strings.Replace(base, "%s", extraAnnotations, 1)))
	require.NoError(t, err)
	return m
}

func names(evs []contract.Event) []string {
	out := []string{}
	for _, e := range evs {
		out = append(out, e.Name)
	}
	return out
}

func TestFirstPassEmitsAll(t *testing.T) {
	evs, next := mapMeta(metaPath, meta(t, ""), -1, nil, now)
	assert.Equal(t, []string{"sigmf.recording", "sigmf.capture", "sigmf.capture", "sigmf.annotation"}, names(evs))
	assert.Len(t, next, 4)
	for _, e := range evs {
		assert.Equal(t, "sigmf", e.Format)
		assert.Equal(t, "1.2.0", e.FormatVersion)
		assert.Equal(t, metaPath, e.SourceID)
		assert.Equal(t, now, e.ObservedTime)
		assert.NoError(t, e.Validate())
	}
	rec := evs[0]
	assert.Nil(t, rec.Locator)
	assert.Equal(t, "ci16_le", rec.Body["core:datatype"])
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), rec.SourceTime)

	c0 := evs[1]
	assert.Equal(t, "/recordings/rec.sigmf-data", c0.ArtifactID)
	assert.Equal(t, contract.SampleRange, c0.Locator.Kind)
	assert.EqualValues(t, 0, c0.Locator.Fields["sample_start"])
	assert.EqualValues(t, 1000, c0.Locator.Fields["sample_count"])
	assert.Equal(t, 2.4e9, c0.Body["core:frequency"])

	c1 := evs[2]
	_, hasCount := c1.Locator.Fields["sample_count"]
	assert.False(t, hasCount, "last capture length is unknown without the data file")
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC), c1.SourceTime)

	a := evs[3]
	assert.EqualValues(t, 100, a.Locator.Fields["sample_start"])
	assert.EqualValues(t, 50, a.Locator.Fields["sample_count"])
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 100_000_000, time.UTC), a.SourceTime)
	assert.Equal(t, "burst", a.Body["core:label"])
}

func TestSecondPassEmitsNothing(t *testing.T) {
	_, seen := mapMeta(metaPath, meta(t, ""), -1, nil, now)
	evs, next := mapMeta(metaPath, meta(t, ""), -1, seen, now)
	assert.Empty(t, evs)
	assert.Equal(t, seen, next)
}

func TestWhitespaceChangeEmitsNothing(t *testing.T) {
	_, seen := mapMeta(metaPath, meta(t, ""), -1, nil, now)
	m, err := sigmf.Parse(strings.NewReader(strings.ReplaceAll(strings.Replace(base, "%s", "", 1), ",", " , ")))
	require.NoError(t, err)
	evs, _ := mapMeta(metaPath, m, -1, seen, now)
	assert.Empty(t, evs)
}

func TestAppendedAnnotationOnly(t *testing.T) {
	_, seen := mapMeta(metaPath, meta(t, ""), -1, nil, now)
	evs, _ := mapMeta(metaPath, meta(t, `,{"core:sample_start":1500,"core:label":"later"}`), -1, seen, now)
	require.Equal(t, []string{"sigmf.annotation"}, names(evs))
	assert.Equal(t, "later", evs[0].Body["core:label"])
	_, hasCount := evs[0].Locator.Fields["sample_count"]
	assert.False(t, hasCount)
}

func TestInsertedAnnotationDoesNotReemitOthers(t *testing.T) {
	_, seen := mapMeta(metaPath, meta(t, `,{"core:sample_start":1500}`), -1, nil, now)
	m, err := sigmf.Parse(strings.NewReader(`{"global":{"core:datatype":"ci16_le","core:sample_rate":1000,"core:version":"1.2.0"},
"captures":[{"core:sample_start":0,"core:frequency":2.4e9,"core:datetime":"2026-01-01T00:00:00Z"},
            {"core:sample_start":1000,"core:frequency":2.45e9,"core:datetime":"2026-01-01T00:00:01Z"}],
"annotations":[{"core:sample_start":10},{"core:sample_start":100,"core:sample_count":50,"core:label":"burst"},{"core:sample_start":1500}]}`))
	require.NoError(t, err)
	evs, _ := mapMeta(metaPath, m, -1, seen, now)
	require.Len(t, evs, 1)
	assert.EqualValues(t, 10, evs[0].Locator.Fields["sample_start"])
}

func TestDuplicateAnnotationsBothEmitted(t *testing.T) {
	evs, _ := mapMeta(metaPath, meta(t, `,{"core:sample_start":100,"core:sample_count":50,"core:label":"burst"}`), -1, nil, now)
	assert.Equal(t, []string{"sigmf.recording", "sigmf.capture", "sigmf.capture", "sigmf.annotation", "sigmf.annotation"}, names(evs))
}

func TestAnnotationEdited(t *testing.T) {
	_, seen := mapMeta(metaPath, meta(t, ""), -1, nil, now)
	m, err := sigmf.Parse(strings.NewReader(strings.Replace(strings.Replace(base, "%s", "", 1), `"burst"`, `"burst-2"`, 1)))
	require.NoError(t, err)
	evs, next := mapMeta(metaPath, m, -1, seen, now)
	require.Equal(t, []string{"sigmf.annotation"}, names(evs))
	assert.Equal(t, "burst-2", evs[0].Body["core:label"])
	assert.Len(t, next, 4, "the old annotation's key is dropped")
}

func TestRemovedAnnotationIgnored(t *testing.T) {
	_, seen := mapMeta(metaPath, meta(t, `,{"core:sample_start":1500}`), -1, nil, now)
	evs, next := mapMeta(metaPath, meta(t, ""), -1, seen, now)
	assert.Empty(t, evs)
	assert.Len(t, next, 4)
}

func TestCaptureCountFromDataSize(t *testing.T) {
	// ci16_le, 1 channel = 4 bytes per sample; 2500 samples in the file.
	evs, _ := mapMeta(metaPath, meta(t, ""), 10000, nil, now)
	assert.EqualValues(t, 1500, evs[2].Locator.Fields["sample_count"])
}

func TestCaptureCountUsesChannels(t *testing.T) {
	m, err := sigmf.Parse(strings.NewReader(`{"global":{"core:datatype":"ci16_le","core:num_channels":2},"captures":[{"core:sample_start":0}],"annotations":[]}`))
	require.NoError(t, err)
	evs, _ := mapMeta(metaPath, m, 800, nil, now)
	assert.EqualValues(t, 100, evs[1].Locator.Fields["sample_count"])
}

func TestBadDatatypeLeavesCountUnknown(t *testing.T) {
	m, err := sigmf.Parse(strings.NewReader(`{"global":{"core:datatype":"weird"},"captures":[{"core:sample_start":0}],"annotations":[]}`))
	require.NoError(t, err)
	evs, _ := mapMeta(metaPath, m, 800, nil, now)
	_, has := evs[1].Locator.Fields["sample_count"]
	assert.False(t, has)
}

func TestNoDatetimeNoTimestamp(t *testing.T) {
	m, err := sigmf.Parse(strings.NewReader(`{"global":{"core:datatype":"ci16_le"},"captures":[{"core:sample_start":0}],"annotations":[{"core:sample_start":5}]}`))
	require.NoError(t, err)
	evs, _ := mapMeta(metaPath, m, -1, nil, now)
	for _, e := range evs {
		assert.True(t, e.SourceTime.IsZero(), e.Name)
	}
	_, err = contract.NewLogs("a", "b", "c", evs)
	assert.NoError(t, err)
}
