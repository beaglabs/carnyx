// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package gnssreceiver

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

func TestRecordingLocatesTheBytes(t *testing.T) {
	cfg := *createDefaultConfig().(*Config)
	dir := t.TempDir()
	cfg.RecordPath = filepath.Join(dir, "{source}.raw")
	m := newMapper(cfg)
	g := scenario.GNSS{Start: time.Unix(1796299200, 0), Lat: 36.9, Lon: -76.3, UBX: true}
	first := g.Epoch(0)
	evs := m.Chunk(feed.Chunk{B: first, From: "tcp://gnss-1:2947", At: time.Now(), Offset: -1})
	require.NotEmpty(t, evs)
	fix := evs[0]
	assert.Equal(t, "ubx.fix", fix.Name)
	assert.Equal(t, filepath.Join(dir, "tcp_gnss-1_2947.raw"), fix.ArtifactID)
	start := fix.Locator.Fields["byte_start"].(int64)
	n := fix.Locator.Fields["byte_count"].(int64)
	raw, err := os.ReadFile(fix.ArtifactID)
	require.NoError(t, err)
	assert.Equal(t, first[start:start+n], raw[start:start+n])
	assert.EqualValues(t, 0xB5, raw[start], "the locator points at the NAV-PVT frame")
	assert.Equal(t, 36.9, fix.Resource["geo.location.lat"])
}

func TestConfig(t *testing.T) {
	cfg := createDefaultConfig().(*Config)
	assert.Error(t, cfg.Validate())
	cfg.Feeds = []feed.Config{{Endpoint: "tcp://127.0.0.1:2947"}}
	assert.NoError(t, cfg.Validate())
	cfg.Feeds = []feed.Config{{Endpoint: "smtp://x"}}
	assert.Error(t, cfg.Validate())
}
