// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package acousticreceiver

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/beaglabs/carnyx/internal/feed"
	"github.com/beaglabs/carnyx/internal/scenario"
)

func TestRecordingWaitsUntilComplete(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "H1.wav")
	data := scenario.Hydrophone{Start: time.Unix(1796299200, 0), Rate: 8000, Seconds: 2}.Recording()
	require.NoError(t, os.WriteFile(path, data[:len(data)/2], 0o644))
	m := newMapper(*createDefaultConfig().(*Config))
	now := time.Unix(1796299200, 0)
	half := int64(len(data) / 2)
	m.Chunk(feed.Chunk{From: "wav://" + path, At: now, Offset: half})
	assert.Empty(t, m.Chunk(feed.Chunk{From: "wav://" + path, At: now.Add(10 * time.Second), Offset: half}), "the RIFF header says more is coming")
	require.NoError(t, os.WriteFile(path, data, 0o644))
	full := int64(len(data))
	m.Chunk(feed.Chunk{From: "wav://" + path, At: now.Add(11 * time.Second), Offset: full})
	assert.Empty(t, m.Tick(now.Add(12*time.Second)), "not settled yet")
	evs := m.Tick(now.Add(17 * time.Second))
	require.Len(t, evs, 1)
	assert.Equal(t, "bwf.recording", evs[0].Name)
	assert.Len(t, evs[0].ArtifactSHA256, 64)
	assert.Empty(t, m.Tick(now.Add(30*time.Second)), "reported once")
}

func TestClassify(t *testing.T) {
	m := newMapper(Config{Labels: map[string]string{"whistle": "unknown", "rhib": "vessel"}})
	assert.Equal(t, "vessel", m.classify("Cargo ship, far"))
	assert.Equal(t, "vessel", m.classify("RHIB"))
	assert.Equal(t, "person", m.classify("footsteps on gravel"))
	assert.Equal(t, "unknown", m.classify("dolphin whistle"))
	assert.Error(t, (&Config{Recordings: []string{"*.wav"}, Poll: 1, Settle: 1, Labels: map[string]string{"x": "boat"}}).Validate())
}
