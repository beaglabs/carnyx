// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package cyberreceiver

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"go.opentelemetry.io/collector/component"
)

// Config configures the cyber receiver. Each list holds glob patterns.
type Config struct {
	// SuricataEVE are Suricata eve.json files, followed as they grow.
	SuricataEVE []string `mapstructure:"suricata_eve"`
	// Zeek are Zeek log files (TSV or JSON), e.g. /opt/zeek/logs/current/*.log.
	Zeek []string `mapstructure:"zeek"`
	// Pcap are capture files (pcap or pcapng) written by a capture tool.
	Pcap []string `mapstructure:"pcap"`
	// StartAt is "end" (default: only what is written after start) or
	// "beginning" for the EVE and Zeek logs.
	StartAt string `mapstructure:"start_at"`
	// SensorID, if set, is cyber.source.id for everything; otherwise the
	// EVE file, the Zeek log directory or the capture directory.
	SensorID string `mapstructure:"sensor_id"`
	// SummaryInterval is how often flow and connection summaries are emitted.
	SummaryInterval time.Duration `mapstructure:"summary_interval"`
	// PcapPoll is how often capture files are checked.
	PcapPoll time.Duration `mapstructure:"pcap_poll"`
	// PcapCloseAfter closes a capture that has not grown for this long; a
	// capture is also closed as soon as a newer one starts in its directory.
	PcapCloseAfter time.Duration `mapstructure:"pcap_close_after"`
	// TopTalkers is how many top sources the summaries list.
	TopTalkers int `mapstructure:"top_talkers"`
	// DecodeErrorLimit caps decode_error events per summary interval.
	DecodeErrorLimit int `mapstructure:"decode_error_limit"`
}

func createDefaultConfig() component.Config {
	return &Config{StartAt: "end", SummaryInterval: time.Minute, PcapPoll: time.Second, PcapCloseAfter: time.Minute, TopTalkers: 5, DecodeErrorLimit: 10}
}

// Validate checks the configuration.
func (c *Config) Validate() error {
	var errs []error
	if len(c.SuricataEVE)+len(c.Zeek)+len(c.Pcap) == 0 {
		errs = append(errs, errors.New("set at least one of suricata_eve, zeek or pcap"))
	}
	for _, list := range [][]string{c.SuricataEVE, c.Zeek, c.Pcap} {
		for _, p := range list {
			if _, err := filepath.Match(p, ""); err != nil {
				errs = append(errs, fmt.Errorf("bad pattern %q: %w", p, err))
			}
		}
	}
	if c.StartAt != "end" && c.StartAt != "beginning" {
		errs = append(errs, errors.New(`start_at must be "end" or "beginning"`))
	}
	if c.SummaryInterval <= 0 || c.PcapPoll <= 0 || c.PcapCloseAfter <= 0 {
		errs = append(errs, errors.New("summary_interval, pcap_poll and pcap_close_after must be positive"))
	}
	if c.TopTalkers < 0 || c.DecodeErrorLimit < 0 {
		errs = append(errs, errors.New("top_talkers and decode_error_limit must not be negative"))
	}
	return errors.Join(errs...)
}
