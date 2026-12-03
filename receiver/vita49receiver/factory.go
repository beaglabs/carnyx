// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

// Package vita49receiver is an OpenTelemetry Collector receiver that listens
// for VITA 49 packets over UDP and emits rf.* contract events: context
// changes, periodic stream summaries and decode errors.
package vita49receiver

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"
)

const (
	adapterName    = "vita49receiver"
	adapterVersion = "0.1.0"
	scopeName      = "github.com/carnyx/carnyx/receiver/vita49receiver"
)

var componentType = component.MustNewType("vita49")

// NewFactory returns the factory for the "vita49" receiver.
func NewFactory() receiver.Factory {
	return receiver.NewFactory(componentType, createDefaultConfig,
		receiver.WithLogs(createLogs, component.StabilityLevelAlpha))
}

func createLogs(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Logs) (receiver.Logs, error) {
	return &udpReceiver{cfg: cfg.(*Config), set: set, next: next}, nil
}
