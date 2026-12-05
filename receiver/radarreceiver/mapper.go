// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package radarreceiver

import (
	"fmt"
	"math"
	"sort"
	"time"

	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/formats/asterix"
	"github.com/beaglabs/carnyx/internal/feed"
	"github.com/beaglabs/carnyx/internal/rx"
	"github.com/beaglabs/carnyx/internal/track"
)

const (
	domain     = "radar"
	formatName = "asterix"
)

// source is one ASTERIX data source (SAC/SIC): a radar head or a tracker.
type source struct {
	id     string
	tracks *track.Tracker
	geo    map[string]any
	status *asterix.Service

	plots, records, northMarkers int64
	byType                       map[string]int64
	modeS                        map[string]bool
	errors                       int64
}

type mapper struct {
	cfg        Config
	rec        *rx.Recorder
	sources    map[string]*source
	errBudget  int
	suppressed int
	dropped    int64
}

func newMapper(cfg Config) *mapper {
	return &mapper{cfg: cfg, rec: &rx.Recorder{Path: cfg.RecordPath}, sources: map[string]*source{}}
}

func (m *mapper) AddDropped(n int) { m.dropped += int64(n) }

func (m *mapper) source(sac, sic uint8) *source {
	id := asterix.SourceName(sac, sic)
	s := m.sources[id]
	if s == nil {
		s = &source{id: id, tracks: track.New(m.cfg.Tracks), byType: map[string]int64{}, modeS: map[string]bool{}}
		m.sources[id] = s
	}
	return s
}

// at turns an ASTERIX time of day into a time on the UTC day nearest to now.
func at(tod time.Duration, now time.Time) time.Time {
	day := now.UTC().Truncate(24 * time.Hour)
	t := day.Add(tod)
	switch d := t.Sub(now); {
	case d > 12*time.Hour:
		t = t.Add(-24 * time.Hour)
	case d < -12*time.Hour:
		t = t.Add(24 * time.Hour)
	}
	return t
}

func (m *mapper) Chunk(c feed.Chunk) []contract.Event {
	base := m.rec.Append(c.From, c.B)
	blocks, err := asterix.Split(c.B)
	var out []contract.Event
	for _, blk := range blocks {
		for _, r := range blk.Records {
			out = m.record(out, blk.Category, r, c.From, base, c.At)
		}
	}
	if err != nil {
		out = m.decodeError(out, nil, err, c.From, c.At)
	}
	return out
}

func (m *mapper) locate(e *contract.Event, from string, base int64, r asterix.Record) {
	if base >= 0 {
		m.rec.Locate(e, from, base+int64(r.Offset), int64(len(r.Raw)))
	}
}

func (m *mapper) event(s *source, name string, now time.Time) contract.Event {
	return contract.Event{Domain: domain, Name: formatName + "." + name, Format: formatName, SourceID: s.id, ObservedTime: now, Resource: s.geo}
}

func (m *mapper) record(out []contract.Event, cat uint8, r asterix.Record, from string, base int64, now time.Time) []contract.Event {
	switch cat {
	case 34:
		svc, ok := asterix.Cat034(r)
		if !ok {
			return m.decodeError(out, nil, fmt.Errorf("asterix: CAT 034 record without I034/010"), from, now)
		}
		s := m.source(svc.SAC, svc.SIC)
		s.records++
		if svc.Position != nil {
			s.geo = map[string]any{"geo.location.lat": round(svc.Position[0], 6), "geo.location.lon": round(svc.Position[1], 6), "geo.location.alt_m": svc.Position[2]}
		}
		return m.status(out, s, svc, r, from, base, now)
	case 48:
		p, ok := asterix.Cat048(r)
		if !ok {
			return m.decodeError(out, nil, fmt.Errorf("asterix: CAT 048 record without I048/010"), from, now)
		}
		s := m.source(p.SAC, p.SIC)
		s.records++
		s.plots++
		s.byType[asterix.PlotTypeName(p.Type)]++
		if p.ModeS != "" {
			s.modeS[p.ModeS] = true
		}
	case 62:
		t, ok := asterix.Cat062(r)
		if !ok {
			return m.decodeError(out, nil, fmt.Errorf("asterix: CAT 062 record without I062/010 or I062/040"), from, now)
		}
		s := m.source(t.SAC, t.SIC)
		s.records++
		return m.systemTrack(out, s, t, r, from, base, now)
	}
	return out
}

