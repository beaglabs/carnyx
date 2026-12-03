// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package rx

import (
	"os"
	"regexp"
	"strings"

	"github.com/beaglabs/carnyx/contract"
)

var unsafe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Recorder appends what a stream receiver reads to one file per source, so
// events can point at the exact bytes with byte_range locators. Path is a
// template where {source} becomes the source id with unsafe characters as "_".
type Recorder struct {
	Path  string
	files map[string]*os.File
}

// Artifact returns the recording path for a source, or "" when not recording.
func (r *Recorder) Artifact(source string) string {
	if r == nil || r.Path == "" {
		return ""
	}
	return strings.ReplaceAll(r.Path, "{source}", strings.Trim(unsafe.ReplaceAllString(source, "_"), "_"))
}

// Append writes b to the source's recording and returns the offset it was
// written at, or -1 when not recording or on error.
func (r *Recorder) Append(source string, b []byte) int64 {
	path := r.Artifact(source)
	if path == "" {
		return -1
	}
	if r.files == nil {
		r.files = map[string]*os.File{}
	}
	f := r.files[path]
	if f == nil {
		var err error
		if f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644); err != nil {
			return -1
		}
		r.files[path] = f
	}
	st, err := f.Stat()
	if err != nil {
		return -1
	}
	if _, err := f.Write(b); err != nil {
		return -1
	}
	return st.Size()
}

// Locate points e at n bytes from offset in the source's recording.
func (r *Recorder) Locate(e *contract.Event, source string, offset, n int64) {
	path := r.Artifact(source)
	if offset < 0 || path == "" {
		return
	}
	e.ArtifactID = path
	e.Locator = &contract.Locator{Kind: contract.ByteRange, Fields: map[string]any{"byte_start": offset, "byte_count": n}}
}
