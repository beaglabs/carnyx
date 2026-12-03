// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package acousticreceiver

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/formats/bwf"
	"github.com/beaglabs/carnyx/formats/raven"
	"github.com/beaglabs/carnyx/internal/feed"
)

const (
	domain    = "acoustic"
	fmtBWF    = "bwf"
	fmtRaven  = "raven"
	maxSeen   = 1_000_000
	labelCols = "Annotation,Label,Class,Species,Tags"
)

// defaultLabels maps label words to emitter classes.
var defaultLabels = map[string]string{
	"ship": "vessel", "vessel": "vessel", "boat": "vessel", "cargo": "vessel", "tanker": "vessel", "tug": "vessel",
	"propeller": "vessel", "prop": "vessel", "cavitation": "vessel", "outboard": "vessel", "submarine": "vessel", "sub": "vessel",
	"aircraft": "aircraft", "plane": "aircraft", "jet": "aircraft", "helicopter": "aircraft", "rotor": "aircraft",
	"drone": "uas", "uas": "uas", "uav": "uas", "quadcopter": "uas",
	"vehicle": "vehicle", "truck": "vehicle", "car": "vehicle", "engine": "vehicle", "tracked": "vehicle",
	"footstep": "person", "footsteps": "person", "voice": "person", "person": "person", "speech": "person",
	"sonar": "radar", "pinger": "navigation", "beacon": "navigation",
}

type recording struct {
	size      int64
	changedAt time.Time
	reported  bool
	failed    bool
}

type mapper struct {
	cfg        Config
	labels     map[string]string
	recordings map[string]*recording
	tables     map[string]int64           // table → size last read
	seen       map[string]map[string]bool // table → selection keys already reported
	headers    map[string]bwf.Header      // sound file → header, for detections
	errBudget  int
	suppressed int
	dropped    int64
}

func newMapper(cfg Config) *mapper {
	labels := map[string]string{}
	for k, v := range defaultLabels {
		labels[k] = v
	}
	for k, v := range cfg.Labels {
		labels[strings.ToLower(k)] = v
	}
	return &mapper{cfg: cfg, labels: labels, recordings: map[string]*recording{}, tables: map[string]int64{},
		seen: map[string]map[string]bool{}, headers: map[string]bwf.Header{}}
}

func (m *mapper) AddDropped(n int) { m.dropped += int64(n) }

func (m *mapper) sourceID(path string) string {
	if m.cfg.SensorID != "" {
		return m.cfg.SensorID
	}
	return filepath.Dir(path)
}

func (m *mapper) event(format, source, name string, now time.Time) contract.Event {
	return contract.Event{Domain: domain, Name: format + "." + name, Format: format, SourceID: source, ObservedTime: now}
}

func (m *mapper) Chunk(c feed.Chunk) []contract.Event {
	switch {
	case strings.HasPrefix(c.From, "wav://"):
		path := strings.TrimPrefix(c.From, "wav://")
		if c.Offset < 0 {
			delete(m.recordings, path)
			delete(m.headers, path)
			return nil
		}
		r := m.recordings[path]
		if r == nil || r.size != c.Offset {
			if r != nil && r.reported {
				delete(m.headers, path) // rewritten after it was reported: report it again
			}
			m.recordings[path] = &recording{size: c.Offset, changedAt: c.At}
			return nil
		}
		return m.settle(path, r, c.At)
	case strings.HasPrefix(c.From, "raven://"):
		path := strings.TrimPrefix(c.From, "raven://")
		if c.Offset < 0 {
			delete(m.tables, path)
			delete(m.seen, path)
			return nil
		}
		if m.tables[path] == c.Offset {
			return nil
		}
		m.tables[path] = c.Offset
		return m.table(path, c.At)
	}
	return nil
}

