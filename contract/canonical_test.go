// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package contract_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/carnyx/carnyx/contract"
	"github.com/carnyx/carnyx/contract/vectortest"
)

func sampleLogs(t *testing.T) []byte {
	body := map[string]any{}
	for i := range 10 {
		body[fmt.Sprintf("k%02d", i)] = int64(i)
	}
	ld, err := contract.NewLogs("a", "v", "s", []contract.Event{{
		Name: "sigmf.capture", Format: "sigmf", SourceID: "x",
		SourceTime: time.Unix(1, 0), ObservedTime: time.Now(), Body: body,
		ArtifactID: "d", Locator: &contract.Locator{Kind: contract.SampleRange, Fields: map[string]any{"sample_start": int64(1), "sample_count": int64(2)}},
	}})
	require.NoError(t, err)
	out, err := contract.Canonical(ld)
	require.NoError(t, err)
	return out
}

func TestCanonicalStable(t *testing.T) {
	first := sampleLogs(t)
	for range 20 {
		assert.Equal(t, string(first), string(sampleLogs(t)))
	}
}

func TestCanonicalShape(t *testing.T) {
	var recs []map[string]any
	require.NoError(t, json.Unmarshal(sampleLogs(t), &recs))
	require.Len(t, recs, 1)
	keys := []string{}
	for k := range recs[0] {
		keys = append(keys, k)
	}
	assert.ElementsMatch(t, []string{"event_name", "time_unix_nano", "severity_number", "attributes", "body"}, keys)
	assert.EqualValues(t, 1_000_000_000, recs[0]["time_unix_nano"])
}

func TestCanonicalValidatesAgainstSchema(t *testing.T) {
	var recs []json.RawMessage
	require.NoError(t, json.Unmarshal(sampleLogs(t), &recs))
	assert.NoError(t, vectortest.ValidateRecord(recs[0]))
}

func TestSchemaRejects(t *testing.T) {
	cases := map[string]string{
		"missing source id":          `{"event_name":"sigmf.capture","time_unix_nano":0,"severity_number":9,"attributes":{"rf.contract.version":"0.1","rf.source.format":"sigmf"},"body":{}}`,
		"bad event name":             `{"event_name":"Capture","time_unix_nano":0,"severity_number":9,"attributes":{"rf.contract.version":"0.1","rf.source.format":"sigmf","rf.source.id":"x"},"body":{}}`,
		"locator no artifact":        `{"event_name":"sigmf.capture","time_unix_nano":0,"severity_number":9,"attributes":{"rf.contract.version":"0.1","rf.source.format":"sigmf","rf.source.id":"x","rf.locator.kind":"sample_range"},"body":{}}`,
		"sample_range without start": `{"event_name":"sigmf.capture","time_unix_nano":0,"severity_number":9,"attributes":{"rf.contract.version":"0.1","rf.source.format":"sigmf","rf.source.id":"x","rf.artifact.id":"d","rf.locator.kind":"sample_range"},"body":{}}`,
		"time_range without start":   `{"event_name":"vita49.x","time_unix_nano":0,"severity_number":9,"attributes":{"rf.contract.version":"0.1","rf.source.format":"vita49","rf.source.id":"x","rf.artifact.id":"d","rf.locator.kind":"time_range"},"body":{}}`,
		"wrong version":              `{"event_name":"sigmf.capture","time_unix_nano":0,"severity_number":9,"attributes":{"rf.contract.version":"9","rf.source.format":"sigmf","rf.source.id":"x"},"body":{}}`,
	}
	for name, rec := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Error(t, vectortest.ValidateRecord([]byte(rec)))
		})
	}
}
