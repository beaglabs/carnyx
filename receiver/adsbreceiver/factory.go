// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package adsbreceiver is an OpenTelemetry Collector receiver for ADS-B
// from SBS-1 BaseStation feeds. Each aircraft is an emitter and a track: it
// reports track start, change and end, identification and summaries.
package adsbreceiver

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/internal/rx"
)

const (
	adapterName    = "adsbreceiver"
	adapterVersion = "0.2.0"
	scopeName      = "github.com/beaglabs/carnyx/receiver/adsbreceiver"
)

var componentType = component.MustNewType("adsb")

// NewFactory returns the factory for the "adsb" receiver.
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
