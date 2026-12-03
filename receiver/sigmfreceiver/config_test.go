// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sigmfreceiver

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDefaultConfig(t *testing.T) {
	c := NewFactory().CreateDefaultConfig().(*Config)
	assert.Equal(t, time.Second, c.PollInterval)
	assert.Equal(t, "beginning", c.StartAt)
	assert.Equal(t, "sigmf", NewFactory().Type().String())
}

func TestConfigValidate(t *testing.T) {
	ok := func() *Config {
		c := NewFactory().CreateDefaultConfig().(*Config)
		c.Include = []string{"/data/*.sigmf-meta"}
		return c
	}
	assert.NoError(t, ok().Validate())

	c := ok()
	c.Include = nil
	assert.Error(t, c.Validate())

	c = ok()
	c.Include = []string{"/data/[.sigmf-meta"}
	assert.Error(t, c.Validate())

	c = ok()
	c.StartAt = "middle"
	assert.Error(t, c.Validate())

	c = ok()
	c.PollInterval = 50 * time.Millisecond
	assert.Error(t, c.Validate())
}
