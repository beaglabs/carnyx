// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package vita49receiver

import (
	"fmt"
	"reflect"
	"sort"
	"time"

	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/formats/vita49"
)

const (
	formatName   = "vita49"
	unidentified = "unidentified"
	overflowID   = "overflow"
)

type mapperConfig struct {
	SummaryInterval  time.Duration
	StreamTimeout    time.Duration
	DecodeErrorLimit int // per Tick period
	MaxStreams       int // streams tracked at once; packets of further streams are only counted
	Artifact         ArtifactConfig
}

type countState struct {
	last uint8
	have bool
}

type streamState struct {
	id       string
	sender   string
	lastSeen time.Time
	is49_2   bool
	counts   [2]countState // [0] data, [1] context
	context  map[string]any
	// geo is the sensor position from the stream's formatted GPS, as
	// geo.location.* resource attributes.
	geo map[string]any

	// Accumulated since the last summary.
	packets, bytes, dataPackets, contextPackets, gaps int64
	firstTS, lastTS                                   time.Time
}

// mapper turns VITA 49 datagrams into contract events. It is not safe for
// concurrent use; the receiver serializes calls.
type mapper struct {
	cfg        mapperConfig
	streams    map[string]*streamState
	artifacts  *artifacts
	errors     int
	suppressed int
	dropped    int64

	// Packets from streams beyond MaxStreams, since the last Tick.
	overflowPackets, overflowBytes int64
}

func newMapper(cfg mapperConfig) *mapper {
	return &mapper{cfg: cfg, streams: map[string]*streamState{}, artifacts: newArtifacts(cfg.Artifact)}
}

// AddDropped records events the receiver failed to deliver; they are
// reported on the next stream summary.
func (m *mapper) AddDropped(n int) { m.dropped += int64(n) }

// Datagram processes one UDP datagram observed at now.
func (m *mapper) Datagram(b []byte, from string, now time.Time) []contract.Event {
	var out []contract.Event
	pkts, splitErr := vita49.Split(b)
	for _, raw := range pkts {
		p, err := vita49.Decode(raw)
		if err != nil {
			out = m.decodeError(out, err, from, len(b), now)
			continue
		}
		out = m.packet(out, p, len(raw), from, now)
	}
	if splitErr != nil {
		out = m.decodeError(out, splitErr, from, len(b), now)
	}
	return out
}

func streamKey(p vita49.Packet, from string) (key, id string) {
	if !p.HasStreamID {
		return unidentified + "|" + from, unidentified
	}
	id = fmt.Sprintf("0x%08x", p.StreamID)
	return id, id
}

func (m *mapper) packet(out []contract.Event, p vita49.Packet, size int, from string, now time.Time) []contract.Event {
	key, id := streamKey(p, from)
	s := m.streams[key]
	if s == nil {
		if len(m.streams) >= m.cfg.MaxStreams {
			m.overflowPackets++
			m.overflowBytes += int64(size)
			return out
		}
		s = &streamState{id: id}
		m.streams[key] = s
	}
	s.sender = from
	s.lastSeen = now
	s.is49_2 = s.is49_2 || p.Header.Is49_2()
	s.packets++
	s.bytes += int64(size)

	kind := 0
	if p.Header.IsContext() {
		kind = 1
		s.contextPackets++
	} else if p.Header.IsData() {
		s.dataPackets++
	}
	c := &s.counts[kind]
	if c.have {
		s.gaps += int64((p.Header.Count - (c.last + 1)) & 0xF)
	}
	c.last, c.have = p.Header.Count, true

	ts, hasTS := p.Time()
	if hasTS {
		if s.firstTS.IsZero() {
			s.firstTS = ts
		}
		s.lastTS = ts
	}

	// Only IF context packets use the CIF layout. Extension context payloads
	// are vendor-defined: they are counted but never interpreted.
	if p.Header.Type != vita49.IFContext {
		return out
	}
	ctx, err := vita49.DecodeContext(p)
	if err != nil {
		return m.decodeError(out, err, from, size, now)
	}
	changed := diff(s.context, ctx.Fields)
	first := s.context == nil
	s.context = ctx.Fields
	if g := gpsGeo(ctx.Fields); g != nil {
		s.geo = g
	}
	if !first && len(changed) == 0 && !ctx.ChangeIndicator {
		return out
	}
	present := make([]any, len(ctx.Present))
	for i, n := range ctx.Present {
		present[i] = n
	}
	e := m.event(s, "vita49.context_change", now)
	e.Body = map[string]any{
		"stream_id":            id,
		"sender":               from,
		"packet_type":          int64(p.Header.Type),
		"tsi":                  int64(p.Header.TSI),
		"tsf":                  int64(p.Header.TSF),
		"integer_timestamp":    int64(p.IntegerTS),
		"fractional_timestamp": int64(p.FractionalTS),
		"change_indicator":     ctx.ChangeIndicator,
		"fields":               ctx.Fields,
		"changed":              changed,
		"present":              present,
		"cif_extensions":       ctx.HasCIFExtensions,
	}
	if hasTS {
		e.SourceTime = ts
		m.artifacts.locate(&e, id, ts, ts, false)
	}
	return append(out, e)
}

