// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package adsbreceiver

import (
	"testing"

	"github.com/beaglabs/carnyx/internal/rx"
	"github.com/beaglabs/carnyx/internal/rx/rxtest"
)

func TestVectors(t *testing.T) {
	rxtest.Run(t, "../../testdata/vectors/sbs1", "input.bin", adapterName, func(*testing.T, string) rx.Mapper {
		return newMapper(*createDefaultConfig().(*Config))
	})
}
