// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package raven reads Raven Pro selection tables: tab-separated text with a
// header row, one row per selection per view.
package raven

import (
	"errors"
	"strconv"
	"strings"
)

// Selection is one selection, taken from its first view's row.
type Selection struct {
	Number    int64
	View      string
	Channel   int64 // 1-based, as Raven numbers channels
	BeginS    float64
	EndS      float64
	LowHz     *float64
	HighHz    *float64
	BeginFile string // "Begin File" or "Begin Path", when present
	FileOffS  float64
	// HasFileOffset is true when the table has a "File Offset (s)" column:
	// then FileOffS, not BeginS, is where the selection starts in BeginFile.
	HasFileOffset bool
	Fields        map[string]string // every column, by header name
	Raw           string            // the row as written
}

// Parse reads a table. Each selection appears once, from its first row, with
// the frequency band of a later view's row when the first lacks one.
func Parse(text string) ([]Selection, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return nil, errors.New("raven: empty table")
	}
	header := strings.Split(lines[0], "\t")
	col := map[string]int{}
	for i, h := range header {
		col[strings.TrimSpace(h)] = i
	}
	for _, need := range []string{"Selection", "Begin Time (s)", "End Time (s)"} {
		if _, ok := col[need]; !ok {
			return nil, errors.New("raven: no " + need + " column")
		}
	}
	seen := map[int64]int{}
	var out []Selection
	for _, ln := range lines[1:] {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		vals := strings.Split(ln, "\t")
		get := func(name string) string {
			if i, ok := col[name]; ok && i < len(vals) {
				return strings.TrimSpace(vals[i])
			}
			return ""
		}
		n, err := strconv.ParseInt(get("Selection"), 10, 64)
		if err != nil {
			return out, errors.New("raven: bad Selection " + strconv.Quote(get("Selection")))
		}
		if i, ok := seen[n]; ok {
			// A later view of the same selection: fill in the band the
			// waveform view lacks.
			if out[i].LowHz == nil {
				out[i].LowHz = num(get("Low Freq (Hz)"))
			}
			if out[i].HighHz == nil {
				out[i].HighHz = num(get("High Freq (Hz)"))
			}
			continue
		}
		seen[n] = len(out)
		s := Selection{Number: n, View: get("View"), Channel: 1, Fields: map[string]string{}, Raw: ln}
		for name, i := range col {
			if i < len(vals) {
				s.Fields[name] = strings.TrimSpace(vals[i])
			}
		}
		if c, err := strconv.ParseInt(get("Channel"), 10, 64); err == nil {
			s.Channel = c
		}
		if s.BeginS, err = strconv.ParseFloat(get("Begin Time (s)"), 64); err != nil {
			return out, errors.New("raven: bad Begin Time in selection " + strconv.FormatInt(n, 10))
		}
		if s.EndS, err = strconv.ParseFloat(get("End Time (s)"), 64); err != nil {
			return out, errors.New("raven: bad End Time in selection " + strconv.FormatInt(n, 10))
		}
		s.LowHz, s.HighHz = num(get("Low Freq (Hz)")), num(get("High Freq (Hz)"))
		s.BeginFile = get("Begin Path")
		if s.BeginFile == "" {
			s.BeginFile = get("Begin File")
		}
		if v := num(get("File Offset (s)")); v != nil {
			s.FileOffS, s.HasFileOffset = *v, true
		}
		out = append(out, s)
	}
	return out, nil
}

func num(s string) *float64 {
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}
