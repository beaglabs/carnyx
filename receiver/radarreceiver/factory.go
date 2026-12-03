// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package radarreceiver is an OpenTelemetry Collector receiver for ASTERIX:
// CAT 062 system tracks become track start, change and end events, CAT 048
// target reports are counted into plot summaries, and CAT 034 service
// messages report the radar's status.
package radarreceiver

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/internal/rx"
)

const (
	adapterName    = "radarreceiver"
	adapterVersion = "0.2.0"
	scopeName      = "github.com/beaglabs/carnyx/receiver/radarreceiver"
)

var componentType = component.MustNewType("radar")

// NewFactory returns the factory for the "radar" receiver.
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
