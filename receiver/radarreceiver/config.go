// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package radarreceiver

import (
	"errors"
	"fmt"
	"time"

	"go.opentelemetry.io/collector/component"

	"github.com/beaglabs/carnyx/internal/feed"
	"github.com/beaglabs/carnyx/internal/track"
)

// Config configures the radar receiver.
type Config struct {
	// Feeds carry !AIVDM sentences: a TCP feed from an radar receiver or
	// a radar head or a tracker.
	Feeds []feed.Config `mapstructure:"feeds"`
	// SummaryInterval is how often summary events are emitted and silent
	// tracks are ended.
	SummaryInterval time.Duration `mapstructure:"summary_interval"`
	// Tracks sets when track_change and track_end are emitted.
	Tracks track.Thresholds `mapstructure:"tracks"`
	// RotationChangeS emits a status event when the antenna rotation period
	// (CAT 034) changes by this many seconds.
	RotationChangeS float64 `mapstructure:"rotation_change_s"`
	// DecodeErrorLimit caps decode_error events per summary interval.
	DecodeErrorLimit int `mapstructure:"decode_error_limit"`
	// RecordPath, if set, keeps every datagram read in this file ({source}
	// is replaced by the feed) and events point at their records with byte_range.
	RecordPath string `mapstructure:"record_path"`
}

func createDefaultConfig() component.Config {
	t := track.Defaults()
	t.SpeedKt, t.AltitudeFt, t.Refresh, t.Timeout = 25, 1000, time.Minute, 30*time.Second
	return &Config{SummaryInterval: 10 * time.Second, Tracks: t, RotationChangeS: 0.5, DecodeErrorLimit: 10}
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
