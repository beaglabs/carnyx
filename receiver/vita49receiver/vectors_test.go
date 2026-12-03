// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package vita49receiver

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/carnyx/carnyx/contract"
	"github.com/carnyx/carnyx/contract/vectortest"
)

type vectorMeta struct {
	StartUnixNano int64  `json:"start_unix_nano"`
	StepNS        int64  `json:"step_ns"`
	Sender        string `json:"sender"`
	TicksAfter    []int  `json:"ticks_after"`
	ArtifactID    string `json:"artifact_id"`
}

func TestVectors(t *testing.T) {
	vectortest.Run(t, "../../testdata/vectors/vita49", func(t *testing.T, dir string) plog.Logs {
		raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		require.NoError(t, err)
		var meta vectorMeta
		require.NoError(t, json.Unmarshal(raw, &meta))
		in, err := os.ReadFile(filepath.Join(dir, "input.bin"))
		require.NoError(t, err)

		cfg := testConfig()
		cfg.Artifact.ID = meta.ArtifactID
		m := newMapper(cfg)
		var events []contract.Event
		for i := 0; len(in) > 0; i++ {
			require.GreaterOrEqual(t, len(in), 4)
			n := int(binary.BigEndian.Uint32(in))
			dg := in[4 : 4+n]
			in = in[4+n:]
			now := time.Unix(0, meta.StartUnixNano+int64(i)*meta.StepNS).UTC()
			events = append(events, m.Datagram(dg, meta.Sender, now)...)
			if slices.Contains(meta.TicksAfter, i) {
				events = append(events, m.Tick(now)...)
			}
		}
		ld, err := contract.NewLogs("vita49receiver", "test", "github.com/carnyx/carnyx/receiver/vita49receiver", events)
		require.NoError(t, err)
		return ld
	})
}
