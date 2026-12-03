// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package gnssreceiver

import (
	"errors"
	"fmt"
	"time"

	"go.opentelemetry.io/collector/component"

	"github.com/beaglabs/carnyx/internal/feed"
)

// Config configures the GNSS receiver.
type Config struct {
	// Feeds are where NMEA 0183 and UBX bytes come from: a serial device, a
	// TCP port (gpsd's raw port, a receiver's network output) or a file.
	Feeds []feed.Config `mapstructure:"feeds"`
	// SourceID names the receiver in gnss.source.id. Default: the feed endpoint.
	SourceID string `mapstructure:"source_id"`
	// SummaryInterval is how often signal_summary events are emitted.
	SummaryInterval time.Duration `mapstructure:"summary_interval"`
	// FixMoveM emits a fix when the position moved this far (meters).
	FixMoveM float64 `mapstructure:"fix_move_m"`
	// FixRefresh emits a fix at least this often while one is held.
	FixRefresh time.Duration `mapstructure:"fix_refresh"`
	// JamIndicator is the UBX MON-RF jamInd (0–255) at or above which
	// jamming is reported. MON-RF's own warning/critical state also counts.
	JamIndicator int `mapstructure:"jam_indicator"`
	// CN0DropDB reports jamming when mean C/N0 falls this far below its
	// running baseline (for receivers that only speak NMEA).
	CN0DropDB float64 `mapstructure:"cn0_drop_db"`
	// DecodeErrorLimit caps decode_error events per summary interval.
	DecodeErrorLimit int `mapstructure:"decode_error_limit"`
	// RecordPath, if set, appends every byte read to this file, and events
	// point into it with byte_range locators. {source} is replaced by the
	// source id with unsafe characters as "_".
	RecordPath string `mapstructure:"record_path"`
}

func createDefaultConfig() component.Config {
	return &Config{SummaryInterval: 10 * time.Second, FixMoveM: 50, FixRefresh: time.Minute, JamIndicator: 64, CN0DropDB: 10, DecodeErrorLimit: 10}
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
	if c.FixMoveM <= 0 || c.FixRefresh <= 0 {
		errs = append(errs, errors.New("fix_move_m and fix_refresh must be positive"))
	}
	if c.JamIndicator < 1 || c.JamIndicator > 255 {
		errs = append(errs, errors.New("jam_indicator must be 1 to 255"))
	}
	if c.CN0DropDB <= 0 {
		errs = append(errs, errors.New("cn0_drop_db must be positive"))
	}
	if c.DecodeErrorLimit < 0 {
		errs = append(errs, errors.New("decode_error_limit must not be negative"))
	}
	return errors.Join(errs...)
}
