// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sim

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// recorder writes a SigMF recording: samples are appended to the dataset and
// the metadata is rewritten atomically (temp file + rename) on every tune.
type recorder struct {
	data     *os.File
	metaPath string
	global   map[string]any
	captures []map[string]any
}

func newRecorder(dir, name string, rate float64) (*recorder, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	data, err := os.Create(filepath.Join(dir, name+".sigmf-data"))
	if err != nil {
		return nil, err
	}
	return &recorder{
		data:     data,
		metaPath: filepath.Join(dir, name+".sigmf-meta"),
		global: map[string]any{
			"core:datatype":    "ci16_le",
			"core:sample_rate": rate,
			"core:version":     "1.2.0",
			"core:recorder":    "vita49sim",
			"core:description": "Simulated VITA 49 stream " + name,
		},
	}, nil
}

func (r *recorder) addCapture(sample int64, freq float64, at time.Time) error {
	r.captures = append(r.captures, map[string]any{
		"core:sample_start": sample,
		"core:frequency":    freq,
		"core:datetime":     at.UTC().Format(time.RFC3339Nano),
	})
	return r.writeMeta()
}

func (r *recorder) writeMeta() error {
	b, err := json.MarshalIndent(map[string]any{
		"global":      r.global,
		"captures":    r.captures,
		"annotations": []any{},
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp := r.metaPath + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, r.metaPath)
}

func (r *recorder) writeSamples(b []byte) error {
	_, err := r.data.Write(b)
	return err
}

func (r *recorder) close() error { return r.data.Close() }
