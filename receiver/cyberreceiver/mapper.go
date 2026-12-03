// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package cyberreceiver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/formats/pcap"
	"github.com/beaglabs/carnyx/formats/zeek"
	"github.com/beaglabs/carnyx/internal/feed"
)

const (
	domain  = "cyber"
	fmtEVE  = "suricata_eve"
	fmtZeek = "zeek"
	fmtPcap = "pcap"

	maxJA4 = 100_000
)

// talkers totals traffic per source address for a summary.
type talkers map[string]*talker

type talker struct {
	bytes, flows int64
}

func (t talkers) add(addr string, b int64) {
	if addr == "" {
		return
	}
	x := t[addr]
	if x == nil {
		x = &talker{}
		t[addr] = x
	}
	x.bytes += b
	x.flows++
}

func (t talkers) top(n int) []any {
	addrs := make([]string, 0, len(t))
	for a := range t {
		addrs = append(addrs, a)
	}
	sort.Slice(addrs, func(i, j int) bool {
		if t[addrs[i]].bytes != t[addrs[j]].bytes {
			return t[addrs[i]].bytes > t[addrs[j]].bytes
		}
		return addrs[i] < addrs[j]
	})
	var out []any
	for _, a := range addrs[:min(n, len(addrs))] {
		out = append(out, map[string]any{"address": a, "bytes": t[a].bytes, "flows": t[a].flows})
	}
	return out
}

// eveSource accumulates one EVE file's summary.
type eveSource struct {
	flows, toServer, toClient, alerts, anomalies, errors int64
	byApp, byType                                        map[string]int64
	talkers                                              talkers
}

// zeekSource accumulates one Zeek sensor's connection summary.
type zeekSource struct {
	conns, origBytes, respBytes, errors int64
	byService, byState, byPath          map[string]int64
	talkers                             talkers
}

type capture struct {
	source    string
	reader    *pcap.Reader
	read      int64
	opened    bool
	closed    bool
	firstSeen time.Time
	grewAt    time.Time
}

type mapper struct {
	cfg        Config
	lines      *feed.Lines
	eve        map[string]*eveSource
	zeek       map[string]*zeekSource
	zeekLogs   map[string]*zeek.Log
	ja4        map[string]bool
	captures   map[string]*capture
	errBudget  int
	suppressed int
	dropped    int64
}

func newMapper(cfg Config) *mapper {
	return &mapper{cfg: cfg, lines: feed.NewLines(1 << 20), eve: map[string]*eveSource{}, zeek: map[string]*zeekSource{},
		zeekLogs: map[string]*zeek.Log{}, ja4: map[string]bool{}, captures: map[string]*capture{}}
}

func (m *mapper) AddDropped(n int) { m.dropped += int64(n) }

func matches(patterns []string, path string) bool {
	for _, p := range patterns {
		if ok, _ := filepath.Match(p, path); ok {
			return true
		}
	}
	return false
}

func (m *mapper) sourceID(def string) string {
	if m.cfg.SensorID != "" {
		return m.cfg.SensorID
	}
	return def
}

func (m *mapper) Chunk(c feed.Chunk) []contract.Event {
	if path, ok := strings.CutPrefix(c.From, "pcap://"); ok {
		return m.capture(path, c.Offset, c.At)
	}
	var out []contract.Event
	isEVE := matches(m.cfg.SuricataEVE, c.From)
	if c.Reset && !isEVE {
		m.zeekLogs[c.From] = nil // a rotated Zeek log starts with its header again
	}
	for _, ln := range m.lines.Add(c) {
		if isEVE {
			out = m.eveLine(out, c.From, ln, c.At)
		} else {
			out = m.zeekLine(out, c.From, ln, c.At)
		}
	}
	return out
}

func (m *mapper) event(format, source, name string, now time.Time) contract.Event {
	return contract.Event{Domain: domain, Name: format + "." + name, Format: format, SourceID: source, ObservedTime: now}
}