func (m *mapper) status(out []contract.Event, s *source, svc asterix.Service, r asterix.Record, from string, base int64, now time.Time) []contract.Event {
	if svc.MessageType == 1 {
		s.northMarkers++
	}
	prev := s.status
	reason := ""
	switch {
	case svc.MessageType == 4:
		reason = "jamming_strobe"
	case prev == nil:
		reason = "first"
	case svc.NoGo != nil && (prev.NoGo == nil || *svc.NoGo != *prev.NoGo):
		reason = "operational_change"
	case svc.Overload != nil && (prev.Overload == nil || *svc.Overload != *prev.Overload):
		reason = "overload_change"
	case svc.RotationS != nil && prev.RotationS != nil && math.Abs(*svc.RotationS-*prev.RotationS) >= m.cfg.RotationChangeS:
		reason = "rotation_change"
	}
	if svc.MessageType != 4 {
		merged := svc
		if prev != nil {
			if merged.RotationS == nil {
				merged.RotationS = prev.RotationS
			}
			if merged.NoGo == nil {
				merged.NoGo, merged.Overload = prev.NoGo, prev.Overload
			}
		}
		s.status = &merged
	}
	if reason == "" {
		return out
	}
	e := m.event(s, "status", now)
	if svc.HasTime {
		e.SourceTime = at(svc.TimeOfDay, now)
	}
	e.Body = map[string]any{"reason": reason, "message_type": asterix.MessageTypeName(svc.MessageType), "sac": int64(svc.SAC), "sic": int64(svc.SIC)}
	cur := s.status
	if svc.MessageType == 4 {
		cur = &svc
	}
	if cur.RotationS != nil {
		e.Body["rotation_s"] = round(*cur.RotationS, 3)
	}
	if cur.NoGo != nil {
		e.Body["operational"] = !*cur.NoGo
		e.Body["overload"] = *cur.Overload
		if *cur.NoGo || *cur.Overload {
			e.Severity = plog.SeverityNumberWarn
		}
	}
	if svc.SectorDeg != nil {
		e.Body["sector_deg"] = round(*svc.SectorDeg, 2)
	}
	if reason == "jamming_strobe" {
		e.Severity = plog.SeverityNumberWarn
		e.Attributes = map[string]any{"emitter.class": "unknown", "emitter.type": "Radar jammer"}
		if svc.SectorDeg != nil {
			e.Attributes["radar.emitter.bearing_deg"] = round(*svc.SectorDeg, 2)
		}
	}
	if len(svc.Counters) > 0 {
		c := map[string]any{}
		for k, v := range svc.Counters {
			c[k] = v
		}
		e.Body["counters"] = c
	}
	m.locate(&e, from, base, r)
	return append(out, e)
}

func trackID(s *source, n uint16) string { return fmt.Sprintf("asterix:%s:cat062:trk%d", s.id, n) }

func (m *mapper) systemTrack(out []contract.Event, s *source, t asterix.Track, r asterix.Record, from string, base int64, now time.Time) []contract.Event {
	id := trackID(s, t.Number)
	var when time.Time
	if t.HasTime {
		when = at(t.TimeOfDay, now)
	}
	seen := when
	if seen.IsZero() {
		seen = now
	}
	if t.Ended {
		st := s.tracks.End(id)
		if st == nil {
			return out
		}
		return append(out, m.trackEnd(s, st, "track_service_end", when, now, from, base, r))
	}
	kind, st, changed := s.tracks.Update(id, seen, track.Kinematics{Lat: t.Lat, Lon: t.Lon, AltitudeFt: t.AltitudeFt(), SpeedKt: t.SpeedKt, HeadingDeg: t.HeadingDeg})
	if st == nil {
		return out
	}
	info := func(k, v string) {
		if v != "" {
			st.Info[k] = v
		}
	}
	info("mode_3a", t.Mode3A)
	info("callsign", t.Callsign)
	info("mode_s", t.ModeS)
	if kind == track.None {
		return out
	}
	name := "track_start"
	if kind == track.Change {
		name = "track_change"
	}
	e := m.event(s, name, now)
	e.SourceTime = when
	e.Attributes = attrs(s, st)
	e.Body = st.Now.Fields(map[string]any{"category": int64(62), "track_number": int64(t.Number), "coasting": t.Coasting, "monosensor": t.Monosensor})
	for k, v := range st.Info {
		e.Body[k] = v
	}
	if t.ClimbFpm != nil {
		e.Body["climb_fpm"] = *t.ClimbFpm
	}
	if len(changed) > 0 {
		e.Body["changed"] = toAny(changed)
	}
	m.locate(&e, from, base, r)
	return append(out, e)
}

