// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package vita49receiver

import (
	"math"
	"os"
	"strings"
	"time"

	"github.com/carnyx/carnyx/contract"
	"github.com/carnyx/carnyx/formats/sigmf"
)

// ArtifactConfig tells the receiver that a recording of each stream is
// retained, so events can point into it. In both templates "{stream_id}" is
// replaced by the stream ID as written in rf.source.id (e.g. 0x0000002a).
type ArtifactConfig struct {
	// ID is the recording's identifier (path or URI). Alone, it yields
	// time_range locators.
	ID string `mapstructure:"id"`
	// SigMFMeta is the path of a SigMF metadata file describing the
	// recording. When it exists and its first capture has core:datetime and
	// the global core:sample_rate is set, events get sample_range locators
	// into its dataset. ID, if empty, defaults to that dataset file.
	SigMFMeta string `mapstructure:"sigmf_meta"`
}

func (a ArtifactConfig) enabled() bool { return a.ID != "" || a.SigMFMeta != "" }

func expand(tmpl, streamID string) string { return strings.ReplaceAll(tmpl, "{stream_id}", streamID) }

type cachedMeta struct {
	mod  time.Time
	size int64
	meta *sigmf.Meta
}

// artifacts resolves locators, caching parsed SigMF metadata by mtime/size.
type artifacts struct {
	cfg   ArtifactConfig
	cache map[string]cachedMeta
}

func newArtifacts(cfg ArtifactConfig) *artifacts {
	return &artifacts{cfg: cfg, cache: map[string]cachedMeta{}}
}

func (a *artifacts) loadMeta(path string) *sigmf.Meta {
	st, err := os.Stat(path)
	if err != nil {
		delete(a.cache, path)
		return nil
	}
	if c, ok := a.cache[path]; ok && c.mod.Equal(st.ModTime()) && c.size == st.Size() {
		return c.meta
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	m, err := sigmf.Parse(f)
	if err != nil {
		// Possibly mid-write; keep the last good copy if any.
		if c, ok := a.cache[path]; ok {
			return c.meta
		}
		return nil
	}
	a.cache[path] = cachedMeta{mod: st.ModTime(), size: st.Size(), meta: m}
	return m
}

// locate fills e.ArtifactID and e.Locator for an event spanning [start, end]
// (end may equal start; a zero start means the event has no source time).
// span says whether to include the range end.
func (a *artifacts) locate(e *contract.Event, streamID string, start, end time.Time, span bool) {
	if !a.cfg.enabled() || start.IsZero() {
		return
	}
	if a.cfg.SigMFMeta != "" {
		metaPath := expand(a.cfg.SigMFMeta, streamID)
		if m := a.loadMeta(metaPath); m != nil {
			if ok := a.sampleRange(e, m, metaPath, streamID, start, end, span); ok {
				return
			}
			if a.cfg.ID == "" {
				return
			}
		}
	}
	if a.cfg.ID == "" {
		return
	}
	e.ArtifactID = expand(a.cfg.ID, streamID)
	fields := map[string]any{"start_unix_nano": start.UnixNano()}
	if span {
		fields["end_unix_nano"] = end.UnixNano()
	}
	e.Locator = &contract.Locator{Kind: contract.TimeRange, Fields: fields}
}

func (a *artifacts) sampleRange(e *contract.Event, m *sigmf.Meta, metaPath, streamID string, start, end time.Time, span bool) bool {
	rate, ok := m.SampleRate()
	if !ok || len(m.Captures) == 0 {
		return false
	}
	first, _ := sigmf.Int(m.Captures[0], "core:sample_start")
	t0, ok := m.TimeAt(first)
	if !ok || start.Before(t0) {
		return false
	}
	fields := map[string]any{
		"sample_start": first + int64(math.Round(start.Sub(t0).Seconds()*rate)),
	}
	if span {
		fields["sample_count"] = int64(math.Round(end.Sub(start).Seconds() * rate))
	}
	e.ArtifactID = m.DataPath(metaPath)
	if a.cfg.ID != "" {
		e.ArtifactID = expand(a.cfg.ID, streamID)
	}
	e.Locator = &contract.Locator{Kind: contract.SampleRange, Fields: fields}
	return true
}
