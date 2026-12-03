// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package bench

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
)

func TestPercentiles(t *testing.T) {
	var d []time.Duration
	for i := 100; i >= 1; i-- {
		d = append(d, time.Duration(i))
	}
	s := Summarize(d)
	assert.Equal(t, time.Duration(50), s.P50)
	assert.Equal(t, time.Duration(95), s.P95)
	assert.Equal(t, time.Duration(99), s.P99)
	assert.Equal(t, 100, s.Count)
	assert.Equal(t, Stats{}, Summarize(nil))
}

func post(t *testing.T, h http.Handler, ld plog.Logs) *httptest.ResponseRecorder {
	t.Helper()
	body, err := plogotlp.NewExportRequestFromLogs(ld).MarshalProto()
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/v1/logs", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/x-protobuf")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSinkLatency(t *testing.T) {
	s := NewSink()
	now := time.Now()
	ld := plog.NewLogs()
	lrs := ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords()
	add := func(name, source string, ts time.Time) {
		lr := lrs.AppendEmpty()
		lr.SetEventName(name)
		lr.SetTimestamp(pcommon.NewTimestampFromTime(ts))
		lr.Attributes().PutStr("rf.source.id", source)
	}
	add("vita49.context_change", "0x00000001", now.Add(-10*time.Millisecond))
	add("vita49.context_change", "0x00000001", now.Add(-20*time.Millisecond))
	add("vita49.context_change", "0x00000002", now.Add(-20*time.Millisecond))
	add("vita49.stream_summary", "0x00000001", now.Add(-time.Hour))

	rec := post(t, s, ld)
	assert.Equal(t, http.StatusOK, rec.Code)

	st := s.Stats("0x00000001")
	assert.Equal(t, 2, st.Count)
	assert.GreaterOrEqual(t, st.P50, 10*time.Millisecond)
	assert.Less(t, st.P99, 30*time.Millisecond+time.Second/10)
	assert.Equal(t, 1, s.Stats("0x00000002").Count)
}

func TestSinkRejectsGarbage(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/logs", bytes.NewReader([]byte{0xff, 0xff}))
	rec := httptest.NewRecorder()
	NewSink().ServeHTTP(rec, req)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}
