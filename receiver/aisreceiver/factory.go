// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package aisreceiver is an OpenTelemetry Collector receiver for AIS
// (!AIVDM sentences). Each vessel is an emitter and a track: it reports
// track start, change and end, static data and periodic summaries.
package aisreceiver

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/internal/rx"
)

const (
	adapterName    = "aisreceiver"
	adapterVersion = "0.2.0"
	scopeName      = "github.com/beaglabs/carnyx/receiver/aisreceiver"
)

var componentType = component.MustNewType("ais")

// NewFactory returns the factory for the "ais" receiver.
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
