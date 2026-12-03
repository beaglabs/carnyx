// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package cyberreceiver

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

func TestCaptureRotation(t *testing.T) {
	dir := t.TempDir()
	n := scenario.Network{Start: time.Unix(1796299200, 0)}
	first, second := filepath.Join(dir, "cap-0001.pcap"), filepath.Join(dir, "cap-0002.pcap")
	data := n.Capture(10)
	require.NoError(t, os.WriteFile(first, data[:200], 0o644))
	m := newMapper(testConfig())
	now := time.Unix(1796299200, 0)
	notify := func(p string) []string {
		st, err := os.Stat(p)
		require.NoError(t, err)
		var names []string
		for _, e := range m.Chunk(feed.Chunk{From: "pcap://" + p, At: now, Offset: st.Size()}) {
			names = append(names, e.Name+":"+e.Body["state"].(string)+":"+e.ArtifactID)
		}
		return names
	}
	assert.Equal(t, []string{"pcap.capture:open:" + first}, notify(first))
	require.NoError(t, os.WriteFile(first, data, 0o644)) // the rest of the file arrives
	now = now.Add(time.Second)
	assert.Empty(t, notify(first))
	require.NoError(t, os.WriteFile(second, data[:24], 0o644))
	now = now.Add(time.Second)
	assert.Equal(t, []string{"pcap.capture:open:" + second, "pcap.capture:closed:" + first}, notify(second))
	c := m.captures[first]
	assert.EqualValues(t, 10, c.reader.Packets)
	assert.Equal(t, int64(len(data)), c.reader.Consumed)
}

func TestConfigNeedsAnInput(t *testing.T) {
	c := createDefaultConfig().(*Config)
	assert.Error(t, c.Validate())
	c.Pcap = []string{"/srv/capture/*.pcap"}
	assert.NoError(t, c.Validate())
}
