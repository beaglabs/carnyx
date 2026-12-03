// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package contract_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/contract/vectortest"
)

func gnssFix() contract.Event {
	return contract.Event{
		Domain: "gnss", Name: "nmea0183.fix", Format: "nmea0183", SourceID: "tcp:gps:2947",
		SourceTime: time.Unix(10, 0), ObservedTime: time.Unix(11, 0), Body: map[string]any{"quality": int64(1)},
		Attributes: map[string]any{"emitter.id": "prn:G12", "emitter.class": "navigation"},
		Resource:   map[string]any{"geo.location.lat": 38.9, "geo.location.lon": -77.0},
	}
}

func TestDomainAttributes(t *testing.T) {
	ld, err := contract.Build(contract.Adapter{Name: "gnssreceiver", Version: "0.2.0", Scope: "s"}, []contract.Event{gnssFix()})
	require.NoError(t, err)
	rl := ld.ResourceLogs().At(0)
	name, _ := rl.Resource().Attributes().Get("gnss.adapter.name")
	assert.Equal(t, "gnssreceiver", name.Str())
	lat, _ := rl.Resource().Attributes().Get("geo.location.lat")
	assert.Equal(t, 38.9, lat.Double())
	attrs := rl.ScopeLogs().At(0).LogRecords().At(0).Attributes().AsRaw()
	assert.Equal(t, "0.2", attrs["gnss.contract.version"])
	assert.Equal(t, "nmea0183", attrs["gnss.source.format"])
	assert.Equal(t, "navigation", attrs["emitter.class"])
	_, rf := attrs["rf.source.format"]
	assert.False(t, rf)

	out, err := contract.Canonical(ld)
	require.NoError(t, err)
	var recs []json.RawMessage
	require.NoError(t, json.Unmarshal(out, &recs))
	assert.NoError(t, vectortest.ValidateRecord(recs[0]))
}

func TestResourceGroupsKeepOrder(t *testing.T) {
	a, b := gnssFix(), gnssFix()
	b.Resource = map[string]any{"geo.location.lat": 39.0, "geo.location.lon": -77.0}
	c := gnssFix()
	ld, err := contract.Build(contract.Adapter{Name: "g", Version: "v", Scope: "s"}, []contract.Event{a, a, b, c})
	require.NoError(t, err)
	require.Equal(t, 3, ld.ResourceLogs().Len())
	assert.Equal(t, 2, ld.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().Len())
	assert.Equal(t, 4, ld.LogRecordCount())
}

func TestAttributeRules(t *testing.T) {
	cases := map[string]map[string]any{
		"reserved name":           {"gnss.source.id": "x"},
		"other domain":            {"rf.emitter.pri_us": 1.0},
		"custody from receiver":   {"custody.sha256": "x"},
		"bad emitter class":       {"emitter.class": "boat"},
		"confidence out of range": {"emitter.confidence": 1.5},
		"track source no id":      {"track.source": "ais"},
	}
	for name, attrs := range cases {
		t.Run(name, func(t *testing.T) {
			e := gnssFix()
			e.Attributes = attrs
			assert.Error(t, e.Validate())
		})
	}
	e := gnssFix()
	e.Attributes = map[string]any{"gnss.emitter.cn0_dbhz": 41.0, "track.id": "G12", "track.source": "carnyx", "emitter.confidence": 0.9, "source.address": "10.0.0.1"}
	assert.NoError(t, e.Validate())
}

func TestUnknownDomain(t *testing.T) {
	e := gnssFix()
	e.Domain = "sonar"
	assert.Error(t, e.Validate())
}

func TestArtifactHash(t *testing.T) {
	e := gnssFix()
	e.ArtifactSHA256 = "abc"
	assert.Error(t, e.Validate())
	e.ArtifactID = "/x.ubx"
	e.ArtifactSHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	assert.NoError(t, e.Validate())
}

func TestNewLocatorKinds(t *testing.T) {
	e := gnssFix()
	e.Domain, e.Name, e.Format = "eoir", "misb0601.frame", "misb0601"
	e.Attributes = nil
	e.ArtifactID = "/v.ts"
	e.Locator = &contract.Locator{Kind: contract.FrameRange, Fields: map[string]any{"frame_start": int64(3), "box": "1,2,3,4"}}
	assert.NoError(t, e.Validate())
	e.Locator = &contract.Locator{Kind: contract.GridCell, Fields: map[string]any{"cell": "1,2"}}
	assert.Error(t, e.Validate())
}

func TestSchemaOneDomain(t *testing.T) {
	two := `{"event_name":"nmea0183.fix","time_unix_nano":0,"severity_number":9,"attributes":{"gnss.contract.version":"0.2","gnss.source.format":"nmea0183","gnss.source.id":"x","rf.contract.version":"0.2","rf.source.format":"vita49","rf.source.id":"y"},"body":{}}`
	assert.Error(t, vectortest.ValidateRecord([]byte(two)))
	oldRF := `{"event_name":"sigmf.capture","time_unix_nano":0,"severity_number":9,"attributes":{"rf.contract.version":"0.1","rf.source.format":"sigmf","rf.source.id":"x"},"body":{}}`
	assert.NoError(t, vectortest.ValidateRecord([]byte(oldRF)))
	gnssOld := `{"event_name":"nmea0183.fix","time_unix_nano":0,"severity_number":9,"attributes":{"gnss.contract.version":"0.1","gnss.source.format":"nmea0183","gnss.source.id":"x"},"body":{}}`
	assert.Error(t, vectortest.ValidateRecord([]byte(gnssOld)))
}

func TestRecordHash(t *testing.T) {
	ld, err := contract.Build(contract.Adapter{Name: "g", Version: "v", Scope: "s"}, []contract.Event{gnssFix()})
	require.NoError(t, err)
	lr := ld.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0)
	h1, err := contract.RecordHash(lr)
	require.NoError(t, err)
	assert.Len(t, h1, 64)
	lr.Attributes().PutStr("custody.sha256", h1)
	h2, _ := contract.RecordHash(lr)
	assert.Equal(t, h1, h2, "custody.* is left out of the hash")
	lr.SetObservedTimestamp(99)
	h3, _ := contract.RecordHash(lr)
	assert.Equal(t, h1, h3, "observed time is left out")
	lr.Body().Map().PutInt("quality", 2)
	h4, _ := contract.RecordHash(lr)
	assert.NotEqual(t, h1, h4)
}

func TestRecordHashKnownValue(t *testing.T) {
	// The canonical form Papyrus recomputes: compact JSON, sorted keys, no HTML escaping.
	lr := plog.NewLogRecord()
	lr.SetEventName("x.y")
	lr.SetTimestamp(5)
	lr.SetSeverityNumber(9)
	lr.Attributes().PutStr("a", "<&>")
	lr.Attributes().PutDouble("b", 2.5)
	lr.Attributes().PutInt("c", 2400000000)
	lr.Body().SetEmptyMap().PutStr("k", "v")
	h, err := contract.RecordHash(lr)
	require.NoError(t, err)
	// sha256 of {"event_name":"x.y","time_unix_nano":5,"severity_number":9,"attributes":{"a":"<&>","b":2.5,"c":2400000000},"body":{"k":"v"}}
	assert.Equal(t, "be14998908620c4fcd7068f2f30c49492d4e7b52172b44600dc3838a095e94c7", h)
}
