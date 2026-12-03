// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package gnssreceiver

import (
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/formats/nmea"
	"github.com/beaglabs/carnyx/formats/ubx"
	"github.com/beaglabs/carnyx/internal/feed"
)

const (
	domain  = "gnss"
	fmtNMEA = "nmea0183"
	fmtUBX  = "ubx"
	maxBuf  = 64 << 10
)

var unsafe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// fixState is the latest position solution.
type fixState struct {
	lat, lon, altM float64
	hasPos, hasAlt bool
	quality        string
	dimension      string // "2d" or "3d" when known
	satellites     int64
	hdop, pdop     float64
	speedKt        float64
	courseDeg      float64
	hasMotion      bool
	at             time.Time
	format         string
	offset         int64
}

type satKey struct{ system, id string }

type satInfo struct {
	cn0  float64
	used bool
}

type source struct {
	id        string
	buf       []byte
	bufOff    int64 // offset of buf[0] in the recording, -1 when not recording
	artifact  string
	date      time.Time // from RMC, for NMEA times
	fix       fixState
	emitted   fixState
	emittedAt time.Time
	everFix   bool
	geo       map[string]any
	format    string

	// Signal picture: the latest GSV / NAV-SAT cycle.
	sats    map[satKey]satInfo
	usedIDs map[string]bool // from GSA

	baseline       float64 // running mean C/N0 when not jammed
	haveBaseline   bool
	jammed         bool
	jamMethod      string
	spoofState     uint8
	sentences      int64
	frames         int64
	decodeErrors   int64
	jamBlockActive bool
}

type mapper struct {
	cfg        Config
	sources    map[string]*source
	errors     int
	suppressed int
	dropped    int64
	recordings map[string]*os.File
}

func newMapper(cfg Config) *mapper {
	return &mapper{cfg: cfg, sources: map[string]*source{}, recordings: map[string]*os.File{}}
}

func (m *mapper) AddDropped(n int) { m.dropped += int64(n) }

func (m *mapper) source(from string) *source {
	id := from
	if m.cfg.SourceID != "" {
		id = m.cfg.SourceID
	}
	s := m.sources[id]
	if s == nil {
		s = &source{id: id, bufOff: -1, sats: map[satKey]satInfo{}, usedIDs: map[string]bool{}, spoofState: ubx.SpoofUnknown}
		if m.cfg.RecordPath != "" {
			s.artifact = strings.ReplaceAll(m.cfg.RecordPath, "{source}", strings.Trim(unsafe.ReplaceAllString(id, "_"), "_"))
		}
		m.sources[id] = s
	}
	return s
}

