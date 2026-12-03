// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package zeek reads Zeek logs line by line, in either of Zeek's writers:
// tab-separated with "#fields" headers (the default) or JSON
// (LogAscii::use_json).
package zeek

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Log holds one log file's header state. The zero value expects either form.
type Log struct {
	fields []string
	sep    string
	unset  string
	empty  string
	Path   string // from "#path", e.g. "conn"
}

// ErrHeader is returned for header and comment lines, which carry no record.
var ErrHeader = errors.New("zeek: header line")

// Line parses one line into a record. Values are strings for TSV logs,
// JSON types for JSON logs; "ts" is always float seconds since the epoch.
func (l *Log) Line(text []byte) (map[string]any, error) {
	text = bytes.TrimRight(text, "\r")
	if len(text) == 0 {
		return nil, ErrHeader
	}
	if text[0] == '{' {
		var rec map[string]any
		d := json.NewDecoder(bytes.NewReader(text))
		d.UseNumber()
		if err := d.Decode(&rec); err != nil {
			return nil, err
		}
		for k, v := range rec {
			if n, ok := v.(json.Number); ok {
				if i, err := n.Int64(); err == nil {
					rec[k] = i
				} else if f, err := n.Float64(); err == nil {
					rec[k] = f
				}
			}
		}
		rec["ts"] = toEpoch(rec["ts"])
		return rec, nil
	}
	if text[0] == '#' {
		l.header(string(text))
		return nil, ErrHeader
	}
	if l.fields == nil {
		return nil, errors.New("zeek: TSV record before its #fields header")
	}
	sep := l.sep
	if sep == "" {
		sep = "\t"
	}
	vals := strings.Split(string(text), sep)
	if len(vals) != len(l.fields) {
		return nil, errors.New("zeek: record has " + strconv.Itoa(len(vals)) + " fields, header has " + strconv.Itoa(len(l.fields)))
	}
	rec := map[string]any{}
	for i, f := range l.fields {
		v := vals[i]
		if v == l.unsetValue() || v == l.emptyValue() {
			continue
		}
		rec[f] = v
	}
	rec["ts"] = toEpoch(rec["ts"])
	return rec, nil
}

func (l *Log) unsetValue() string {
	if l.unset == "" {
		return "-"
	}
	return l.unset
}

func (l *Log) emptyValue() string {
	if l.empty == "" {
		return "(empty)"
	}
	return l.empty
}

func (l *Log) header(h string) {
	if v, ok := strings.CutPrefix(h, "#separator "); ok {
		if s, err := strconv.Unquote(`"` + strings.TrimSpace(v) + `"`); err == nil {
			l.sep = s
		}
		return
	}
	sep := l.sep
	if sep == "" {
		sep = "\t"
	}
	parts := strings.Split(h, sep)
	switch parts[0] {
	case "#fields":
		l.fields = parts[1:]
	case "#unset_field":
		if len(parts) > 1 {
			l.unset = parts[1]
		}
	case "#empty_field":
		if len(parts) > 1 {
			l.empty = parts[1]
		}
	case "#path":
		if len(parts) > 1 {
			l.Path = parts[1]
		}
	}
}

func toEpoch(v any) any {
	switch t := v.(type) {
	case float64:
		return t
	case int64:
		return float64(t)
	case string:
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return f
		}
		if at, err := time.Parse(time.RFC3339Nano, t); err == nil {
			return float64(at.UnixNano()) / 1e9
		}
	}
	return v
}

// Time converts a record's ts to a time.
func Time(rec map[string]any) time.Time {
	f, ok := rec["ts"].(float64)
	if !ok {
		return time.Time{}
	}
	sec := int64(f)
	return time.Unix(sec, int64((f-float64(sec))*1e6)*1000).UTC()
}

// Str returns a field as a string.
func Str(rec map[string]any, k string) string {
	switch v := rec[k].(type) {
	case string:
		return v
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

// Int returns a field as an int64 (0 when absent).
func Int(rec map[string]any, k string) int64 {
	switch v := rec[k].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	}
	return 0
}
