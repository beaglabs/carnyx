// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package custodyprocessor

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/processor/processortest"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/internal/custody"
)

func logs(t *testing.T, n int) plog.Logs {
	var evs []contract.Event
	for i := range n {
		evs = append(evs, contract.Event{Domain: "gnss", Name: "nmea0183.fix", Format: "nmea0183", SourceID: "gps",
			SourceTime: time.Unix(int64(i), 0), ObservedTime: time.Now(), Body: map[string]any{"n": int64(i)}})
	}
	ld, err := contract.Build(contract.Adapter{Name: "a", Version: "v", Scope: "s"}, evs)
	require.NoError(t, err)
	return ld
}

func records(ld plog.Logs) []plog.LogRecord {
	var out []plog.LogRecord
	for _, rl := range ld.ResourceLogs().All() {
		for _, sl := range rl.ScopeLogs().All() {
			for _, lr := range sl.LogRecords().All() {
				out = append(out, lr)
			}
		}
	}
	return out
}

func str(lr plog.LogRecord, k string) string {
	v, _ := lr.Attributes().Get(k)
	return v.Str()
}

func TestChainAcrossBatches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key.pem")
	priv, err := custody.WriteKey(path)
	require.NoError(t, err)
	pub := priv.Public().(ed25519.PublicKey)

	sink := &consumertest.LogsSink{}
	f := NewFactory()
	cfg := &Config{KeyFile: path}
	require.NoError(t, cfg.Validate())
	p, err := f.CreateLogs(context.Background(), processortest.NewNopSettings(componentType), cfg, sink)
	require.NoError(t, err)
	require.NoError(t, p.Start(context.Background(), componenttest.NewNopHost()))
	require.NoError(t, p.ConsumeLogs(context.Background(), logs(t, 2)))
	require.NoError(t, p.ConsumeLogs(context.Background(), logs(t, 1)))
	require.NoError(t, p.Shutdown(context.Background()))

	var all []plog.LogRecord
	for _, ld := range sink.AllLogs() {
		all = append(all, records(ld)...)
	}
	require.Len(t, all, 3)
	prev := ""
	for i, lr := range all {
		sha := str(lr, "custody.sha256")
		want, err := contract.RecordHash(lr)
		require.NoError(t, err)
		assert.Equal(t, want, sha, "record %d hash", i)
		assert.Equal(t, prev, str(lr, "custody.prev_sha256"), "record %d chains to the one before", i)
		sig, err := base64.StdEncoding.DecodeString(str(lr, "custody.signature"))
		require.NoError(t, err)
		assert.True(t, ed25519.Verify(pub, custody.Message(sha, prev), sig), "record %d signature", i)
		assert.Equal(t, custody.KeyID(pub), str(lr, "custody.key_id"))
		prev = sha
	}
}

func TestEditIsDetectable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key.pem")
	priv, err := custody.WriteKey(path)
	require.NoError(t, err)
	s := newSigner(priv)
	ld, _ := s.process(context.Background(), logs(t, 1))
	lr := records(ld)[0]
	lr.Body().Map().PutInt("n", 99)
	h, _ := contract.RecordHash(lr)
	assert.NotEqual(t, h, str(lr, "custody.sha256"))
}

func TestConfigNeedsKey(t *testing.T) {
	assert.Error(t, (&Config{}).Validate())
	_, err := NewFactory().CreateLogs(context.Background(), processortest.NewNopSettings(componentType), &Config{KeyFile: "/nope.pem"}, &consumertest.LogsSink{})
	assert.Error(t, err)
}
