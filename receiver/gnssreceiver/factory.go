// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package gnssreceiver is an OpenTelemetry Collector receiver for GNSS
// receivers speaking NMEA 0183 and u-blox UBX. It reports fixes, signal
// strength per constellation, jamming and spoofing as gnss.* contract events.
package gnssreceiver

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/internal/rx"
)

const (
	adapterName    = "gnssreceiver"
	adapterVersion = "0.2.0"
	scopeName      = "github.com/beaglabs/carnyx/receiver/gnssreceiver"
)

var componentType = component.MustNewType("gnss")

// NewFactory returns the factory for the "gnss" receiver.
func NewFactory() receiver.Factory {
	return receiver.NewFactory(componentType, createDefaultConfig,
		receiver.WithLogs(createLogs, component.StabilityLevelAlpha))
}

func createLogs(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Logs) (receiver.Logs, error) {
	c := cfg.(*Config)
	return &rx.Receiver{
		Set: set, Next: next, Feeds: c.Feeds, Interval: c.SummaryInterval,
		Adapter: contract.Adapter{Name: adapterName, Version: adapterVersion, Scope: scopeName},
		Mapper:  newMapper(*c),
	}, nil
}
