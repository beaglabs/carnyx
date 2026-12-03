// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package adsbreceiver

import (
	"errors"
	"sort"
	"strconv"
	"time"

	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/formats/sbs"
	"github.com/beaglabs/carnyx/internal/feed"
	"github.com/beaglabs/carnyx/internal/rx"
	"github.com/beaglabs/carnyx/internal/track"
)

const (
	domain     = "adsb"
	formatName = "sbs1"
)

type source struct {
	id       string
	tracks   *track.Tracker
	ident    map[string]string // icao → last callsign|squawk
	messages int64
	byType   map[string]int64
	errors   int64
}

type mapper struct {
	cfg        Config
	lines      *feed.Lines
	rec        *rx.Recorder
	sources    map[string]*source
	errBudget  int
	suppressed int
	dropped    int64
}

func newMapper(cfg Config) *mapper {
	return &mapper{cfg: cfg, lines: feed.NewLines(1024), rec: &rx.Recorder{Path: cfg.RecordPath}, sources: map[string]*source{}}
}

func (m *mapper) AddDropped(n int) { m.dropped += int64(n) }

func (m *mapper) source(from string) *source {
	id := from
	if m.cfg.SourceID != "" {
		id = m.cfg.SourceID
	}
	s := m.sources[id]
	if s == nil {
		s = &source{id: id, tracks: track.New(m.cfg.Tracks), ident: map[string]string{}, byType: map[string]int64{}}
		m.sources[id] = s
	}
	return s
}

func (m *mapper) Chunk(c feed.Chunk) []contract.Event {
	s := m.source(c.From)
	c.Offset = m.rec.Append(s.id, c.B)
	var out []contract.Event
	for _, ln := range m.lines.Add(c) {
		out = m.line(out, s, ln, c.At)
	}
	return out
}

func (m *mapper) line(out []contract.Event, s *source, ln feed.Line, now time.Time) []contract.Event {
	msg, err := sbs.Parse(string(ln.Text))
	if errors.Is(err, sbs.ErrNotMessage) {
		return out
	}
	if err != nil {
		return m.decodeError(out, s, err, now)
	}
	s.messages++
	s.byType[strconv.Itoa(msg.Type)]++
	id := "icao:" + msg.ICAO
	at := msg.Generated
	seen := at
	if seen.IsZero() {
		seen = now
	}
	switch msg.Type {
	case 1, 5, 6:
		st, _, ok := s.tracks.Touch(id, seen)
		if !ok {
			return out
		}
		if msg.Callsign != "" {
			st.Info["callsign"] = msg.Callsign
		}
		if msg.Squawk != "" {
			st.Info["squawk"] = msg.Squawk
		}
		if msg.AltFt != nil {
			alt := *msg.AltFt
			st.Now.AltitudeFt = &alt
		}
		// Identification is reported when the callsign changes, when a known
		// squawk changes, or on an emergency squawk; a squawk arriving after
		// the callsign is only carried along.
		prev, seenBefore := s.ident[id]
		callsign, squawk := str(st.Info["callsign"]), str(st.Info["squawk"])
		prevCall, prevSquawk, _ := cut(prev)
		emergency := sbs.EmergencySquawk(squawk) != "" || msg.Emergency
		s.ident[id] = callsign + "|" + squawk
		switch {
		case callsign == "" && !emergency:
			return out
		case !seenBefore || callsign != prevCall:
		case squawk != prevSquawk && (prevSquawk != "" || emergency):
		default:
			return out
		}
		e := m.event(s, "identification", now)
		e.SourceTime = at
		e.Attributes = attrs(id, st)
		e.Body = map[string]any{"icao": msg.ICAO, "transmission_type": int64(msg.Type)}
		for k, v := range st.Info {
			e.Body[k] = v
		}
		if em := sbs.EmergencySquawk(str(st.Info["squawk"])); em != "" || msg.Emergency {
			e.Severity = plog.SeverityNumberWarn
			e.Body["emergency"] = em
		}
		m.rec.Locate(&e, s.id, ln.Offset, ln.Len)
		return append(out, e)
	case 2, 3, 4:
		kind, st, changed := s.tracks.Update(id, seen, track.Kinematics{Lat: msg.Lat, Lon: msg.Lon, AltitudeFt: msg.AltFt, SpeedKt: msg.SpeedKt, HeadingDeg: msg.TrackDeg})
		if msg.VRateFpm != nil && st != nil {
			st.Info["vertical_rate_fpm"] = *msg.VRateFpm
		}
		if st == nil || kind == track.None {
			return out
		}
		name := "track_start"
		if kind == track.Change {
			name = "track_change"
		}
		e := m.event(s, name, now)
		e.SourceTime = at
		e.Attributes = attrs(id, st)
		e.Body = st.Now.Fields(map[string]any{"icao": msg.ICAO, "transmission_type": int64(msg.Type), "on_ground": msg.OnGround})
		if v, ok := st.Info["vertical_rate_fpm"]; ok {
			e.Body["vertical_rate_fpm"] = v
		}
		if len(changed) > 0 {
			e.Body["changed"] = toAny(changed)
		}
		m.rec.Locate(&e, s.id, ln.Offset, ln.Len)
		return append(out, e)
	}
	return out
}

