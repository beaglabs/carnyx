// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package vita49receiver

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/formats/vita49"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func testConfig() mapperConfig {
	return mapperConfig{SummaryInterval: time.Second, StreamTimeout: time.Minute, DecodeErrorLimit: 10, MaxStreams: 20000}
}

func ctxDatagram(t *testing.T, sid uint32, at time.Time, change bool, fields map[string]any) []byte {
	t.Helper()
	payload, err := vita49.EncodeContextPayload(vita49.Context{ChangeIndicator: change, Fields: fields})
	require.NoError(t, err)
	b, err := vita49.Encode(vita49.Packet{
		Header:   vita49.Header{Type: vita49.IFContext, TSI: vita49.TSIUTC, TSF: vita49.TSFRealTime},
		StreamID: sid, HasStreamID: true,
		IntegerTS: uint32(at.Unix()), FractionalTS: uint64(at.Nanosecond()) * 1000,
		Payload: payload,
	})
	require.NoError(t, err)
	return b
}

func dataPacket(t *testing.T, sid uint32, count uint8, at time.Time) []byte {
	t.Helper()
	b, err := vita49.Encode(vita49.Packet{
		Header:   vita49.Header{Type: vita49.IFData, TSI: vita49.TSIUTC, TSF: vita49.TSFRealTime, Count: count},
		StreamID: sid, HasStreamID: true,
		IntegerTS: uint32(at.Unix()), FractionalTS: uint64(at.Nanosecond()) * 1000,
		Payload: []byte{1, 2, 3, 4, 5, 6, 7, 8},
	})
	require.NoError(t, err)
	return b
}

var tuneA = map[string]any{"rf_reference_frequency_hz": 2.4e9, "sample_rate_hz": 1e6}
var tuneB = map[string]any{"rf_reference_frequency_hz": 2.45e9, "sample_rate_hz": 1e6}

func names(evs []contract.Event) []string {
	out := []string{}
	for _, e := range evs {
		out = append(out, e.Name)
	}
	return out
}

func TestFirstContextEmitsChange(t *testing.T) {
	m := newMapper(testConfig())
	evs := m.Datagram(ctxDatagram(t, 0x2a, t0, false, tuneA), "10.0.0.1:5000", t0)
	require.Equal(t, []string{"vita49.context_change"}, names(evs))
	e := evs[0]
	assert.Equal(t, "vita49", e.Format)
	assert.Equal(t, "49.0", e.FormatVersion)
	assert.Equal(t, "0x0000002a", e.SourceID)
	assert.Equal(t, t0, e.SourceTime.UTC())
	assert.Equal(t, t0, e.ObservedTime)
	assert.Equal(t, "10.0.0.1:5000", e.Body["sender"])
	assert.Equal(t, tuneA, e.Body["fields"])
	assert.Equal(t, []any{"rf_reference_frequency_hz", "sample_rate_hz"}, e.Body["changed"])
	assert.NoError(t, e.Validate())
	_, err := contract.NewLogs("a", "b", "c", evs)
	assert.NoError(t, err)
}

func TestRepeatedContextNoEvent(t *testing.T) {
	m := newMapper(testConfig())
	m.Datagram(ctxDatagram(t, 0x2a, t0, false, tuneA), "s", t0)
	assert.Empty(t, m.Datagram(ctxDatagram(t, 0x2a, t0.Add(time.Second), false, tuneA), "s", t0))
}

func TestChangedFieldsListed(t *testing.T) {
	m := newMapper(testConfig())
	m.Datagram(ctxDatagram(t, 0x2a, t0, false, tuneA), "s", t0)
	evs := m.Datagram(ctxDatagram(t, 0x2a, t0.Add(time.Second), false, tuneB), "s", t0)
	require.Len(t, evs, 1)
	assert.Equal(t, []any{"rf_reference_frequency_hz"}, evs[0].Body["changed"])
}

func TestRemovedFieldListedAsChanged(t *testing.T) {
	m := newMapper(testConfig())
	m.Datagram(ctxDatagram(t, 0x2a, t0, false, tuneA), "s", t0)
	evs := m.Datagram(ctxDatagram(t, 0x2a, t0, false, map[string]any{"rf_reference_frequency_hz": 2.4e9}), "s", t0)
	require.Len(t, evs, 1)
	assert.Equal(t, []any{"sample_rate_hz"}, evs[0].Body["changed"])
}

func TestChangeIndicatorForcesEvent(t *testing.T) {
	m := newMapper(testConfig())
	m.Datagram(ctxDatagram(t, 0x2a, t0, false, tuneA), "s", t0)
	evs := m.Datagram(ctxDatagram(t, 0x2a, t0, true, tuneA), "s", t0)
	require.Len(t, evs, 1)
	assert.Equal(t, true, evs[0].Body["change_indicator"])
	assert.Equal(t, []any{}, evs[0].Body["changed"])
}

