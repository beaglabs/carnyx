// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package cyberreceiver is an OpenTelemetry Collector receiver for network
// sensors: Suricata EVE (alerts, anomalies, flow summaries), Zeek logs
// (notices, weirds, connection summaries, first sightings of JA4
// fingerprints) and capture files (opened, closed with their SHA-256).
// Traffic fields use OpenTelemetry's source.*, destination.*, network.*,
// tls.* and dns.* names.
package cyberreceiver

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/internal/feed"
	"github.com/beaglabs/carnyx/internal/rx"
)

const (
	adapterName    = "cyberreceiver"
	adapterVersion = "0.2.0"
	scopeName      = "github.com/beaglabs/carnyx/receiver/cyberreceiver"
)

var componentType = component.MustNewType("cyber")

// NewFactory returns the factory for the "cyber" receiver.
func NewFactory() receiver.Factory {
	return receiver.NewFactory(componentType, createDefaultConfig,
		receiver.WithLogs(createLogs, component.StabilityLevelAlpha))
}

func createLogs(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Logs) (receiver.Logs, error) {
	c := cfg.(*Config)
	var feeds []feed.Config
	for _, p := range append(append([]string{}, c.SuricataEVE...), c.Zeek...) {
		feeds = append(feeds, feed.Config{Endpoint: "file://" + p, StartAt: c.StartAt})
	}
	r := &rx.Receiver{
		Set: set, Next: next, Feeds: feeds, Interval: c.SummaryInterval,
		Adapter: contract.Adapter{Name: adapterName, Version: adapterVersion, Scope: scopeName},
		Mapper:  newMapper(*c),
	}
	if len(c.Pcap) > 0 {
		r.Producers = []rx.Producer{rx.WatchFiles("pcap", c.Pcap, c.PcapPoll)}
	}
	return r, nil
}