// diff returns the sorted names of fields that differ between a and b,
// including fields present in only one of them.
func diff(a, b map[string]any) []any {
	var names []string
	for k, v := range b {
		if av, ok := a[k]; !ok || !reflect.DeepEqual(av, v) {
			names = append(names, k)
		}
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	out := make([]any, len(names))
	for i, n := range names {
		out[i] = n
	}
	return out
}

func (m *mapper) event(s *streamState, name string, now time.Time) contract.Event {
	v := "49.0"
	if s.is49_2 {
		v = "49.2"
	}
	return contract.Event{Name: name, Format: formatName, FormatVersion: v, SourceID: s.id, ObservedTime: now, Resource: s.geo}
}

// gpsGeo maps formatted GPS fields to the sensor's geo.location.* resource
// attributes, or nil when the packet carries no position.
func gpsGeo(f map[string]any) map[string]any {
	lat, ok1 := f["gps_latitude_deg"].(float64)
	lon, ok2 := f["gps_longitude_deg"].(float64)
	if !ok1 || !ok2 {
		return nil
	}
	g := map[string]any{"geo.location.lat": lat, "geo.location.lon": lon}
	if alt, ok := f["gps_altitude_m"].(float64); ok {
		g["geo.location.alt_m"] = alt
	}
	return g
}

func (m *mapper) decodeError(out []contract.Event, err error, from string, n int, now time.Time) []contract.Event {
	if m.errors >= m.cfg.DecodeErrorLimit {
		m.suppressed++
		return out
	}
	m.errors++
	return append(out, contract.Event{
		Name: "vita49.decode_error", Format: formatName, SourceID: unidentified,
		ObservedTime: now, Severity: plog.SeverityNumberWarn,
		Body: map[string]any{"error": err.Error(), "sender": from, "datagram_bytes": int64(n)},
	})
}

// Tick emits a summary for every stream with traffic since the previous
// Tick, reports suppressed decode errors, resets the error budget and evicts
// streams idle for longer than StreamTimeout. The receiver calls it once per
// summary interval.
func (m *mapper) Tick(now time.Time) []contract.Event {
	var out []contract.Event
	keys := make([]string, 0, len(m.streams))
	for k := range m.streams {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s := m.streams[k]
		if s.packets > 0 {
			out = append(out, m.summary(s, now))
		}
		if now.Sub(s.lastSeen) > m.cfg.StreamTimeout {
			delete(m.streams, k)
		}
	}
	if m.overflowPackets > 0 {
		out = append(out, contract.Event{
			Name: "vita49.stream_summary", Format: formatName, SourceID: overflowID, ObservedTime: now,
			Body: map[string]any{
				"stream_id":         overflowID,
				"packets":           m.overflowPackets,
				"bytes":             m.overflowBytes,
				"untracked_packets": m.overflowPackets,
			},
		})
		m.overflowPackets, m.overflowBytes = 0, 0
	}
	if m.suppressed > 0 {
		out = append(out, contract.Event{
			Name: "vita49.decode_error", Format: formatName, SourceID: unidentified,
			ObservedTime: now, Severity: plog.SeverityNumberWarn,
			Body: map[string]any{"error": "decode errors rate limited", "suppressed": int64(m.suppressed)},
		})
	}
	m.errors, m.suppressed = 0, 0
	return out
}

func (m *mapper) summary(s *streamState, now time.Time) contract.Event {
	e := m.event(s, "vita49.stream_summary", now)
	e.Body = map[string]any{
		"stream_id":       s.id,
		"sender":          s.sender,
		"packets":         s.packets,
		"bytes":           s.bytes,
		"data_packets":    s.dataPackets,
		"context_packets": s.contextPackets,
		"gaps":            s.gaps,
	}
	if m.dropped > 0 {
		e.Body["dropped_events"] = m.dropped
		m.dropped = 0
	}
	if !s.firstTS.IsZero() {
		e.Body["first_timestamp_unix_nano"] = s.firstTS.UnixNano()
		e.Body["last_timestamp_unix_nano"] = s.lastTS.UnixNano()
		e.SourceTime = s.lastTS
		m.artifacts.locate(&e, s.id, s.firstTS, s.lastTS, true)
	}
	s.packets, s.bytes, s.dataPackets, s.contextPackets, s.gaps = 0, 0, 0, 0, 0
	s.firstTS, s.lastTS = time.Time{}, time.Time{}
	return e
}
