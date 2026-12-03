// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package vita49receiver

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDefaultConfig(t *testing.T) {
	f := NewFactory()
	c := f.CreateDefaultConfig().(*Config)
	assert.Equal(t, "vita49", f.Type().String())
	assert.Equal(t, "0.0.0.0:4991", c.Endpoint)
	assert.Equal(t, 4<<20, c.ReadBufferBytes)
	assert.Equal(t, time.Second, c.SummaryInterval)
	assert.Equal(t, time.Minute, c.StreamTimeout)
	assert.Equal(t, 10, c.DecodeErrorLimit)
	assert.Equal(t, 10000, c.MaxStreams)
	assert.NoError(t, c.Validate())
}

func TestConfigValidate(t *testing.T) {
	cases := map[string]func(c *Config){
		"bad endpoint":        func(c *Config) { c.Endpoint = "nope" },
		"bad multicast":       func(c *Config) { c.MulticastGroup = "10.0.0.1" },
		"unparsable group":    func(c *Config) { c.MulticastGroup = "group" },
		"zero summary":        func(c *Config) { c.SummaryInterval = 0 },
		"zero timeout":        func(c *Config) { c.StreamTimeout = 0 },
		"negative limit":      func(c *Config) { c.DecodeErrorLimit = -1 },
		"negative buffer":     func(c *Config) { c.ReadBufferBytes = -1 },
		"iface without group": func(c *Config) { c.MulticastIface = "eth0" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c := NewFactory().CreateDefaultConfig().(*Config)
			mutate(c)
			assert.Error(t, c.Validate())
		})
	}
	c := NewFactory().CreateDefaultConfig().(*Config)
	c.MulticastGroup = "239.1.2.3"
	assert.NoError(t, c.Validate())
}
