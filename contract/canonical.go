// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"encoding/json"

	"go.opentelemetry.io/collector/pdata/plog"
)

// CanonicalRecord is the language-neutral form of one log record used by the
// golden test vectors. Observed time and resource attributes are left out
// because they vary between runs and implementations.
type CanonicalRecord struct {
	EventName      string         `json:"event_name"`
	TimeUnixNano   uint64         `json:"time_unix_nano"`
	SeverityNumber int32          `json:"severity_number"`
	Attributes     map[string]any `json:"attributes"`
	Body           any            `json:"body"`
}

// Canonical renders every log record in ld, in emit order, as a JSON array of
// CanonicalRecord with two-space indentation, sorted map keys and a trailing
// newline.
func Canonical(ld plog.Logs) ([]byte, error) {
	recs := []CanonicalRecord{}
	for _, rl := range ld.ResourceLogs().All() {
		for _, sl := range rl.ScopeLogs().All() {
			for _, lr := range sl.LogRecords().All() {
				recs = append(recs, CanonicalRecord{
					EventName:      lr.EventName(),
					TimeUnixNano:   uint64(lr.Timestamp()),
					SeverityNumber: int32(lr.SeverityNumber()),
					Attributes:     lr.Attributes().AsRaw(),
					Body:           lr.Body().AsRaw(),
				})
			}
		}
	}
	out, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}
