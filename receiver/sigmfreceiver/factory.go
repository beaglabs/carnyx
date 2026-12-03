// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

// Package sigmfreceiver is an OpenTelemetry Collector receiver that watches
// SigMF metadata files and emits rf.* contract events for recordings,
// captures and annotations.
package sigmfreceiver

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"
)

const (
	adapterName    = "sigmfreceiver"
	adapterVersion = "0.1.0"
	scopeName      = "github.com/carnyx/carnyx/receiver/sigmfreceiver"
)

var componentType = component.MustNewType("sigmf")

// NewFactory returns the factory for the "sigmf" receiver.
func NewFactory() receiver.Factory {
	return receiver.NewFactory(componentType, createDefaultConfig,
		receiver.WithLogs(createLogs, component.StabilityLevelAlpha))
}

func createLogs(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Logs) (receiver.Logs, error) {
	return newReceiver(set, cfg.(*Config), next), nil
}
