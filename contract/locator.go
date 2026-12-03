// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package contract

// LocatorKind names how a locator addresses data inside an artifact.
type LocatorKind string

// Locator kinds defined by the contract. frame_range and grid_cell are new in v0.2.
const (
	SampleRange LocatorKind = "sample_range"
	PacketIndex LocatorKind = "packet_index"
	ByteRange   LocatorKind = "byte_range"
	DatasetPath LocatorKind = "dataset_path"
	RecordID    LocatorKind = "record_id"
	TimeRange   LocatorKind = "time_range"
	FrameRange  LocatorKind = "frame_range"
	GridCell    LocatorKind = "grid_cell"
)

// requiredLocatorField is the field each kind must carry.
var requiredLocatorField = map[LocatorKind]string{
	SampleRange: "sample_start",
	PacketIndex: "packet_index",
	ByteRange:   "byte_start",
	DatasetPath: "dataset_path",
	RecordID:    "record_id",
	TimeRange:   "start_unix_nano",
	FrameRange:  "frame_start",
	GridCell:    "variable",
}

// LocatorKinds lists every kind, for the schema and for consumers.
func LocatorKinds() map[LocatorKind]string {
	out := make(map[LocatorKind]string, len(requiredLocatorField))
	for k, v := range requiredLocatorField {
		out[k] = v
	}
	return out
}

// Locator points at the exact data behind an event inside the artifact named
// by Event.ArtifactID. Field keys are written without the "<domain>.locator."
// prefix, e.g. "sample_start". sample_range may carry "channel" for
// multichannel audio and seismic data.
type Locator struct {
	Kind   LocatorKind
	Fields map[string]any
}