func byteRange(e *contract.Event, path string, ln feed.Line) {
	if ln.Offset >= 0 {
		e.ArtifactID = path
		e.Locator = &contract.Locator{Kind: contract.ByteRange, Fields: map[string]any{"byte_start": ln.Offset, "byte_count": ln.Len}}
	}
}

// ---- Suricata EVE ----

func (m *mapper) eveSource(id string) *eveSource {
	s := m.eve[id]
	if s == nil {
		s = &eveSource{byApp: map[string]int64{}, byType: map[string]int64{}, talkers: talkers{}}
		m.eve[id] = s
	}
	return s
}

func str(v map[string]any, k string) string { s, _ := v[k].(string); return s }

func num(v map[string]any, k string) (int64, bool) {
	switch n := v[k].(type) {
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case float64:
		return int64(n), true
	}
	return 0, false
}

func obj(v map[string]any, k string) map[string]any { o, _ := v[k].(map[string]any); return o }

// raw turns json.Number values into int64 or float64 for the body.
func raw(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		f, _ := t.Float64()
		return f
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = raw(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = raw(x)
		}
		return out
	}
	return v
}

// traffic maps EVE's five-tuple and application fields to OpenTelemetry names.
func traffic(ev map[string]any) map[string]any {
	a := map[string]any{}
	put := func(k, v string) {
		if v != "" {
			a[k] = v
		}
	}
	put("source.address", str(ev, "src_ip"))
	put("destination.address", str(ev, "dest_ip"))
	if p, ok := num(ev, "src_port"); ok {
		a["source.port"] = p
	}
	if p, ok := num(ev, "dest_port"); ok {
		a["destination.port"] = p
	}
	put("network.transport", strings.ToLower(str(ev, "proto")))
	if app := str(ev, "app_proto"); app != "" && app != "failed" {
		a["network.protocol.name"] = strings.ToLower(app)
	}
	if t := obj(ev, "tls"); t != nil {
		put("tls.client.server_name", str(t, "sni"))
		if j := obj(t, "ja3"); j != nil {
			put("tls.client.ja3", str(j, "hash"))
		}
		put("cyber.emitter.ja4", str(t, "ja4"))
	}
	if d := obj(ev, "dns"); d != nil {
		put("dns.question.name", str(d, "rrname"))
	}
	if h := obj(ev, "http"); h != nil {
		put("http.request.method", str(h, "http_method"))
		put("url.path", str(h, "url"))
		put("server.address", str(h, "hostname"))
		put("user_agent.original", str(h, "http_user_agent"))
	}
	if ip := str(ev, "src_ip"); ip != "" {
		a["emitter.id"], a["emitter.class"] = "ip:"+ip, "host"
	}
	return a
}