func (m *mapper) trackEnd(s *source, st *track.State, reason string, when, now time.Time, from string, base int64, r asterix.Record) contract.Event {
	e := m.event(s, "track_end", now)
	e.SourceTime = when
	if when.IsZero() {
		e.SourceTime = st.Last
	}
	e.Attributes = attrs(s, st)
	e.Body = st.Now.Fields(map[string]any{
		"reason": reason, "updates": st.Updates,
		"first_seen_unix_nano": st.First.UnixNano(), "last_seen_unix_nano": st.Last.UnixNano(),
		"duration_s": st.Last.Sub(st.First).Seconds(),
	})
	for k, v := range st.Info {
		e.Body[k] = v
	}
	if r.Raw != nil {
		m.locate(&e, from, base, r)
	}
	return e
}

// attrs: a track with a Mode S address is that aircraft (icao:…), the same
// emitter ADS-B reports; otherwise the emitter is the track itself.
func attrs(s *source, st *track.State) map[string]any {
	a := map[string]any{"track.id": st.ID, "track.source": "asterix:" + s.id, "emitter.id": st.ID, "emitter.class": "unknown"}
	if v, _ := st.Info["mode_s"].(string); v != "" {
		a["emitter.id"] = "icao:" + v
	}
	if v, _ := st.Info["mode_3a"].(string); v != "" {
		a["radar.emitter.mode_3a"] = v
		a["emitter.class"] = "aircraft"
	}
	if v, _ := st.Info["callsign"].(string); v != "" {
		a["radar.emitter.callsign"] = v
		a["emitter.class"] = "aircraft"
	}
	if _, ok := st.Info["mode_s"]; ok {
		a["emitter.class"] = "aircraft"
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

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

func (m *mapper) decodeError(out []contract.Event, s *source, err error, from string, now time.Time) []contract.Event {
	if s != nil {
		s.errors++
	}
	if m.errBudget >= m.cfg.DecodeErrorLimit {
		m.suppressed++
		return out
	}
	m.errBudget++
	return append(out, contract.Event{Domain: domain, Name: formatName + ".decode_error", Format: formatName, SourceID: "unidentified",
		ObservedTime: now, Severity: plog.SeverityNumberWarn, Body: map[string]any{"error": err.Error(), "sender": from}})
}

// Tick ends silent tracks and emits each data source's plot summary.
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
			out = append(out, m.trackEnd(s, st, "timeout", time.Time{}, now, "", -1, asterix.Record{}))
		}
		if s.records == 0 {
			continue
		}
		byType := map[string]any{}
		for k, v := range s.byType {
			byType[k] = v
		}
		e := m.event(s, "plot_summary", now)
		e.Body = map[string]any{"records": s.records, "plots": s.plots, "by_type": byType, "mode_s_addresses": int64(len(s.modeS)),
			"north_markers": s.northMarkers, "live_tracks": int64(s.tracks.Len()), "tracks_refused": s.tracks.Dropped}
		if m.dropped > 0 {
			e.Body["dropped_events"] = m.dropped
			m.dropped = 0
		}
		out = append(out, e)
		s.plots, s.records, s.northMarkers, s.tracks.Dropped = 0, 0, 0, 0
		s.byType, s.modeS = map[string]int64{}, map[string]bool{}
	}
	if m.suppressed > 0 {
		out = append(out, contract.Event{Domain: domain, Name: formatName + ".decode_error", Format: formatName, SourceID: "unidentified",
			ObservedTime: now, Severity: plog.SeverityNumberWarn,
			Body: map[string]any{"error": "decode errors rate limited", "suppressed": int64(m.suppressed)}})
	}
	m.errBudget, m.suppressed = 0, 0
	return out
}