func TestStreamsTrackedSeparately(t *testing.T) {
	m := newMapper(testConfig())
	m.Datagram(ctxDatagram(t, 1, t0, false, tuneA), "s", t0)
	assert.Len(t, m.Datagram(ctxDatagram(t, 2, t0, false, tuneA), "s", t0), 1)
}

func TestFormatVersion49_2(t *testing.T) {
	m := newMapper(testConfig())
	b := ctxDatagram(t, 0x2a, t0, false, tuneA)
	b[0] |= 0x02 // bit 25: not a V49.0 packet
	evs := m.Datagram(b, "s", t0)
	require.Len(t, evs, 1)
	assert.Equal(t, "49.2", evs[0].FormatVersion)
}

func summaries(evs []contract.Event) []contract.Event {
	var out []contract.Event
	for _, e := range evs {
		if e.Name == "vita49.stream_summary" {
			out = append(out, e)
		}
	}
	return out
}

func TestGapAcrossWrap(t *testing.T) {
	m := newMapper(testConfig())
	var dg []byte
	for _, c := range []uint8{14, 15, 1} {
		dg = append(dg, dataPacket(t, 0x10, c, t0)...)
	}
	assert.Empty(t, m.Datagram(dg, "s", t0))
	s := summaries(m.Tick(t0.Add(time.Second)))
	require.Len(t, s, 1)
	assert.EqualValues(t, 1, s[0].Body["gaps"])
	assert.EqualValues(t, 3, s[0].Body["packets"])
	assert.EqualValues(t, 3, s[0].Body["data_packets"])
	assert.EqualValues(t, 0, s[0].Body["context_packets"])
	assert.EqualValues(t, len(dg), s[0].Body["bytes"])
}

func TestGapsCountedPerPacketKind(t *testing.T) {
	m := newMapper(testConfig())
	dg := append(dataPacket(t, 0x10, 0, t0), dataPacket(t, 0x10, 1, t0)...)
	dg = append(dg, ctxDatagram(t, 0x10, t0, false, tuneA)...) // context count 0
	m.Datagram(dg, "s", t0)
	s := summaries(m.Tick(t0.Add(time.Second)))
	require.Len(t, s, 1)
	assert.EqualValues(t, 0, s[0].Body["gaps"])
}

func TestSummaryOnlyFromTick(t *testing.T) {
	m := newMapper(testConfig())
	for i := range 5 {
		assert.Empty(t, summaries(m.Datagram(dataPacket(t, 0x10, uint8(i), t0), "s", t0.Add(time.Duration(i)*time.Second))))
	}
	s := summaries(m.Tick(t0.Add(5 * time.Second)))
	require.Len(t, s, 1)
	assert.Equal(t, t0.Add(0).UnixNano(), s[0].Body["first_timestamp_unix_nano"])
	// Nothing new since the last tick: no summary.
	assert.Empty(t, summaries(m.Tick(t0.Add(6*time.Second))))
}

func TestDataPayloadNeverInBody(t *testing.T) {
	m := newMapper(testConfig())
	evs := m.Datagram(dataPacket(t, 0x10, 0, t0), "s", t0)
	evs = append(evs, m.Tick(t0.Add(time.Second))...)
	for _, e := range evs {
		for k, v := range e.Body {
			_, isBytes := v.([]byte)
			assert.False(t, isBytes, "body field %s is raw bytes", k)
		}
	}
}

func TestDecodeErrorRateLimit(t *testing.T) {
	m := newMapper(testConfig())
	var evs []contract.Event
	for range 25 {
		evs = append(evs, m.Datagram([]byte{1, 2, 3}, "bad:1", t0)...)
	}
	require.Len(t, evs, 10)
	assert.Equal(t, "vita49.decode_error", evs[0].Name)
	assert.Equal(t, plog.SeverityNumberWarn, evs[0].Severity)
	assert.Equal(t, "bad:1", evs[0].Body["sender"])
	assert.EqualValues(t, 3, evs[0].Body["datagram_bytes"])

	tick := m.Tick(t0.Add(time.Second))
	require.Len(t, tick, 1)
	assert.EqualValues(t, 15, tick[0].Body["suppressed"])
	// The budget resets after a tick.
	assert.Len(t, m.Datagram([]byte{1}, "bad:1", t0), 1)
}

func TestGoodPacketsBeforeSplitErrorStillProcessed(t *testing.T) {
	m := newMapper(testConfig())
	dg := append(ctxDatagram(t, 0x2a, t0, false, tuneA), 0x40, 0, 0, 0) // then a zero-size packet
	assert.Equal(t, []string{"vita49.context_change", "vita49.decode_error"}, names(m.Datagram(dg, "s", t0)))
}

