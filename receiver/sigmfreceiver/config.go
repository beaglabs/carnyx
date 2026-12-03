// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sigmfreceiver

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"go.opentelemetry.io/collector/component"
)

const (
	startBeginning = "beginning"
	startEnd       = "end"
	minPoll        = 100 * time.Millisecond
)

// Config configures the SigMF receiver.
type Config struct {
	// Include lists glob patterns of metadata files to watch. Only matches
	// ending in .sigmf-meta are read.
	Include []string `mapstructure:"include"`
	// PollInterval is how often the patterns are re-checked. Minimum 100ms.
	PollInterval time.Duration `mapstructure:"poll_interval"`
	// StartAt is "beginning" (emit what files already contain) or "end"
	// (only emit what changes after the receiver starts).
	StartAt string `mapstructure:"start_at"`
	// Storage optionally names a storage extension used to remember what
	// was already emitted across restarts.
	Storage *component.ID `mapstructure:"storage"`
}

func createDefaultConfig() component.Config {
	return &Config{PollInterval: time.Second, StartAt: startBeginning}
}

// Validate checks the configuration.
func (c *Config) Validate() error {
	var errs []error
	if len(c.Include) == 0 {
		errs = append(errs, errors.New("include: at least one pattern is required"))
	}
	for _, p := range c.Include {
		if _, err := filepath.Match(p, ""); err != nil {
			errs = append(errs, fmt.Errorf("include: bad pattern %q: %w", p, err))
		}
	}
	if c.PollInterval < minPoll {
		errs = append(errs, fmt.Errorf("poll_interval must be at least %s", minPoll))
	}
	if c.StartAt != startBeginning && c.StartAt != startEnd {
		errs = append(errs, fmt.Errorf("start_at must be %q or %q", startBeginning, startEnd))
	}
	return errors.Join(errs...)
}
