// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package contract

// LocatorKind names how a locator addresses data inside an artifact.
type LocatorKind string

// Locator kinds defined by contract v0.1.
const (
	SampleRange LocatorKind = "sample_range"
	PacketIndex LocatorKind = "packet_index"
	ByteRange   LocatorKind = "byte_range"
	DatasetPath LocatorKind = "dataset_path"
	RecordID    LocatorKind = "record_id"
	TimeRange   LocatorKind = "time_range"
)

// requiredLocatorField is the field each kind must carry.
var requiredLocatorField = map[LocatorKind]string{
	SampleRange: "sample_start",
	PacketIndex: "packet_index",
	ByteRange:   "byte_start",
	DatasetPath: "dataset_path",
	RecordID:    "record_id",
	TimeRange:   "start_unix_nano",
}

// Locator points at the exact data behind an event inside the artifact named
// by Event.ArtifactID. Field keys are written without the "rf.locator."
// prefix, e.g. "sample_start".
type Locator struct {
	Kind   LocatorKind
	Fields map[string]any
}
