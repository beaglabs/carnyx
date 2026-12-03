// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package vita49receiver

import (
	"errors"
	"fmt"
	"net"
	"time"

	"go.opentelemetry.io/collector/component"
)

// Config configures the VITA 49 receiver.
type Config struct {
	// Endpoint is the UDP host:port to listen on.
	Endpoint string `mapstructure:"endpoint"`
	// MulticastGroup, if set, is a multicast group to join; the port comes
	// from Endpoint.
	MulticastGroup string `mapstructure:"multicast_group"`
	// MulticastIface is the interface name to join the group on.
	MulticastIface string `mapstructure:"multicast_interface"`
	// ReadBufferBytes sets the socket receive buffer (SO_RCVBUF).
	ReadBufferBytes int `mapstructure:"read_buffer_bytes"`
	// SummaryInterval is how often stream summaries are emitted.
	SummaryInterval time.Duration `mapstructure:"summary_interval"`
	// StreamTimeout is how long an idle stream's state is kept.
	StreamTimeout time.Duration `mapstructure:"stream_timeout"`
	// DecodeErrorLimit caps decode_error events per summary interval.
	DecodeErrorLimit int `mapstructure:"decode_error_limit"`
	// MaxStreams caps how many streams are tracked at once. Packets from
	// further streams are counted in one "overflow" summary per interval.
	MaxStreams int `mapstructure:"max_streams"`
	// Artifact describes retained recordings of the streams.
	Artifact ArtifactConfig `mapstructure:"artifact"`
}

func createDefaultConfig() component.Config {
	return &Config{
		Endpoint:         "0.0.0.0:4991",
		ReadBufferBytes:  4 << 20,
		SummaryInterval:  time.Second,
		StreamTimeout:    time.Minute,
		DecodeErrorLimit: 10,
		MaxStreams:       10000,
	}
}

// Validate checks the configuration.
func (c *Config) Validate() error {
	var errs []error
	if _, _, err := net.SplitHostPort(c.Endpoint); err != nil {
		errs = append(errs, fmt.Errorf("endpoint: %w", err))
	}
	if c.MulticastGroup != "" {
		ip := net.ParseIP(c.MulticastGroup)
		if ip == nil || !ip.IsMulticast() {
			errs = append(errs, fmt.Errorf("multicast_group %q is not a multicast address", c.MulticastGroup))
		}
	} else if c.MulticastIface != "" {
		errs = append(errs, errors.New("multicast_interface requires multicast_group"))
	}
	if c.ReadBufferBytes < 0 {
		errs = append(errs, errors.New("read_buffer_bytes must not be negative"))
	}
	if c.SummaryInterval <= 0 {
		errs = append(errs, errors.New("summary_interval must be positive"))
	}
	if c.StreamTimeout <= 0 {
		errs = append(errs, errors.New("stream_timeout must be positive"))
	}
	if c.MaxStreams <= 0 {
		errs = append(errs, errors.New("max_streams must be positive"))
	}
	if c.DecodeErrorLimit < 0 {
		errs = append(errs, errors.New("decode_error_limit must not be negative"))
	}
	return errors.Join(errs...)
}
