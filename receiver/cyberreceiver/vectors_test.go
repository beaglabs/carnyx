// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package cyberreceiver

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
	"github.com/beaglabs/carnyx/internal/rx"
	"github.com/beaglabs/carnyx/internal/rx/rxtest"
)

func testConfig() Config {
	c := *createDefaultConfig().(*Config)
	c.SuricataEVE = []string{"/var/log/suricata/eve.json"}
	c.Zeek = []string{"/opt/zeek/logs/current/*.log"}
	return c
}

func TestVectors(t *testing.T) {
	mk := func(*testing.T, string) rx.Mapper { return newMapper(testConfig()) }
	rxtest.Run(t, "../../testdata/vectors/suricata_eve", "input.json", adapterName, mk)
	rxtest.Run(t, "../../testdata/vectors/zeek", "input.log", adapterName, mk)
}

// Each pcap case is a capture file seen once, then left idle past
// pcap_close_after. The artifact is the vector's own path.
func TestPcapVectors(t *testing.T) {
	t0 := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	vectortest.Run(t, "../../testdata/vectors/pcap", func(t *testing.T, dir string) plog.Logs {
		path := filepath.Join(dir, "input.pcap")
		st, err := os.Stat(path)
		require.NoError(t, err)
		m := newMapper(testConfig())
		evs := m.Chunk(feed.Chunk{From: "pcap://" + path, At: t0, Offset: st.Size()})
		evs = append(evs, m.Chunk(feed.Chunk{From: "pcap://" + path, At: t0.Add(time.Second), Offset: st.Size()})...)
		evs = append(evs, m.Tick(t0.Add(2*time.Minute))...)
		ld, err := contract.Build(contract.Adapter{Name: adapterName, Version: "test", Scope: "test"}, evs)
		require.NoError(t, err)
		return ld
	})
}
