// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package custodyprocessor signs every log record into a hash chain: each
// record gets custody.sha256 (its canonical form), custody.prev_sha256 (the
// previous record's), an Ed25519 custody.signature over both, and
// custody.key_id. A gap, an edit or a reordering is then detectable.
package custodyprocessor

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/processor/processorhelper"

	"github.com/beaglabs/carnyx/internal/custody"
)

var componentType = component.MustNewType("custody")

// NewFactory returns the factory for the "custody" processor.
func NewFactory() processor.Factory {
	return processor.NewFactory(componentType, createDefaultConfig,
		processor.WithLogs(createLogs, component.StabilityLevelAlpha))
}

func createLogs(ctx context.Context, set processor.Settings, cfg component.Config, next consumer.Logs) (processor.Logs, error) {
	key, err := custody.LoadKey(cfg.(*Config).KeyFile)
	if err != nil {
		return nil, err
	}
	s := newSigner(key)
	return processorhelper.NewLogs(ctx, set, cfg, next, s.process,
		processorhelper.WithCapabilities(consumer.Capabilities{MutatesData: true}))
}
