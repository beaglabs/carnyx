// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sigmfreceiver

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/carnyx/carnyx/contract"
	"github.com/carnyx/carnyx/contract/vectortest"
	"github.com/carnyx/carnyx/formats/sigmf"
)

// Each case is mapped as /recordings/<case>.sigmf-meta observed at `now`
// with an empty seen set.
func TestVectors(t *testing.T) {
	vectortest.Run(t, "../../testdata/vectors/sigmf", func(t *testing.T, dir string) plog.Logs {
		f, err := os.Open(filepath.Join(dir, "input.sigmf-meta"))
		require.NoError(t, err)
		defer f.Close()
		m, err := sigmf.Parse(f)
		require.NoError(t, err)
		evs, _ := mapMeta("/recordings/"+filepath.Base(dir)+".sigmf-meta", m, nil, now)
		ld, err := contract.NewLogs("sigmfreceiver", "test", "github.com/carnyx/carnyx/receiver/sigmfreceiver", evs)
		require.NoError(t, err)
		return ld
	})
}
