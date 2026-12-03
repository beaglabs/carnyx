// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package acousticreceiver

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/contract/vectortest"
	"github.com/beaglabs/carnyx/internal/feed"
)

// Each case's H1.wav is seen twice, Settle apart, then any selection table
// in the case is read. Artifacts are the vector's own paths.
func TestVectors(t *testing.T) {
	t0 := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for _, format := range []string{"bwf", "raven"} {
		vectortest.Run(t, "../../testdata/vectors/"+format, func(t *testing.T, dir string) plog.Logs {
			m := newMapper(*createDefaultConfig().(*Config))
			wav := filepath.Join(dir, "H1.wav")
			st, err := os.Stat(wav)
			require.NoError(t, err)
			var evs []contract.Event
			if format == "bwf" {
				evs = append(evs, m.Chunk(feed.Chunk{From: "wav://" + wav, At: t0, Offset: st.Size()})...)
				evs = append(evs, m.Chunk(feed.Chunk{From: "wav://" + wav, At: t0.Add(6 * time.Second), Offset: st.Size()})...)
			}
			tables, _ := filepath.Glob(filepath.Join(dir, "*.selections.txt"))
			for _, tb := range tables {
				ts, err := os.Stat(tb)
				require.NoError(t, err)
				evs = append(evs, m.Chunk(feed.Chunk{From: "raven://" + tb, At: t0.Add(7 * time.Second), Offset: ts.Size()})...)
				evs = append(evs, m.Chunk(feed.Chunk{From: "raven://" + tb, At: t0.Add(8 * time.Second), Offset: ts.Size()})...)
			}
			ld, err := contract.Build(contract.Adapter{Name: adapterName, Version: "test", Scope: "test"}, evs)
			require.NoError(t, err)
			return ld
		})
	}
}
