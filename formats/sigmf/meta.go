// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

// Package sigmf parses SigMF 1.x metadata (.sigmf-meta). It has no
// OpenTelemetry dependencies. Unknown namespaces are kept as-is.
package sigmf

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"
	"time"
)

// Meta is a parsed SigMF metadata file. Integers are int64, other numbers
// float64, objects map[string]any and arrays []any.
type Meta struct {
	Global      map[string]any
	Captures    []map[string]any
	Annotations []map[string]any
	// Raw holds each element's original JSON, for change detection.
	Raw struct {
		Global      json.RawMessage
		Captures    []json.RawMessage
		Annotations []json.RawMessage
	}
}

// Parse reads one metadata document.
func Parse(r io.Reader) (*Meta, error) {
	var doc struct {
		Global      json.RawMessage   `json:"global"`
		Captures    []json.RawMessage `json:"captures"`
		Annotations []json.RawMessage `json:"annotations"`
	}
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return nil, fmt.Errorf("sigmf: %w", err)
	}
	if len(doc.Global) == 0 || string(doc.Global) == "null" {
		return nil, errors.New("sigmf: missing global object")
	}
	m := &Meta{}
	var err error
	if m.Global, err = object(doc.Global); err != nil {
		return nil, fmt.Errorf("sigmf: global: %w", err)
	}
	for i, raw := range doc.Captures {
		o, err := object(raw)
		if err != nil {
			return nil, fmt.Errorf("sigmf: capture %d: %w", i, err)
		}
		m.Captures = append(m.Captures, o)
	}
	for i, raw := range doc.Annotations {
		o, err := object(raw)
		if err != nil {
			return nil, fmt.Errorf("sigmf: annotation %d: %w", i, err)
		}
		m.Annotations = append(m.Annotations, o)
	}
	m.Raw.Global, m.Raw.Captures, m.Raw.Annotations = doc.Global, doc.Captures, doc.Annotations
	return m, nil
}

func object(raw json.RawMessage) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v map[string]any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if v == nil {
		return nil, errors.New("not an object")
	}
	return normalize(v).(map[string]any), nil
}

func normalize(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		f, _ := t.Float64()
		return f
	case map[string]any:
		for k, e := range t {
			t[k] = normalize(e)
		}
		return t
	case []any:
		for i, e := range t {
			t[i] = normalize(e)
		}
		return t
	default:
		return v
	}
}

// Number returns m[key] as a float64 if it is numeric.
func Number(m map[string]any, key string) (float64, bool) {
	switch v := m[key].(type) {
	case int64:
		return float64(v), true
	case float64:
		return v, true
	}
	return 0, false
}

// Int returns m[key] as an int64 if it is an integer.
func Int(m map[string]any, key string) (int64, bool) {
	v, ok := m[key].(int64)
	return v, ok
}

// Version returns global core:version, or "".
func (m *Meta) Version() string {
	s, _ := m.Global["core:version"].(string)
	return s
}

// SampleRate returns global core:sample_rate when it is a positive number.
func (m *Meta) SampleRate() (float64, bool) {
	r, ok := Number(m.Global, "core:sample_rate")
	return r, ok && r > 0
}

// DataPath returns the dataset file for the metadata at metaPath: the
// core:dataset file in the same directory when set, else <base>.sigmf-data.
func (m *Meta) DataPath(metaPath string) string {
	if ds, ok := m.Global["core:dataset"].(string); ok && ds != "" {
		return filepath.Join(filepath.Dir(metaPath), filepath.Base(ds))
	}
	return strings.TrimSuffix(metaPath, ".sigmf-meta") + ".sigmf-data"
}

func sampleStart(c map[string]any) int64 {
	s, _ := Int(c, "core:sample_start")
	return s
}

// TimeAt returns the time of the given sample: the governing capture (the
// last one starting at or before it) must carry core:datetime, and a sample
// past the capture start also needs core:sample_rate.
func (m *Meta) TimeAt(sample int64) (time.Time, bool) {
	gov := -1
	for i, c := range m.Captures {
		if sampleStart(c) <= sample {
			gov = i
		}
	}
	if gov < 0 {
		return time.Time{}, false
	}
	c := m.Captures[gov]
	s, ok := c["core:datetime"].(string)
	if !ok {
		return time.Time{}, false
	}
	t0, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	off := sample - sampleStart(c)
	if off == 0 {
		return t0.UTC(), true
	}
	rate, ok := m.SampleRate()
	if !ok {
		return time.Time{}, false
	}
	return t0.Add(time.Duration(math.Round(float64(off) / rate * 1e9))).UTC(), true
}

// CaptureCount returns the number of samples in capture i: up to the next
// capture, or for the last capture up to totalSamples (unknown when < 0).
func (m *Meta) CaptureCount(i int, totalSamples int64) (int64, bool) {
	if i < 0 || i >= len(m.Captures) {
		return 0, false
	}
	start := sampleStart(m.Captures[i])
	end := totalSamples
	if i+1 < len(m.Captures) {
		end = sampleStart(m.Captures[i+1])
	}
	if end < start {
		return 0, false
	}
	return end - start, true
}