func cut(s string) (string, string, bool) {
	for i := range len(s) {
		if s[i] == '|' {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}

func str(v any) string { s, _ := v.(string); return s }

func attrs(id string, st *track.State) map[string]any {
	a := map[string]any{"emitter.id": id, "emitter.class": "aircraft", "track.id": id, "track.source": "adsb"}
	if v := str(st.Info["callsign"]); v != "" {
		a["adsb.emitter.callsign"] = v
	}
	if v := str(st.Info["squawk"]); v != "" {
		a["adsb.emitter.squawk"] = v
	}
	st.Now.Geo(a)
	return a
}

func toAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func (m *mapper) event(s *source, name string, now time.Time) contract.Event {
	return contract.Event{Domain: domain, Name: formatName + "." + name, Format: formatName, SourceID: s.id, ObservedTime: now}
}

func (m *mapper) decodeError(out []contract.Event, s *source, err error, now time.Time) []contract.Event {
	s.errors++
	if m.errBudget >= m.cfg.DecodeErrorLimit {
		m.suppressed++
		return out
	}
	m.errBudget++
	e := m.event(s, "decode_error", now)
	e.Severity = plog.SeverityNumberWarn
	e.Body = map[string]any{"error": err.Error()}
	return append(out, e)
}

// Tick ends silent tracks and emits each source's summary.
func (m *mapper) Tick(now time.Time) []contract.Event {
	var out []contract.Event
	ids := make([]string, 0, len(m.sources))
	for id := range m.sources {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		s := m.sources[id]
		for _, st := range s.tracks.Expire(now) {
			delete(s.ident, st.ID)
			e := m.event(s, "track_end", now)
			e.SourceTime = st.Last
			e.Attributes = attrs(st.ID, st)
			e.Body = st.Now.Fields(map[string]any{
				"reason": "timeout", "updates": st.Updates,
				"first_seen_unix_nano": st.First.UnixNano(), "last_seen_unix_nano": st.Last.UnixNano(),
				"duration_s": st.Last.Sub(st.First).Seconds(),
			})
			out = append(out, e)
		}
		if s.messages == 0 && s.errors == 0 && s.tracks.Len() == 0 {
			continue
		}
		byType := map[string]any{}
		for k, v := range s.byType {
			byType[k] = v
		}
		e := m.event(s, "summary", now)
		e.Body = map[string]any{"messages": s.messages, "by_type": byType, "live_tracks": int64(s.tracks.Len()), "decode_errors": s.errors, "tracks_refused": s.tracks.Dropped}
		if m.dropped > 0 {
			e.Body["dropped_events"] = m.dropped
			m.dropped = 0
		}
		out = append(out, e)
		s.messages, s.errors, s.byType, s.tracks.Dropped = 0, 0, map[string]int64{}, 0
	}
	if m.suppressed > 0 {
		out = append(out, contract.Event{Domain: domain, Name: formatName + ".decode_error", Format: formatName, SourceID: "unidentified",
			ObservedTime: now, Severity: plog.SeverityNumberWarn,
			Body: map[string]any{"error": "decode errors rate limited", "suppressed": int64(m.suppressed)}})
	}
	m.errBudget, m.suppressed = 0, 0
	return out
}
