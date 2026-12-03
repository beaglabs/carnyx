// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package acousticreceiver

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"go.opentelemetry.io/collector/component"

	"github.com/beaglabs/carnyx/contract"
)

// Config configures the acoustic receiver. Lists hold glob patterns.
type Config struct {
	// Recordings are WAV / Broadcast Wave files, reported once each is complete.
	Recordings []string `mapstructure:"recordings"`
	// SelectionTables are Raven selection tables; each new selection is a detection.
	SelectionTables []string `mapstructure:"selection_tables"`
	// SensorID, if set, is acoustic.source.id; otherwise each file's directory.
	SensorID string `mapstructure:"sensor_id"`
	// Poll is how often the files are checked.
	Poll time.Duration `mapstructure:"poll"`
	// Settle is how long a recording must stay the same size, with a
	// complete RIFF header, before it is reported.
	Settle time.Duration `mapstructure:"settle"`
	// LabelColumn names the selection table column holding the label.
	// Default: the first of Annotation, Label, Class, Species, Tags.
	LabelColumn string `mapstructure:"label_column"`
	// EmitterIDColumn names a column (a track or individual id) whose value
	// becomes emitter.id "acoustic:<value>".
	EmitterIDColumn string `mapstructure:"emitter_id_column"`
	// Labels maps words found in a label (case-insensitive) to an
	// emitter.class; they are added to, and override, the defaults.
	Labels map[string]string `mapstructure:"labels"`
	// DecodeErrorLimit caps decode_error events per poll.
	DecodeErrorLimit int `mapstructure:"decode_error_limit"`
}

func createDefaultConfig() component.Config {
	return &Config{Poll: 2 * time.Second, Settle: 5 * time.Second, DecodeErrorLimit: 10}
}

// Validate checks the configuration.
func (c *Config) Validate() error {
	var errs []error
	if len(c.Recordings)+len(c.SelectionTables) == 0 {
		errs = append(errs, errors.New("set recordings, selection_tables or both"))
	}
	for _, p := range append(append([]string{}, c.Recordings...), c.SelectionTables...) {
		if _, err := filepath.Match(p, ""); err != nil {
			errs = append(errs, fmt.Errorf("bad pattern %q: %w", p, err))
		}
	}
	if c.Poll <= 0 || c.Settle <= 0 {
		errs = append(errs, errors.New("poll and settle must be positive"))
	}
	for word, class := range c.Labels {
		if !slices.Contains(contract.EmitterClasses, class) {
			errs = append(errs, fmt.Errorf("labels: %q maps to %q, not an emitter class", word, class))
		}
	}
	return errors.Join(errs...)
}
