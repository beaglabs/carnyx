// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package acousticreceiver is an OpenTelemetry Collector receiver for
// acoustic sensors: each finished WAV / Broadcast Wave recording is reported
// with its SHA-256, and each selection in a Raven table is a detection that
// points at its samples and channel.
package acousticreceiver

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/internal/rx"
)

const (
	adapterName    = "acousticreceiver"
	adapterVersion = "0.2.0"
	scopeName      = "github.com/beaglabs/carnyx/receiver/acousticreceiver"
)

var componentType = component.MustNewType("acoustic")

// NewFactory returns the factory for the "acoustic" receiver.
func NewFactory() receiver.Factory {
	return receiver.NewFactory(componentType, createDefaultConfig,
		receiver.WithLogs(createLogs, component.StabilityLevelAlpha))
}

func createLogs(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Logs) (receiver.Logs, error) {
	c := cfg.(*Config)
	var producers []rx.Producer
	if len(c.Recordings) > 0 {
		producers = append(producers, rx.WatchFiles("wav", c.Recordings, c.Poll))
	}
	if len(c.SelectionTables) > 0 {
		producers = append(producers, rx.WatchFiles("raven", c.SelectionTables, c.Poll))
	}
	return &rx.Receiver{
		Set: set, Next: next, Producers: producers, Interval: c.Poll,
		Adapter: contract.Adapter{Name: adapterName, Version: adapterVersion, Scope: scopeName},
		Mapper:  newMapper(*c),
	}, nil
}