func TestIdleStreamEvicted(t *testing.T) {
	m := newMapper(testConfig())
	for i := range 10000 {
		m.Datagram(dataPacket(t, uint32(i), 0, t0), "s", t0)
	}
	assert.Len(t, m.streams, 10000)
	m.Tick(t0.Add(30 * time.Second))
	assert.Len(t, m.streams, 10000)
	m.Tick(t0.Add(61 * time.Second))
	assert.Empty(t, m.streams)
}

func TestNoStreamIDIsUnidentified(t *testing.T) {
	m := newMapper(testConfig())
	b, err := vita49.Encode(vita49.Packet{Header: vita49.Header{Type: vita49.IFDataNoSID}, Payload: []byte{0, 0, 0, 0}})
	require.NoError(t, err)
	m.Datagram(b, "s", t0)
	s := summaries(m.Tick(t0.Add(time.Second)))
	require.Len(t, s, 1)
	assert.Equal(t, "unidentified", s[0].SourceID)
	assert.Zero(t, s[0].SourceTime)
}

func TestDroppedEventsReported(t *testing.T) {
	m := newMapper(testConfig())
	m.Datagram(dataPacket(t, 0x10, 0, t0), "s", t0)
	m.AddDropped(7)
	s := summaries(m.Tick(t0.Add(time.Second)))
	require.Len(t, s, 1)
	assert.EqualValues(t, 7, s[0].Body["dropped_events"])
	m.Datagram(dataPacket(t, 0x10, 1, t0), "s", t0)
	s = summaries(m.Tick(t0.Add(2 * time.Second)))
	_, has := s[0].Body["dropped_events"]
	assert.False(t, has)
}

func writeMeta(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	return p
}

func TestSigMFLocator(t *testing.T) {
	dir := t.TempDir()
	writeMeta(t, dir, "0x0000002a.sigmf-meta", `{"global":{"core:datatype":"ci16_le","core:sample_rate":1000000},
		"captures":[{"core:sample_start":0,"core:datetime":"2026-01-01T00:00:00Z"}],"annotations":[]}`)
	cfg := testConfig()
	cfg.Artifact = ArtifactConfig{SigMFMeta: filepath.Join(dir, "{stream_id}.sigmf-meta")}
	m := newMapper(cfg)

	evs := m.Datagram(ctxDatagram(t, 0x2a, t0.Add(2500*time.Millisecond), false, tuneA), "s", t0)
	require.Len(t, evs, 1)
	e := evs[0]
	assert.Equal(t, filepath.Join(dir, "0x0000002a.sigmf-data"), e.ArtifactID)
	require.NotNil(t, e.Locator)
	assert.Equal(t, contract.SampleRange, e.Locator.Kind)
	assert.EqualValues(t, 2_500_000, e.Locator.Fields["sample_start"])

	m.Datagram(dataPacket(t, 0x2a, 0, t0.Add(3*time.Second)), "s", t0)
	m.Datagram(dataPacket(t, 0x2a, 1, t0.Add(4*time.Second)), "s", t0)
	s := summaries(m.Tick(t0.Add(5 * time.Second)))
	require.Len(t, s, 1)
	assert.EqualValues(t, 2_500_000, s[0].Locator.Fields["sample_start"])
	assert.EqualValues(t, 1_500_000, s[0].Locator.Fields["sample_count"])
}

func TestSigMFLocatorBeforeRecordingStart(t *testing.T) {
	dir := t.TempDir()
	writeMeta(t, dir, "0x0000002a.sigmf-meta", `{"global":{"core:datatype":"ci16_le","core:sample_rate":1000000},
		"captures":[{"core:sample_start":0,"core:datetime":"2026-01-01T00:00:10Z"}],"annotations":[]}`)
	cfg := testConfig()
	cfg.Artifact = ArtifactConfig{SigMFMeta: filepath.Join(dir, "{stream_id}.sigmf-meta")}
	evs := newMapper(cfg).Datagram(ctxDatagram(t, 0x2a, t0, false, tuneA), "s", t0)
	require.Len(t, evs, 1)
	assert.Nil(t, evs[0].Locator)
	assert.Empty(t, evs[0].ArtifactID)
}

func TestSigMFLocatorFallsBackToTimeRange(t *testing.T) {
	cfg := testConfig()
	cfg.Artifact = ArtifactConfig{SigMFMeta: "/nonexistent/{stream_id}.sigmf-meta", ID: "/rec/{stream_id}.bin"}
	evs := newMapper(cfg).Datagram(ctxDatagram(t, 0x2a, t0, false, tuneA), "s", t0)
	require.Len(t, evs, 1)
	require.NotNil(t, evs[0].Locator)
	assert.Equal(t, contract.TimeRange, evs[0].Locator.Kind)
}

