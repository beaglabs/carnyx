// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package gnssreceiver

import (
	"testing"

	"github.com/beaglabs/carnyx/internal/rx"
	"github.com/beaglabs/carnyx/internal/rx/rxtest"
)

func newTestMapper(*testing.T, string) rx.Mapper {
	cfg := *createDefaultConfig().(*Config)
	return newMapper(cfg)
}

func TestVectors(t *testing.T) {
	rxtest.Run(t, "../../testdata/vectors/nmea0183", "input.bin", adapterName, newTestMapper)
	rxtest.Run(t, "../../testdata/vectors/ubx", "input.bin", adapterName, newTestMapper)
}
