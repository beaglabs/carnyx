// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package aisreceiver

import (
	"testing"

	"github.com/beaglabs/carnyx/internal/rx"
	"github.com/beaglabs/carnyx/internal/rx/rxtest"
)

func TestVectors(t *testing.T) {
	rxtest.Run(t, "../../testdata/vectors/aivdm", "input.bin", adapterName, func(*testing.T, string) rx.Mapper {
		return newMapper(*createDefaultConfig().(*Config))
	})
}