func TestTimeRangeLocator(t *testing.T) {
	cfg := testConfig()
	cfg.Artifact = ArtifactConfig{ID: "/rec/{stream_id}.bin"}
	m := newMapper(cfg)
	evs := m.Datagram(ctxDatagram(t, 0x2a, t0, false, tuneA), "s", t0)
	require.Len(t, evs, 1)
	assert.Equal(t, "/rec/0x0000002a.bin", evs[0].ArtifactID)
	assert.Equal(t, contract.TimeRange, evs[0].Locator.Kind)
	assert.Equal(t, t0.UnixNano(), evs[0].Locator.Fields["start_unix_nano"])

	m.Datagram(dataPacket(t, 0x2a, 0, t0.Add(time.Second)), "s", t0)
	s := summaries(m.Tick(t0.Add(2 * time.Second)))
	require.Len(t, s, 1)
	assert.Equal(t, t0.UnixNano(), s[0].Locator.Fields["start_unix_nano"])
	assert.Equal(t, t0.Add(time.Second).UnixNano(), s[0].Locator.Fields["end_unix_nano"])
}

func TestNoSourceTimeNoLocator(t *testing.T) {
	cfg := testConfig()
	cfg.Artifact = ArtifactConfig{ID: "/rec/{stream_id}.bin"}
	payload, _ := vita49.EncodeContextPayload(vita49.Context{Fields: tuneA})
	b, _ := vita49.Encode(vita49.Packet{Header: vita49.Header{Type: vita49.IFContext}, StreamID: 1, HasStreamID: true, Payload: payload})
	evs := newMapper(cfg).Datagram(b, "s", t0)
	require.Len(t, evs, 1)
	assert.Nil(t, evs[0].Locator)
	assert.Empty(t, evs[0].ArtifactID)
}

func TestManyEventsValid(t *testing.T) {
	m := newMapper(testConfig())
	var evs []contract.Event
	for i := range 20 {
		f := map[string]any{"rf_reference_frequency_hz": float64(i) * 1e6}
		evs = append(evs, m.Datagram(ctxDatagram(t, 1, t0, false, f), fmt.Sprint("s", i), t0)...)
	}
	evs = append(evs, m.Tick(t0.Add(time.Second))...)
	_, err := contract.NewLogs("a", "b", "c", evs)
	assert.NoError(t, err)
}

func TestExtensionContextNotDecodedAsCIF0(t *testing.T) {
	m := newMapper(testConfig())
	// Vendor-defined payload whose first word happens to look like CIF0
	// with the RF reference frequency bit set.
	b, err := vita49.Encode(vita49.Packet{
		Header:   vita49.Header{Type: vita49.ExtContext},
		StreamID: 0x2a, HasStreamID: true,
		Payload: []byte{0x08, 0, 0, 0, 0xde, 0xad, 0xbe, 0xef, 0xde, 0xad, 0xbe, 0xef},
	})
	require.NoError(t, err)
	assert.Empty(t, m.Datagram(b, "s", t0))
	s := summaries(m.Tick(t0.Add(time.Second)))
	require.Len(t, s, 1)
	assert.EqualValues(t, 1, s[0].Body["context_packets"])
}

func TestStreamsCappedAtMaxStreams(t *testing.T) {
	cfg := testConfig()
	cfg.MaxStreams = 5
	m := newMapper(cfg)
	var changes int
	for i := range 1000 {
		changes += len(m.Datagram(ctxDatagram(t, uint32(i), t0, false, tuneA), "s", t0))
	}
	assert.Len(t, m.streams, 5)
	assert.Equal(t, 5, changes, "untracked streams produce no context changes")

	s := summaries(m.Tick(t0.Add(time.Second)))
	require.Len(t, s, 6, "5 tracked streams plus one overflow summary")
	over := s[5]
	assert.Equal(t, "overflow", over.SourceID)
	assert.EqualValues(t, 995, over.Body["packets"])
	assert.EqualValues(t, 995, over.Body["untracked_packets"])
	assert.NoError(t, over.Validate())

	// The overflow counter resets each interval.
	assert.Len(t, summaries(m.Tick(t0.Add(2*time.Second))), 0)
}

func TestGPSPutsSensorOnTheMap(t *testing.T) {
	f := map[string]any{"gps_latitude_deg": 38.5, "gps_longitude_deg": -77.25, "gps_altitude_m": 30.0}
	assert.Equal(t, map[string]any{"geo.location.lat": 38.5, "geo.location.lon": -77.25, "geo.location.alt_m": 30.0}, gpsGeo(f))
	assert.Nil(t, gpsGeo(map[string]any{"sample_rate_hz": 1e6}))
}
