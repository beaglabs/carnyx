// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package aisreceiver

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/formats/ais"
	"github.com/beaglabs/carnyx/internal/feed"
	"github.com/beaglabs/carnyx/internal/rx"
	"github.com/beaglabs/carnyx/internal/track"
)

const (
	domain     = "ais"
	formatName = "aivdm"
)

type source struct {
	id         string
	asm        *ais.Assembler
	tracks     *track.Tracker
	static     map[string]string // mmsi → last static fingerprint
	pendingOff int64
	pendingLen int64
	messages   int64
	byType     map[string]int64
	errors     int64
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
	return &mapper{cfg: cfg, lines: feed.NewLines(4096), rec: &rx.Recorder{Path: cfg.RecordPath}, sources: map[string]*source{}}
}

func (m *mapper) AddDropped(n int) { m.dropped += int64(n) }

func (m *mapper) source(from string) *source {
	id := from
	if m.cfg.SourceID != "" {
		id = m.cfg.SourceID
	}
	s := m.sources[id]
	if s == nil {
		s = &source{id: id, asm: ais.NewAssembler(), tracks: track.New(m.cfg.Tracks), static: map[string]string{}, byType: map[string]int64{}, pendingOff: -1}
		m.sources[id] = s
	}
	return s
}

func (m *mapper) Chunk(c feed.Chunk) []contract.Event {
	s := m.source(c.From)
	off := m.rec.Append(s.id, c.B)
	if off >= 0 {
		c.Offset = off
	} else {
		c.Offset = -1
	}
	var out []contract.Event
	for _, ln := range m.lines.Add(c) {
		out = m.line(out, s, ln, c.At)
	}
	return out
}

func (m *mapper) line(out []contract.Event, s *source, ln feed.Line, now time.Time) []contract.Event {
	snt, err := s.asm.Add(string(ln.Text))
	if err != nil {
		s.pendingOff = -1
		return m.decodeError(out, s, err, now)
	}
	if s.pendingOff < 0 {
		s.pendingOff, s.pendingLen = ln.Offset, 0
	}
	s.pendingLen += ln.Len
	if !snt.Complete {
		return out
	}
	off, n := s.pendingOff, s.pendingLen
	s.pendingOff = -1
	msg, err := ais.Decode(snt.Payload, snt.Fill)
	if err != nil {
		return m.decodeError(out, s, err, now)
	}
	s.messages++
	s.byType[strconv.Itoa(msg.Type)]++
	id := fmt.Sprintf("mmsi:%09d", msg.MMSI)
	at := snt.Time
	seen := at
	if seen.IsZero() {
		seen = now
	}
	switch msg.Type {
	case 1, 2, 3, 18:
		kind, st, changed := s.tracks.Update(id, seen, track.Kinematics{Lat: msg.Lat, Lon: msg.Lon, SpeedKt: msg.SOGKt, HeadingDeg: heading(msg)})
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
		e.Body = st.Now.Fields(map[string]any{"mmsi": int64(msg.MMSI), "message_type": int64(msg.Type), "channel": snt.Channel})
		if msg.COGDeg != nil {
			e.Body["course_deg"] = *msg.COGDeg
		}
		if msg.NavStatus != nil {
			e.Body["nav_status"] = navStatus(*msg.NavStatus)
		}
		if len(changed) > 0 {
			e.Body["changed"] = toAny(changed)
		}
		m.rec.Locate(&e, s.id, off, n)
		return append(out, e)
	case 5, 24:
		st, _, ok := s.tracks.Touch(id, seen)
		if !ok {
			return out
		}
		mergeStatic(st, msg)
		fp := fmt.Sprint(st.Info["name"], "|", st.Info["callsign"], "|", st.Info["ship_type"], "|", st.Info["destination"], "|", st.Info["imo"])
		if s.static[id] == fp {
			return out
		}
		s.static[id] = fp
		e := m.event(s, "static", now)
		e.SourceTime = at
		e.Attributes = attrs(id, st)
		e.Body = map[string]any{"mmsi": int64(msg.MMSI), "message_type": int64(msg.Type)}
		for k, v := range st.Info {
			e.Body[k] = v
		}
		m.rec.Locate(&e, s.id, off, n)
		return append(out, e)
	}
	return out
}

func heading(msg ais.Message) *float64 {
	if msg.Heading != nil {
		return msg.Heading
	}
	return msg.COGDeg
}

func mergeStatic(st *track.State, msg ais.Message) {
	set := func(k string, v any, ok bool) {
		if ok {
			st.Info[k] = v
		}
	}
	set("name", msg.Name, msg.Name != "")
	set("callsign", msg.Callsign, msg.Callsign != "")
	set("ship_type", int64(msg.ShipType), msg.ShipType != 0)
	set("ship_type_name", ais.ShipTypeName(msg.ShipType), ais.ShipTypeName(msg.ShipType) != "")
	set("imo", int64(msg.IMO), msg.IMO != 0)
	set("destination", msg.Dest, msg.Dest != "")
	set("draught_m", msg.DraughtM, msg.DraughtM != 0)
	set("length_m", int64(msg.LengthM), msg.LengthM != 0)
	set("beam_m", int64(msg.BeamM), msg.BeamM != 0)
}

// emitterClass reads the MMSI's form (ITU-R M.585): 111MIDxxx is a SAR
// aircraft, 99MIDxxxx an aid to navigation, 970–974 a beacon.
func emitterClass(id string) string {
	n := strings.TrimPrefix(id, "mmsi:")
	switch {
	case strings.HasPrefix(n, "111"):
		return "aircraft"
	case strings.HasPrefix(n, "99"), strings.HasPrefix(n, "97"):
		return "navigation"
	}
	return "vessel"
}

func attrs(id string, st *track.State) map[string]any {
	a := map[string]any{"emitter.id": id, "emitter.class": emitterClass(id), "track.id": id, "track.source": "ais"}
	if v, ok := st.Info["ship_type_name"].(string); ok {
		a["emitter.type"] = v
	}
	if v, ok := st.Info["ship_type"].(int64); ok {
		a["ais.emitter.ship_type"] = v
	}
	if v, ok := st.Info["name"].(string); ok {
		a["ais.emitter.name"] = v
	}
	if v, ok := st.Info["callsign"].(string); ok {
		a["ais.emitter.callsign"] = v
	}
	st.Now.Geo(a)
	return a
}

var navStatuses = []string{"under_way_using_engine", "at_anchor", "not_under_command", "restricted_manoeuvrability", "constrained_by_draught", "moored", "aground", "engaged_in_fishing", "under_way_sailing", "reserved_9", "reserved_10", "power_driven_towing_astern", "power_driven_pushing_ahead", "reserved_13", "ais_sart_active", "not_defined"}

func navStatus(n int) string {
	if n >= 0 && n < len(navStatuses) {
		return navStatuses[n]
	}
	return strconv.Itoa(n)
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
			delete(s.static, st.ID)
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
