// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/plog"
)

func validEvent() Event {
	return Event{
		Name:          "sigmf.capture",
		Format:        "sigmf",
		FormatVersion: "1.2.0",
		SourceID:      "/r/a.sigmf-meta",
		SourceTime:    time.Unix(10, 5),
		ObservedTime:  time.Unix(20, 0),
		Body:          map[string]any{"core:frequency": 1e9},
		ArtifactID:    "/r/a.sigmf-data",
		Locator: &Locator{Kind: SampleRange, Fields: map[string]any{
			"sample_start": int64(0), "sample_count": int64(100),
		}},
	}
}

func TestValidate(t *testing.T) {
	cases := map[string]func(e *Event){
		"missing name":          func(e *Event) { e.Name = "" },
		"missing format":        func(e *Event) { e.Format = "" },
		"missing source id":     func(e *Event) { e.SourceID = "" },
		"name not prefixed":     func(e *Event) { e.Name = "vita49.capture" },
		"locator no artifact":   func(e *Event) { e.ArtifactID = "" },
		"sample_range no start": func(e *Event) { e.Locator = &Locator{Kind: SampleRange, Fields: map[string]any{}} },
		"unknown kind":          func(e *Event) { e.Locator = &Locator{Kind: "bogus", Fields: map[string]any{}} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			e := validEvent()
			mutate(&e)
			assert.Error(t, e.Validate())
		})
	}
	assert.NoError(t, validEvent().Validate())
}

func TestNewLogs(t *testing.T) {
	ld, err := NewLogs("sigmfreceiver", "0.1.0", "github.com/carnyx/carnyx/receiver/sigmfreceiver", []Event{validEvent()})
	require.NoError(t, err)
	require.Equal(t, 1, ld.LogRecordCount())

	rl := ld.ResourceLogs().At(0)
	v, _ := rl.Resource().Attributes().Get(ResAdapterName)
	assert.Equal(t, "sigmfreceiver", v.Str())
	v, _ = rl.Resource().Attributes().Get(ResAdapterVersion)
	assert.Equal(t, "0.1.0", v.Str())
	sl := rl.ScopeLogs().At(0)
	assert.Equal(t, "github.com/carnyx/carnyx/receiver/sigmfreceiver", sl.Scope().Name())

	lr := sl.LogRecords().At(0)
	assert.Equal(t, "sigmf.capture", lr.EventName())
	assert.EqualValues(t, 10_000_000_005, lr.Timestamp())
	assert.EqualValues(t, 20_000_000_000, lr.ObservedTimestamp())
	assert.Equal(t, plog.SeverityNumberInfo, lr.SeverityNumber())

	attrs := lr.Attributes()
	get := func(k string) any {
		v, ok := attrs.Get(k)
		require.True(t, ok, k)
		return v.AsRaw()
	}
	assert.Equal(t, "0.1", get("rf.contract.version"))
	assert.Equal(t, "sigmf", get("rf.source.format"))
	assert.Equal(t, "1.2.0", get("rf.source.format_version"))
	assert.Equal(t, "/r/a.sigmf-meta", get("rf.source.id"))
	assert.Equal(t, "/r/a.sigmf-data", get("rf.artifact.id"))
	assert.Equal(t, "sample_range", get("rf.locator.kind"))
	assert.EqualValues(t, 0, get("rf.locator.sample_start"))
	assert.EqualValues(t, 100, get("rf.locator.sample_count"))

	assert.Equal(t, map[string]any{"core:frequency": 1e9}, lr.Body().Map().AsRaw())
}

func TestNewLogsOmitsEmpty(t *testing.T) {
	e := validEvent()
	e.SourceTime = time.Time{}
	e.FormatVersion = ""
	e.ArtifactID = ""
	e.Locator = nil
	ld, err := NewLogs("a", "b", "c", []Event{e})
	require.NoError(t, err)
	lr := ld.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0)
	assert.EqualValues(t, 0, lr.Timestamp())
	_, ok := lr.Attributes().Get(AttrSourceFormatVersion)
	assert.False(t, ok)
	_, ok = lr.Attributes().Get(AttrArtifactID)
	assert.False(t, ok)
	_, ok = lr.Attributes().Get(AttrLocatorKind)
	assert.False(t, ok)
}

func TestNewLogsKeepsSeverity(t *testing.T) {
	e := validEvent()
	e.Severity = plog.SeverityNumberWarn
	ld, err := NewLogs("a", "b", "c", []Event{e})
	require.NoError(t, err)
	assert.Equal(t, plog.SeverityNumberWarn, ld.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0).SeverityNumber())
}

func TestNewLogsRejectsInvalid(t *testing.T) {
	bad := validEvent()
	bad.SourceID = ""
	ld, err := NewLogs("a", "b", "c", []Event{validEvent(), bad})
	assert.Error(t, err)
	assert.Equal(t, 0, ld.LogRecordCount())
}