func eveTime(ev map[string]any) time.Time {
	ts := str(ev, "timestamp")
	for _, layout := range []string{"2006-01-02T15:04:05.999999-0700", time.RFC3339Nano} {
		if t, err := time.Parse(layout, ts); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func (m *mapper) eveLine(out []contract.Event, path string, ln feed.Line, now time.Time) []contract.Event {
	id := m.sourceID(path)
	s := m.eveSource(id)
	var ev map[string]any
	d := json.NewDecoder(bytes.NewReader(ln.Text))
	d.UseNumber()
	if err := d.Decode(&ev); err != nil {
		s.errors++
		return m.decodeError(out, fmtEVE, id, fmt.Errorf("eve: %w", err), now)
	}
	typ := str(ev, "event_type")
	s.byType[typ]++
	switch typ {
	case "alert":
		s.alerts++
		a := obj(ev, "alert")
		e := m.event(fmtEVE, id, "alert", now)
		e.SourceTime = eveTime(ev)
		e.Attributes = traffic(ev)
		e.Severity = plog.SeverityNumberInfo
		switch sev, _ := num(a, "severity"); sev {
		case 1:
			e.Severity = plog.SeverityNumberError
		case 2:
			e.Severity = plog.SeverityNumberWarn
		}
		e.Body = eveBody(ev, "alert", "flow_id", "in_iface", "community_id", "app_proto", "direction", "http", "dns", "tls", "flow", "metadata", "files")
		locateEVE(&e, path, ln, ev)
		return append(out, e)
	case "anomaly":
		s.anomalies++
		e := m.event(fmtEVE, id, "anomaly", now)
		e.SourceTime = eveTime(ev)
		e.Attributes = traffic(ev)
		e.Severity = plog.SeverityNumberWarn
		e.Body = eveBody(ev, "anomaly", "flow_id", "in_iface", "community_id", "app_proto")
		locateEVE(&e, path, ln, ev)
		return append(out, e)
	case "flow":
		f := obj(ev, "flow")
		ts, _ := num(f, "bytes_toserver")
		tc, _ := num(f, "bytes_toclient")
		s.flows++
		s.toServer += ts
		s.toClient += tc
		app := str(ev, "app_proto")
		if app == "" {
			app = "unknown"
		}
		s.byApp[app]++
		s.talkers.add(str(ev, "src_ip"), ts+tc)
	}
	return out
}

func eveBody(ev map[string]any, keys ...string) map[string]any {
	b := map[string]any{}
	for _, k := range keys {
		if v, ok := ev[k]; ok {
			b[k] = raw(v)
		}
	}
	return b
}

// locateEVE points at the packet in the capture Suricata read (offline
// mode names it), else at the EVE line.
func locateEVE(e *contract.Event, path string, ln feed.Line, ev map[string]any) {
	if file := str(ev, "pcap_filename"); file != "" {
		if n, ok := num(ev, "pcap_cnt"); ok && n > 0 {
			e.ArtifactID = file
			e.Locator = &contract.Locator{Kind: contract.PacketIndex, Fields: map[string]any{"packet_index": n - 1, "packet_count": int64(1)}}
			return
		}
	}
	byteRange(e, path, ln)
}

// ---- Zeek ----

func (m *mapper) zeekSource(id string) *zeekSource {
	s := m.zeek[id]
	if s == nil {
		s = &zeekSource{byService: map[string]int64{}, byState: map[string]int64{}, byPath: map[string]int64{}, talkers: talkers{}}
		m.zeek[id] = s
	}
	return s
}

// logPath is the Zeek log's stream name: "#path", else the file name up to
// its first dot (conn.log, conn.2026-12-03-12-00-00.log).
func logPath(l *zeek.Log, file string) string {
	if l.Path != "" {
		return l.Path
	}
	base := filepath.Base(file)
	if i := strings.IndexByte(base, '.'); i > 0 {
		return base[:i]
	}
	return base
}

func zeekTraffic(rec map[string]any) map[string]any {
	a := map[string]any{}
	if v := zeek.Str(rec, "id.orig_h"); v != "" {
		a["source.address"] = v
		a["emitter.id"], a["emitter.class"] = "ip:"+v, "host"
	}
	if v := zeek.Int(rec, "id.orig_p"); v != 0 {
		a["source.port"] = v
	}
	if v := zeek.Str(rec, "id.resp_h"); v != "" {
		a["destination.address"] = v
	}
	if v := zeek.Int(rec, "id.resp_p"); v != 0 {
		a["destination.port"] = v
	}
	if v := zeek.Str(rec, "proto"); v != "" {
		a["network.transport"] = strings.ToLower(v)
	}
	return a
}

func (m *mapper) zeekLine(out []contract.Event, path string, ln feed.Line, now time.Time) []contract.Event {
	id := m.sourceID(filepath.Dir(path))
	s := m.zeekSource(id)
	l := m.zeekLogs[path]
	if l == nil {
		l = &zeek.Log{}
		m.zeekLogs[path] = l
	}
	rec, err := l.Line(ln.Text)
	if errors.Is(err, zeek.ErrHeader) {
		return out
	}
	if err != nil {
		s.errors++
		return m.decodeError(out, fmtZeek, id, err, now)
	}
	stream := logPath(l, path)
	s.byPath[stream]++
	body := map[string]any{"log": stream}
	for k, v := range rec {
		body[k] = v
	}
	switch stream {
	case "notice":
		e := m.event(fmtZeek, id, "notice", now)
		e.SourceTime = zeek.Time(rec)
		e.Severity = plog.SeverityNumberWarn
		e.Attributes = zeekTraffic(rec)
		if src := zeek.Str(rec, "src"); src != "" {
			e.Attributes["source.address"] = src
			e.Attributes["emitter.id"], e.Attributes["emitter.class"] = "ip:"+src, "host"
		}
		if dst := zeek.Str(rec, "dst"); dst != "" {
			e.Attributes["destination.address"] = dst
		}
		e.Body = body
		byteRange(&e, path, ln)
		return append(out, e)
	case "weird":
		e := m.event(fmtZeek, id, "weird", now)
		e.SourceTime = zeek.Time(rec)
		e.Attributes = zeekTraffic(rec)
		e.Body = body
		byteRange(&e, path, ln)
		return append(out, e)
	case "conn":
		ob, rb := zeek.Int(rec, "orig_bytes"), zeek.Int(rec, "resp_bytes")
		s.conns++
		s.origBytes += ob
		s.respBytes += rb
		svc := zeek.Str(rec, "service")
		if svc == "" {
			svc = "unknown"
		}
		s.byService[svc]++
		if st := zeek.Str(rec, "conn_state"); st != "" {
			s.byState[st]++
		}
		s.talkers.add(zeek.Str(rec, "id.orig_h"), ob+rb)
	case "ssl":
		fp := zeek.Str(rec, "ja4")
		if fp == "" || m.ja4[fp] {
			return out
		}
		if len(m.ja4) >= maxJA4 {
			clear(m.ja4) // bounded memory: forget and start again
		}
		m.ja4[fp] = true
		e := m.event(fmtZeek, id, "ssl_new_ja4", now)
		e.SourceTime = zeek.Time(rec)
		e.Attributes = zeekTraffic(rec)
		e.Attributes["emitter.id"], e.Attributes["emitter.class"], e.Attributes["emitter.type"] = "ja4:"+fp, "host", "TLS client"
		e.Attributes["cyber.emitter.ja4"] = fp
		if sni := zeek.Str(rec, "server_name"); sni != "" {
			e.Attributes["tls.client.server_name"] = sni
		}
		e.Body = body
		byteRange(&e, path, ln)
		return append(out, e)
	}
	return out
}

// ---- capture files ----

func (m *mapper) capture(path string, size int64, now time.Time) []contract.Event {
	var out []contract.Event
	c := m.captures[path]
	if size < 0 {
		if c != nil && !c.closed {
			out = append(out, m.closeCapture(c, path, "removed", now))
		}
		delete(m.captures, path)
		return out
	}
	if c == nil || (c.closed && size != c.read) || size < c.read {
		c = &capture{source: m.sourceID(filepath.Dir(path)), reader: pcap.NewReader(), firstSeen: now, grewAt: now}
		m.captures[path] = c
	}
	if c.closed {
		return out
	}
	if size > c.read {
		if err := m.readMore(c, path, size); err != nil {
			return m.decodeError(out, fmtPcap, c.source, err, now)
		}
		c.grewAt = now
	}
	if err := c.reader.Err(); err != nil && !c.opened {
		c.closed = true // not a capture we can read: report once, then leave it
		return m.decodeError(out, fmtPcap, c.source, fmt.Errorf("%s: %w", path, err), now)
	}
	if c.reader.Header() && !c.opened {
		c.opened = true
		e := m.captureEvent(c, path, "open", now)
		out = append(out, e)
	}
	// Close this file, and any older one in the same directory that stopped growing.
	for p, other := range m.captures {
		if other.closed || !other.opened {
			continue
		}
		newer := filepath.Dir(p) == filepath.Dir(path) && p != path && other.firstSeen.Before(c.firstSeen) && other.grewAt.Before(now)
		idle := now.Sub(other.grewAt) >= m.cfg.PcapCloseAfter
		if newer || idle {
			reason := "rotated"
			if !newer {
				reason = "idle"
			}
			out = append(out, m.closeCapture(other, p, reason, now))
		}
	}
	return out
}

func (m *mapper) readMore(c *capture, path string, size int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(writerFunc(c.reader.Write), io.NewSectionReader(f, c.read, size-c.read))
	c.read = c.reader.Consumed
	return err
}

type writerFunc func([]byte)

func (w writerFunc) Write(b []byte) (int, error) { w(b); return len(b), nil }

func (m *mapper) captureEvent(c *capture, path, state string, now time.Time) contract.Event {
	r := c.reader
	e := m.event(fmtPcap, c.source, "capture", now)
	e.FormatVersion = r.Version
	e.SourceTime = r.First
	e.ArtifactID = path
	e.Body = map[string]any{"state": state, "file_format": r.Format, "link_type": pcap.LinkTypeName(r.LinkType), "snap_length": int64(r.SnapLen)}
	return e
}

func (m *mapper) closeCapture(c *capture, path, reason string, now time.Time) contract.Event {
	c.closed = true
	r := c.reader
	e := m.captureEvent(c, path, "closed", now)
	e.Body["reason"] = reason
	e.Body["packets"] = r.Packets
	e.Body["bytes"] = r.Bytes
	e.Body["file_bytes"] = r.Consumed
	if !r.First.IsZero() {
		e.Body["first_packet_unix_nano"] = r.First.UnixNano()
		e.Body["last_packet_unix_nano"] = r.Last.UnixNano()
	}
	if err := r.Err(); err != nil {
		e.Severity = plog.SeverityNumberWarn
		e.Body["error"] = err.Error()
	}
	e.ArtifactSHA256 = r.SHA256()
	if r.Packets > 0 {
		e.Locator = &contract.Locator{Kind: contract.PacketIndex, Fields: map[string]any{"packet_index": int64(0), "packet_count": r.Packets}}
	}
	return e
}

// ---- errors and summaries ----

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

func counts(m map[string]int64) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Tick emits the flow and connection summaries and closes idle captures.
func (m *mapper) Tick(now time.Time) []contract.Event {
	var out []contract.Event
	for _, id := range sortedKeys(m.eve) {
		s := m.eve[id]
		e := m.event(fmtEVE, id, "flow_summary", now)
		e.Body = map[string]any{"flows": s.flows, "bytes_toserver": s.toServer, "bytes_toclient": s.toClient, "alerts": s.alerts, "anomalies": s.anomalies,
			"decode_errors": s.errors, "by_app_proto": counts(s.byApp), "by_event_type": counts(s.byType), "top_sources": s.talkers.top(m.cfg.TopTalkers)}
		m.dropInto(e.Body)
		out = append(out, e)
		delete(m.eve, id)
	}
	for _, id := range sortedKeys(m.zeek) {
		s := m.zeek[id]
		e := m.event(fmtZeek, id, "conn_summary", now)
		e.Body = map[string]any{"connections": s.conns, "orig_bytes": s.origBytes, "resp_bytes": s.respBytes, "decode_errors": s.errors,
			"by_service": counts(s.byService), "by_conn_state": counts(s.byState), "by_log": counts(s.byPath), "top_originators": s.talkers.top(m.cfg.TopTalkers)}
		m.dropInto(e.Body)
		out = append(out, e)
		delete(m.zeek, id)
	}
	for _, p := range sortedKeys(m.captures) {
		c := m.captures[p]
		if c.opened && !c.closed && now.Sub(c.grewAt) >= m.cfg.PcapCloseAfter {
			out = append(out, m.closeCapture(c, p, "idle", now))
		}
	}
	if m.suppressed > 0 {
		out = append(out, contract.Event{Domain: domain, Name: fmtEVE + ".decode_error", Format: fmtEVE, SourceID: "unidentified",
			ObservedTime: now, Severity: plog.SeverityNumberWarn,
			Body: map[string]any{"error": "decode errors rate limited", "suppressed": int64(m.suppressed)}})
	}
	m.errBudget, m.suppressed = 0, 0
	return out
}

func (m *mapper) dropInto(b map[string]any) {
	if m.dropped > 0 {
		b["dropped_events"] = m.dropped
		m.dropped = 0
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