// record appends b to the source's recording and returns the offset it was
// written at, or -1.
func (m *mapper) record(s *source, b []byte) int64 {
	if s.artifact == "" {
		return -1
	}
	f := m.recordings[s.artifact]
	if f == nil {
		var err error
		if f, err = os.OpenFile(s.artifact, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644); err != nil {
			s.artifact = ""
			return -1
		}
		m.recordings[s.artifact] = f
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

// Chunk parses NMEA sentences and UBX frames, which may be interleaved.
func (m *mapper) Chunk(c feed.Chunk) []contract.Event {
	s := m.source(c.From)
	off := m.record(s, c.B)
	if len(s.buf) == 0 {
		s.bufOff = off
	}
	s.buf = append(s.buf, c.B...)
	var out []contract.Event
	i := 0
	for i < len(s.buf) {
		b := s.buf[i:]
		switch {
		case b[0] == '$' || b[0] == '!':
			end := strings.IndexByte(string(b[:min(len(b), 512)]), '\n')
			if end < 0 {
				if len(b) >= 512 {
					out = m.decodeError(out, s, errors.New("nmea: sentence longer than 512 bytes"), c.At)
					i++
					continue
				}
				goto done
			}
			out = m.sentence(out, s, string(b[:end]), m.at(s, i), c.At)
			i += end + 1
		case len(b) >= 2 && b[0] == ubx.Sync1 && b[1] == ubx.Sync2:
			n := ubx.Len(b)
			if n == 0 || len(b) < n {
				if n > maxBuf {
					i++
					continue
				}
				goto done
			}
			out = m.frame(out, s, b[:n], m.at(s, i), c.At)
			i += n
		case len(b) == 1 && b[0] == ubx.Sync1:
			goto done
		default:
			i++
		}
	}
done:
	s.buf = append([]byte(nil), s.buf[i:]...)
	if s.bufOff >= 0 {
		s.bufOff += int64(i)
	}
	if len(s.buf) > maxBuf {
		s.buf = nil
	}
	return out
}

func (m *mapper) at(s *source, i int) int64 {
	if s.bufOff < 0 {
		return -1
	}
	return s.bufOff + int64(i)
}

func (m *mapper) event(s *source, format, name string, now time.Time) contract.Event {
	return contract.Event{Domain: domain, Name: format + "." + name, Format: format, SourceID: s.id, ObservedTime: now, Resource: s.geo}
}

// locate points e at n bytes from offset in the recording.
func (m *mapper) locate(e *contract.Event, s *source, offset, n int64) {
	if offset < 0 || s.artifact == "" {
		return
	}
	e.ArtifactID = s.artifact
	e.Locator = &contract.Locator{Kind: contract.ByteRange, Fields: map[string]any{"byte_start": offset, "byte_count": n}}
}

func (m *mapper) sentence(out []contract.Event, s *source, line string, offset int64, now time.Time) []contract.Event {
	snt, err := nmea.Parse(line)
	if err != nil {
		return m.decodeError(out, s, err, now)
	}
	s.sentences++
	s.format = fmtNMEA
	switch snt.Type {
	case "RMC":
		r := nmea.ParseRMC(snt)
		if r.HasDate {
			s.date = r.Date
		}
		if r.HasSpeed {
			s.fix.speedKt, s.fix.hasMotion = r.SpeedKt, true
		}
		if r.HasCourse {
			s.fix.courseDeg = r.CourseDeg
		}
		if !r.Valid {
			return m.updateFix(out, s, fixState{quality: "none"}, fmtNMEA, offset, int64(len(line)+1), time.Time{}, now)
		}
	case "GGA":
		g := nmea.ParseGGA(snt)
		f := s.fix
		f.quality = ggaQuality(g.Quality)
		if f.quality == "none" {
			f.dimension = ""
		}
		f.satellites, f.hdop = g.Satellites, g.HDOP
		f.lat, f.lon, f.hasPos = g.Lat, g.Lon, g.HasPos
		f.altM, f.hasAlt = g.AltitudeM, g.HasAlt
		var at time.Time
		if g.HasTime && !s.date.IsZero() {
			at = s.date.Add(g.TimeOfDay)
		}
		return m.updateFix(out, s, f, fmtNMEA, offset, int64(len(line)+1), at, now)
	case "GSA":
		g := nmea.ParseGSA(snt)
		if snt.Talker != "GN" || g.System == "" {
			clear(s.usedIDs)
		}
		for _, id := range g.Used {
			s.usedIDs[id] = true
		}
		s.fix.pdop = g.PDOP
		switch g.FixType {
		case 2:
			s.fix.dimension = "2d"
		case 3:
			s.fix.dimension = "3d"
		}
	case "GSV":
		g := nmea.ParseGSV(snt)
		system := nmea.Constellation(snt.Talker)
		if g.Number == 1 {
			for k := range s.sats {
				if k.system == system {
					delete(s.sats, k)
				}
			}
		}
		for _, sv := range g.Sats {
			if sv.HasCN0 {
				s.sats[satKey{system, sv.PRN}] = satInfo{cn0: sv.CN0, used: s.usedIDs[sv.PRN]}
			}
		}
	}
	return out
}

func ggaQuality(q int64) string {
	switch q {
	case 0:
		return "none"
	case 1:
		return "fix"
	case 2:
		return "dgps"
	case 4:
		return "rtk_fixed"
	case 5:
		return "rtk_float"
	case 6:
		return "dead_reckoning"
	}
	return fmt.Sprintf("quality_%d", q)
}

func pvtQuality(t uint8) string {
	switch t {
	case 0:
		return "none"
	case 1:
		return "dead_reckoning"
	case 2, 3:
		return "fix"
	case 4:
		return "gnss_dead_reckoning"
	case 5:
		return "time_only"
	}
	return fmt.Sprintf("fix_type_%d", t)
}

func (m *mapper) frame(out []contract.Event, s *source, b []byte, offset int64, now time.Time) []contract.Event {
	f, err := ubx.Decode(b)
	if err != nil {
		return m.decodeError(out, s, err, now)
	}
	s.frames++
	s.format = fmtUBX
	n := int64(len(b))
	switch f.Name() {
	case "NAV-PVT":
		p, err := ubx.DecodePVT(f.Payload)
		if err != nil {
			return m.decodeError(out, s, err, now)
		}
		fs := fixState{
			lat: p.Lat, lon: p.Lon, altM: p.HeightMSLM, hasPos: p.FixType >= 2, hasAlt: p.FixType >= 3,
			quality: pvtQuality(p.FixType), satellites: int64(p.NumSV), pdop: p.PDOP,
			speedKt: math.Round(p.SpeedMps*1.943844*100) / 100, courseDeg: p.HeadingDeg, hasMotion: true,
		}
		if p.FixType == 2 || p.FixType == 3 {
			fs.dimension = fmt.Sprintf("%dd", p.FixType)
		}
		return m.updateFix(out, s, fs, fmtUBX, offset, n, p.Time, now)
	case "NAV-STATUS":
		st, err := ubx.DecodeStatus(f.Payload)
		if err != nil {
			return m.decodeError(out, s, err, now)
		}
		return m.spoof(out, s, st.SpoofDet, offset, n, now)
	case "NAV-SAT":
		sats, err := ubx.DecodeSat(f.Payload)
		if err != nil {
			return m.decodeError(out, s, err, now)
		}
		clear(s.sats)
		for _, sv := range sats {
			if sv.CN0 > 0 {
				s.sats[satKey{ubx.GNSSName(sv.GNSS), fmt.Sprint(sv.SV)}] = satInfo{cn0: float64(sv.CN0), used: sv.Used}
			}
		}
	case "MON-RF":
		blocks, err := ubx.DecodeMonRF(f.Payload)
		if err != nil {
			return m.decodeError(out, s, err, now)
		}
		return m.monRF(out, s, blocks, offset, n, now)
	}
	return out
}

// updateFix stores a new solution and emits a fix when its quality changed,
// it moved FixMoveM, or FixRefresh passed.
func (m *mapper) updateFix(out []contract.Event, s *source, f fixState, format string, offset, n int64, at, now time.Time) []contract.Event {
	if !f.hasMotion && s.fix.hasMotion {
		f.speedKt, f.courseDeg, f.hasMotion = s.fix.speedKt, s.fix.courseDeg, true
	}
	if f.pdop == 0 {
		f.pdop = s.fix.pdop
	}
	if f.dimension == "" && f.quality != "none" {
		f.dimension = s.fix.dimension
	}
	f.at, f.format, f.offset = at, format, offset
	s.fix = f
	if f.hasPos {
		g := map[string]any{"geo.location.lat": round(f.lat, 7), "geo.location.lon": round(f.lon, 7)}
		if f.hasAlt {
			g["geo.location.alt_m"] = round(f.altM, 2)
		}
		s.geo = g
	}
	reason := ""
	switch {
	case !s.everFix:
		reason = "first"
	case f.quality != s.emitted.quality:
		reason = "quality"
	case f.hasPos && s.emitted.hasPos && distanceM(f.lat, f.lon, s.emitted.lat, s.emitted.lon) >= m.cfg.FixMoveM:
		reason = "moved"
	case f.hasPos && !s.emitted.hasPos:
		reason = "position"
	case now.Sub(s.emittedAt) >= m.cfg.FixRefresh:
		reason = "refresh"
	}
	if reason == "" {
		return out
	}
	e := m.event(s, format, "fix", now)
	e.SourceTime = at
	e.Body = map[string]any{"quality": f.quality, "reason": reason, "satellites": f.satellites}
	if f.dimension != "" {
		e.Body["dimension"] = f.dimension
	}
	if s.everFix {
		e.Body["previous_quality"] = s.emitted.quality
	}
	if f.hasPos {
		e.Body["lat"], e.Body["lon"] = round(f.lat, 7), round(f.lon, 7)
	}
	if f.hasAlt {
		e.Body["alt_m"] = round(f.altM, 2)
	}
	if f.hdop > 0 {
		e.Body["hdop"] = f.hdop
	}
	if f.pdop > 0 {
		e.Body["pdop"] = f.pdop
	}
	if f.hasMotion {
		e.Body["speed_kt"], e.Body["course_deg"] = f.speedKt, round(f.courseDeg, 2)
	}
	if f.quality == "none" && s.everFix && s.emitted.quality != "none" {
		e.Severity = plog.SeverityNumberWarn // fix lost
	}
	m.locate(&e, s, offset, n)
	s.emitted, s.emittedAt, s.everFix = f, now, true
	return append(out, e)
}

func (m *mapper) spoof(out []contract.Event, s *source, state uint8, offset, n int64, now time.Time) []contract.Event {
	prev := s.spoofState
	s.spoofState = state
	detected := state >= ubx.SpoofDetected
	was := prev >= ubx.SpoofDetected
	if detected == was || (state == ubx.SpoofUnknown && !was) {
		return out
	}
	e := m.event(s, fmtUBX, "spoofing", now)
	e.SourceTime = s.fix.at
	e.Body = map[string]any{"state": "cleared", "spoof_det_state": int64(state)}
	if detected {
		e.Severity = plog.SeverityNumberWarn
		e.Body["state"] = "detected"
		e.Body["multiple_indications"] = state == ubx.SpoofMultiple
		e.Attributes = m.fixGeo(s)
	}
	m.locate(&e, s, offset, n)
	return append(out, e)
}

// fixGeo puts the receiver's own last position in the event: under
// spoofing it is the position the attacker may be steering.
func (m *mapper) fixGeo(s *source) map[string]any {
	if !s.fix.hasPos {
		return nil
	}
	return map[string]any{"gnss.emitter.reported_lat": round(s.fix.lat, 7), "gnss.emitter.reported_lon": round(s.fix.lon, 7)}
}

func (m *mapper) monRF(out []contract.Event, s *source, blocks []ubx.RFBlock, offset, n int64, now time.Time) []contract.Event {
	worst := -1
	for i, b := range blocks {
		if worst < 0 || int(b.JamInd) > int(blocks[worst].JamInd) || b.JamState > blocks[worst].JamState {
			worst = i
		}
	}
	if worst < 0 {
		return out
	}
	b := blocks[worst]
	active := int(b.JamInd) >= m.cfg.JamIndicator || b.JamState >= ubx.JamWarning
	if active == s.jamBlockActive {
		return out
	}
	s.jamBlockActive = active
	e := m.jamming(s, fmtUBX, active, "mon_rf", now)
	e.Body["jam_indicator"] = int64(b.JamInd)
	e.Body["agc_count"] = int64(b.AGCCount)
	e.Body["rf_block"] = int64(b.BlockID)
	e.Body["jam_state"] = [...]string{"unknown", "ok", "warning", "critical"}[b.JamState]
	if active {
		e.Attributes["gnss.emitter.jam_indicator"] = int64(b.JamInd)
	}
	m.locate(&e, s, offset, n)
	return append(out, e)
}

func (m *mapper) jamming(s *source, format string, active bool, method string, now time.Time) contract.Event {
	s.jammed, s.jamMethod = active, method
	e := m.event(s, format, "jamming", now)
	e.SourceTime = s.fix.at
	e.Body = map[string]any{"state": "cleared", "method": method}
	e.Attributes = map[string]any{}
	if active {
		e.Severity = plog.SeverityNumberWarn
		e.Body["state"] = "detected"
		e.Attributes["emitter.class"] = "unknown"
		e.Attributes["emitter.type"] = "GNSS jammer"
	}
	return e
}

func (m *mapper) decodeError(out []contract.Event, s *source, err error, now time.Time) []contract.Event {
	s.decodeErrors++
	if m.errors >= m.cfg.DecodeErrorLimit {
		m.suppressed++
		return out
	}
	m.errors++
	format := s.format
	if format == "" {
		format = fmtNMEA
	}
	e := m.event(s, format, "decode_error", now)
	e.Severity = plog.SeverityNumberWarn
	e.Body = map[string]any{"error": err.Error()}
	return append(out, e)
}

// Tick emits each source's signal_summary and runs the C/N0 jamming check.
func (m *mapper) Tick(now time.Time) []contract.Event {
	var out []contract.Event
	ids := make([]string, 0, len(m.sources))
	for id := range m.sources {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		s := m.sources[id]
		if s.sentences == 0 && s.frames == 0 && s.decodeErrors == 0 {
			continue
		}
		format := s.format
		if format == "" {
			format = fmtNMEA
		}
		mean, count := s.meanCN0()
		if count >= 4 && !s.jamBlockActive {
			drop := s.baseline - mean
			switch {
			case !s.haveBaseline:
				s.baseline, s.haveBaseline = mean, true
			case !s.jammed && drop >= m.cfg.CN0DropDB:
				e := m.jamming(s, format, true, "cn0_drop", now)
				e.Body["cn0_mean_dbhz"], e.Body["cn0_baseline_dbhz"] = round(mean, 1), round(s.baseline, 1)
				e.Attributes["gnss.emitter.cn0_drop_db"] = round(drop, 1)
				out = append(out, e)
			case s.jammed && s.jamMethod == "cn0_drop" && drop < m.cfg.CN0DropDB/2:
				e := m.jamming(s, format, false, "cn0_drop", now)
				e.Body["cn0_mean_dbhz"], e.Body["cn0_baseline_dbhz"] = round(mean, 1), round(s.baseline, 1)
				out = append(out, e)
			}
			if !s.jammed {
				s.baseline = 0.9*s.baseline + 0.1*mean
			}
		}
		e := m.event(s, format, "signal_summary", now)
		e.SourceTime = s.fix.at
		e.Body = map[string]any{
			"constellations": s.constellations(),
			"sentences":      s.sentences,
			"frames":         s.frames,
			"decode_errors":  s.decodeErrors,
			"fix_quality":    s.fix.quality,
			"jammed":         s.jammed || s.jamBlockActive,
			"spoofing":       s.spoofState >= ubx.SpoofDetected,
		}
		if count > 0 {
			e.Body["cn0_mean_dbhz"] = round(mean, 1)
		}
		if m.dropped > 0 {
			e.Body["dropped_events"] = m.dropped
			m.dropped = 0
		}
		out = append(out, e)
		s.sentences, s.frames, s.decodeErrors = 0, 0, 0
	}
	if m.suppressed > 0 {
		out = append(out, contract.Event{Domain: domain, Name: fmtNMEA + ".decode_error", Format: fmtNMEA, SourceID: "unidentified",
			ObservedTime: now, Severity: plog.SeverityNumberWarn,
			Body: map[string]any{"error": "decode errors rate limited", "suppressed": int64(m.suppressed)}})
	}
	m.errors, m.suppressed = 0, 0
	return out
}

func (s *source) meanCN0() (float64, int) {
	var sum float64
	for _, v := range s.sats {
		sum += v.cn0
	}
	if len(s.sats) == 0 {
		return 0, 0
	}
	return sum / float64(len(s.sats)), len(s.sats)
}

func (s *source) constellations() map[string]any {
	type agg struct {
		n, used  int64
		sum, max float64
	}
	by := map[string]*agg{}
	for k, v := range s.sats {
		a := by[k.system]
		if a == nil {
			a = &agg{}
			by[k.system] = a
		}
		a.n++
		a.sum += v.cn0
		a.max = math.Max(a.max, v.cn0)
		if v.used {
			a.used++
		}
	}
	out := map[string]any{}
	for name, a := range by {
		out[name] = map[string]any{"in_view": a.n, "used": a.used, "cn0_mean_dbhz": round(a.sum/float64(a.n), 1), "cn0_max_dbhz": a.max}
	}
	return out
}

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

// distanceM is the great-circle distance in meters.
func distanceM(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}