// settle reports a recording once it has kept its size for Settle and its
// RIFF header says it is complete.
func (m *mapper) settle(path string, r *recording, now time.Time) []contract.Event {
	if r.reported || r.failed || now.Sub(r.changedAt) < m.cfg.Settle {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	h, err := bwf.Read(f)
	if err != nil {
		r.failed = true
		return m.decodeError(nil, fmtBWF, m.sourceID(path), fmt.Errorf("%s: %w", path, err), now)
	}
	if !h.Complete(r.size) {
		return nil // still being written; a recorder patches the sizes when it closes
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return nil
	}
	r.reported = true
	m.headers[path] = h
	e := m.event(fmtBWF, m.sourceID(path), "recording", now)
	e.FormatVersion = "1"
	if h.HasBext {
		e.FormatVersion = "bwf"
	}
	e.SourceTime = h.Origination
	e.ArtifactID = path
	e.ArtifactSHA256 = hex.EncodeToString(sum.Sum(nil))
	e.Locator = &contract.Locator{Kind: contract.SampleRange, Fields: map[string]any{"sample_start": int64(0), "sample_count": h.Samples()}}
	e.Body = map[string]any{
		"file": filepath.Base(path), "sample_rate": int64(h.SampleRate), "channels": int64(h.Channels), "bits_per_sample": int64(h.BitsPerSample),
		"sample_format": h.FormatName(), "samples": h.Samples(), "duration_s": round(float64(h.Samples())/float64(max(h.SampleRate, 1)), 3), "file_bytes": r.size,
	}
	put := func(k, v string) {
		if v != "" {
			e.Body[k] = v
		}
	}
	put("description", h.Description)
	put("originator", h.Originator)
	put("originator_reference", h.OriginatorRef)
	put("location_name", h.LocationName)
	put("coding_history", h.CodingHistory)
	if h.Lat != nil {
		e.Resource = map[string]any{"geo.location.lat": *h.Lat, "geo.location.lon": *h.Lon}
	}
	return []contract.Event{e}
}

func (m *mapper) soundFile(table string, s raven.Selection) string {
	switch {
	case s.BeginFile != "" && filepath.IsAbs(s.BeginFile):
		return s.BeginFile
	case s.BeginFile != "":
		return filepath.Join(filepath.Dir(table), s.BeginFile)
	}
	// "H1.Table.1.selections.txt" → "H1.wav"
	base := filepath.Base(table)
	if i := strings.Index(base, ".Table."); i > 0 {
		base = base[:i]
	} else {
		base = strings.TrimSuffix(base, filepath.Ext(base))
	}
	return filepath.Join(filepath.Dir(table), base+".wav")
}

func (m *mapper) header(path string) (bwf.Header, bool) {
	if h, ok := m.headers[path]; ok {
		return h, true
	}
	f, err := os.Open(path)
	if err != nil {
		return bwf.Header{}, false
	}
	defer f.Close()
	h, err := bwf.Read(f)
	if err != nil {
		return bwf.Header{}, false
	}
	m.headers[path] = h
	return h, true
}

func (m *mapper) labelOf(s raven.Selection) string {
	if m.cfg.LabelColumn != "" {
		return s.Fields[m.cfg.LabelColumn]
	}
	for _, c := range strings.Split(labelCols, ",") {
		if v := s.Fields[c]; v != "" {
			return v
		}
	}
	return ""
}

// classify finds the first label word (in label order) with a class.
func (m *mapper) classify(label string) string {
	words := strings.FieldsFunc(strings.ToLower(label), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	for _, w := range words {
		if c, ok := m.labels[w]; ok {
			return c
		}
	}
	return "unknown"
}

func (m *mapper) table(path string, now time.Time) []contract.Event {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	src := m.sourceID(path)
	sels, err := raven.Parse(string(b))
	var out []contract.Event
	if err != nil {
		out = m.decodeError(out, fmtRaven, src, fmt.Errorf("%s: %w", path, err), now)
	}
	seen := m.seen[path]
	if seen == nil {
		seen = map[string]bool{}
		m.seen[path] = seen
	}
	for _, s := range sels {
		sum := sha256.Sum256([]byte(s.Raw))
		key := strconv.FormatInt(s.Number, 10) + "|" + hex.EncodeToString(sum[:8])
		if seen[key] {
			continue
		}
		if len(seen) >= maxSeen {
			clear(seen)
		}
		seen[key] = true
		out = append(out, m.detection(path, src, s, now))
	}
	return out
}

func (m *mapper) detection(table, src string, s raven.Selection, now time.Time) contract.Event {
	e := m.event(fmtRaven, src, "detection", now)
	label := m.labelOf(s)
	class := m.classify(label)
	e.Attributes = map[string]any{"emitter.class": class}
	if label != "" {
		e.Attributes["emitter.type"] = label
	}
	if m.cfg.EmitterIDColumn != "" {
		if v := s.Fields[m.cfg.EmitterIDColumn]; v != "" {
			e.Attributes["emitter.id"] = "acoustic:" + v
			e.Attributes["track.id"], e.Attributes["track.source"] = "acoustic:"+v, "raven"
		}
	}
	for col, attr := range map[string]string{"Blade Rate (Hz)": "acoustic.emitter.blade_rate_hz", "Peak Freq (Hz)": "acoustic.emitter.peak_freq_hz"} {
		if v, err := strconv.ParseFloat(s.Fields[col], 64); err == nil {
			e.Attributes[attr] = v
		}
	}
	for _, col := range []string{"Confidence", "Score"} {
		if v, err := strconv.ParseFloat(s.Fields[col], 64); err == nil && v >= 0 && v <= 1 {
			e.Attributes["emitter.confidence"] = v
			break
		}
	}
	fields := map[string]any{}
	for k, v := range s.Fields {
		fields[k] = v
	}
	e.Body = map[string]any{"table": filepath.Base(table), "selection": s.Number, "view": s.View, "channel": s.Channel,
		"begin_s": s.BeginS, "end_s": s.EndS, "duration_s": round(s.EndS-s.BeginS, 6), "label": label, "fields": fields}
	if s.LowHz != nil {
		e.Body["low_hz"] = *s.LowHz
	}
	if s.HighHz != nil {
		e.Body["high_hz"] = *s.HighHz
	}
	sound := m.soundFile(table, s)
	e.Body["sound_file"] = filepath.Base(sound)
	if h, ok := m.header(sound); ok && h.SampleRate > 0 {
		begin := s.BeginS
		if s.HasFileOffset {
			begin = s.FileOffS // the selection's offset within its own file
		}
		rate := float64(h.SampleRate)
		e.ArtifactID = sound
		e.Locator = &contract.Locator{Kind: contract.SampleRange, Fields: map[string]any{
			"sample_start": int64(math.Round(begin * rate)), "sample_count": int64(math.Round((s.EndS - s.BeginS) * rate)), "channel": s.Channel - 1,
		}}
		if !h.Origination.IsZero() {
			e.SourceTime = h.Origination.Add(time.Duration(begin * float64(time.Second)))
		}
		if h.Lat != nil {
			e.Resource = map[string]any{"geo.location.lat": *h.Lat, "geo.location.lon": *h.Lon}
		}
	}
	return e
}

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

func (m *mapper) decodeError(out []contract.Event, format, source string, err error, now time.Time) []contract.Event {
	if m.errBudget >= m.cfg.DecodeErrorLimit {
		m.suppressed++
		return out
	}
	m.errBudget++
	e := m.event(format, source, "decode_error", now)
	e.Severity = plog.SeverityNumberWarn
	e.Body = map[string]any{"error": err.Error()}
	return append(out, e)
}

// Tick settles recordings that stopped changing and resets the error budget.
func (m *mapper) Tick(now time.Time) []contract.Event {
	var out []contract.Event
	paths := make([]string, 0, len(m.recordings))
	for p := range m.recordings {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		out = append(out, m.settle(p, m.recordings[p], now)...)
	}
	if m.suppressed > 0 {
		out = append(out, contract.Event{Domain: domain, Name: fmtBWF + ".decode_error", Format: fmtBWF, SourceID: "unidentified",
			ObservedTime: now, Severity: plog.SeverityNumberWarn,
			Body: map[string]any{"error": "decode errors rate limited", "suppressed": int64(m.suppressed)}})
	}
	m.errBudget, m.suppressed = 0, 0
	return out
}
