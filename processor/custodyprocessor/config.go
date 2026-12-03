// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package custodyprocessor

import (
	"errors"

	"go.opentelemetry.io/collector/component"
)

// Config configures the custody processor.
type Config struct {
	// KeyFile is a PEM PKCS #8 Ed25519 private key (carnyx-custody keygen).
	KeyFile string `mapstructure:"key_file"`
}

func createDefaultConfig() component.Config { return &Config{} }

// Validate checks the configuration.
func (c *Config) Validate() error {
	if c.KeyFile == "" {
		return errors.New("key_file is required")
	}
	return nil
}
