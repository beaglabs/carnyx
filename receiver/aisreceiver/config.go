// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package aisreceiver

import (
	"errors"
	"fmt"
	"time"

	"go.opentelemetry.io/collector/component"

	"github.com/beaglabs/carnyx/internal/feed"
	"github.com/beaglabs/carnyx/internal/track"
)

// Config configures the AIS receiver.
type Config struct {
	// Feeds carry !AIVDM sentences: a TCP feed from an AIS receiver or
	// aggregator, UDP datagrams, a serial port or a log file.
	Feeds []feed.Config `mapstructure:"feeds"`
	// SourceID names the receiver in ais.source.id. Default: the feed endpoint.
	SourceID string `mapstructure:"source_id"`
	// SummaryInterval is how often summary events are emitted and silent
	// tracks are ended.
	SummaryInterval time.Duration `mapstructure:"summary_interval"`
	// Tracks sets when track_change and track_end are emitted.
	Tracks track.Thresholds `mapstructure:"tracks"`
	// DecodeErrorLimit caps decode_error events per summary interval.
	DecodeErrorLimit int `mapstructure:"decode_error_limit"`
	// RecordPath, if set, keeps every sentence read in this file ({source}
	// is replaced) and events point at their sentences with byte_range.
	RecordPath string `mapstructure:"record_path"`
}

func createDefaultConfig() component.Config {
	t := track.Defaults()
	t.SpeedKt, t.Refresh, t.Timeout = 3, 5*time.Minute, 10*time.Minute
	return &Config{SummaryInterval: time.Minute, Tracks: t, DecodeErrorLimit: 10}
}

// Validate checks the configuration.
func (c *Config) Validate() error {
	var errs []error
	if len(c.Feeds) == 0 {
		errs = append(errs, errors.New("feeds: at least one is required"))
	}
	for i, f := range c.Feeds {
		if err := f.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("feeds[%d]: %w", i, err))
		}
	}
	if c.SummaryInterval <= 0 {
		errs = append(errs, errors.New("summary_interval must be positive"))
	}
	if c.Tracks.Timeout <= 0 || c.Tracks.MaxTracks <= 0 {
		errs = append(errs, errors.New("tracks: timeout and max_tracks must be positive"))
	}
	if c.DecodeErrorLimit < 0 {
		errs = append(errs, errors.New("decode_error_limit must not be negative"))
	}
	return errors.Join(errs...)
}
