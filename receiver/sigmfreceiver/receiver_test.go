// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sigmfreceiver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/extension/xextension/storage"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/receiver"
	"go.opentelemetry.io/collector/receiver/receivertest"
)

const oneAnnotation = `{"global":{"core:datatype":"ci16_le","core:sample_rate":1000,"core:version":"1.2.0"},
"captures":[{"core:sample_start":0,"core:datetime":"2026-01-01T00:00:00Z"}],
"annotations":[{"core:sample_start":10,"core:label":"a"}]}`

const twoAnnotations = `{"global":{"core:datatype":"ci16_le","core:sample_rate":1000,"core:version":"1.2.0"},
"captures":[{"core:sample_start":0,"core:datetime":"2026-01-01T00:00:00Z"}],
"annotations":[{"core:sample_start":10,"core:label":"a"},{"core:sample_start":20,"core:label":"b"}]}`

func testCfg(dir string) *Config {
	c := NewFactory().CreateDefaultConfig().(*Config)
	c.Include = []string{filepath.Join(dir, "*.sigmf-meta")}
	c.PollInterval = 100 * time.Millisecond
	return c
}

func start(t *testing.T, cfg *Config, next consumer.Logs, host component.Host) receiver.Logs {
	t.Helper()
	f := NewFactory()
	r, err := f.CreateLogs(context.Background(), receivertest.NewNopSettings(f.Type()), cfg, next)
	require.NoError(t, err)
	require.NoError(t, r.Start(context.Background(), host))
	t.Cleanup(func() { _ = r.Shutdown(context.Background()) })
	return r
}

// write replaces the file atomically-enough for tests and bumps mtime so a
// rewrite within the same clock tick is still noticed.
func write(t *testing.T, path, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(body), 0o644))
	bump := time.Now().Add(time.Duration(len(body)) * time.Millisecond)
	require.NoError(t, os.Chtimes(path, bump, bump))
}

func eventNames(sink *consumertest.LogsSink) []string {
	var out []string
	for _, ld := range sink.AllLogs() {
		for _, rl := range ld.ResourceLogs().All() {
			for _, sl := range rl.ScopeLogs().All() {
				for _, lr := range sl.LogRecords().All() {
					out = append(out, lr.EventName())
				}
			}
		}
	}
	return out
}

func waitPolls(n int) { time.Sleep(time.Duration(n) * 120 * time.Millisecond) }

func TestEmitsOnNewFile(t *testing.T) {
	dir := t.TempDir()
	sink := new(consumertest.LogsSink)
	start(t, testCfg(dir), sink, componenttest.NewNopHost())
	write(t, filepath.Join(dir, "a.sigmf-meta"), oneAnnotation)
	assert.Eventually(t, func() bool { return sink.LogRecordCount() == 3 }, 3*time.Second, 20*time.Millisecond)
	assert.Equal(t, []string{"sigmf.recording", "sigmf.capture", "sigmf.annotation"}, eventNames(sink))

	rl := sink.AllLogs()[0].ResourceLogs().At(0)
	v, _ := rl.Resource().Attributes().Get("rf.adapter.name")
	assert.Equal(t, "sigmfreceiver", v.Str())
}

func TestIgnoresOtherFiles(t *testing.T) {
	dir := t.TempDir()
	sink := new(consumertest.LogsSink)
	cfg := testCfg(dir)
	cfg.Include = []string{filepath.Join(dir, "*")}
	start(t, cfg, sink, componenttest.NewNopHost())
	write(t, filepath.Join(dir, "a.sigmf-data"), "xxxx")
	write(t, filepath.Join(dir, "notes.json"), oneAnnotation)
	waitPolls(3)
	assert.Zero(t, sink.LogRecordCount())
}

func TestAppendEmitsOnlyNew(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.sigmf-meta")
	write(t, p, oneAnnotation)
	sink := new(consumertest.LogsSink)
	start(t, testCfg(dir), sink, componenttest.NewNopHost())
	require.Eventually(t, func() bool { return sink.LogRecordCount() == 3 }, 3*time.Second, 20*time.Millisecond)
	write(t, p, twoAnnotations)
	require.Eventually(t, func() bool { return sink.LogRecordCount() == 4 }, 3*time.Second, 20*time.Millisecond)
	waitPolls(3)
	assert.Equal(t, 4, sink.LogRecordCount())
}

func TestPartialMetaRetried(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.sigmf-meta")
	sink := new(consumertest.LogsSink)
	start(t, testCfg(dir), sink, componenttest.NewNopHost())
	write(t, p, oneAnnotation[:len(oneAnnotation)/2])
	waitPolls(3)
	assert.Zero(t, sink.LogRecordCount())
	write(t, p, oneAnnotation)
	require.Eventually(t, func() bool { return sink.LogRecordCount() == 3 }, 3*time.Second, 20*time.Millisecond)
	waitPolls(3)
	assert.Equal(t, 3, sink.LogRecordCount())
}

func TestStartAtEnd(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.sigmf-meta")
	write(t, p, oneAnnotation)
	cfg := testCfg(dir)
	cfg.StartAt = "end"
	sink := new(consumertest.LogsSink)
	start(t, cfg, sink, componenttest.NewNopHost())
	waitPolls(3)
	assert.Zero(t, sink.LogRecordCount())
	write(t, p, twoAnnotations)
	require.Eventually(t, func() bool { return sink.LogRecordCount() == 1 }, 3*time.Second, 20*time.Millisecond)
	assert.Equal(t, []string{"sigmf.annotation"}, eventNames(sink))
}

func TestStartAtEndStillEmitsNewFiles(t *testing.T) {
	dir := t.TempDir()
	cfg := testCfg(dir)
	cfg.StartAt = "end"
	sink := new(consumertest.LogsSink)
	start(t, cfg, sink, componenttest.NewNopHost())
	waitPolls(2)
	write(t, filepath.Join(dir, "new.sigmf-meta"), oneAnnotation)
	require.Eventually(t, func() bool { return sink.LogRecordCount() == 3 }, 3*time.Second, 20*time.Millisecond)
}

func TestConsumerErrorRetries(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.sigmf-meta"), oneAnnotation)
	sink := new(consumertest.LogsSink)
	var calls atomic.Int32
	next, err := consumer.NewLogs(func(ctx context.Context, ld plog.Logs) error {
		if calls.Add(1) == 1 {
			return errors.New("backend down")
		}
		return sink.ConsumeLogs(ctx, ld)
	})
	require.NoError(t, err)
	start(t, testCfg(dir), next, componenttest.NewNopHost())
	require.Eventually(t, func() bool { return sink.LogRecordCount() == 3 }, 3*time.Second, 20*time.Millisecond)
	waitPolls(3)
	assert.Equal(t, 3, sink.LogRecordCount())
}

func TestRemovedFileForgotten(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.sigmf-meta")
	write(t, p, oneAnnotation)
	sink := new(consumertest.LogsSink)
	start(t, testCfg(dir), sink, componenttest.NewNopHost())
	require.Eventually(t, func() bool { return sink.LogRecordCount() == 3 }, 3*time.Second, 20*time.Millisecond)
	require.NoError(t, os.Remove(p))
	waitPolls(2)
	write(t, p, oneAnnotation)
	require.Eventually(t, func() bool { return sink.LogRecordCount() == 6 }, 3*time.Second, 20*time.Millisecond)
}

// memStorage is an in-memory storage extension.
type memStorage struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (m *memStorage) Start(context.Context, component.Host) error { return nil }
func (m *memStorage) Shutdown(context.Context) error              { return nil }
func (m *memStorage) GetClient(context.Context, component.Kind, component.ID, string) (storage.Client, error) {
	return &memClient{m}, nil
}

type memClient struct{ s *memStorage }

func (c *memClient) Get(_ context.Context, k string) ([]byte, error) {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.s.data[k], nil
}

func (c *memClient) Set(_ context.Context, k string, v []byte) error {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	c.s.data[k] = v
	return nil
}

func (c *memClient) Delete(_ context.Context, k string) error {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	delete(c.s.data, k)
	return nil
}

func (c *memClient) Batch(ctx context.Context, ops ...*storage.Operation) error {
	for _, op := range ops {
		var err error
		switch op.Type {
		case storage.Get:
			op.Value, err = c.Get(ctx, op.Key)
		case storage.Set:
			err = c.Set(ctx, op.Key, op.Value)
		case storage.Delete:
			err = c.Delete(ctx, op.Key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *memClient) Close(context.Context) error { return nil }

type hostWith map[component.ID]component.Component

func (h hostWith) GetExtensions() map[component.ID]component.Component { return h }

func TestStatePersisted(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.sigmf-meta"), oneAnnotation)
	id := component.MustNewID("file_storage")
	host := hostWith{id: &memStorage{data: map[string][]byte{}}}
	cfg := testCfg(dir)
	cfg.Storage = &id

	sink := new(consumertest.LogsSink)
	f := NewFactory()
	r, err := f.CreateLogs(context.Background(), receivertest.NewNopSettings(f.Type()), cfg, sink)
	require.NoError(t, err)
	require.NoError(t, r.Start(context.Background(), host))
	require.Eventually(t, func() bool { return sink.LogRecordCount() == 3 }, 3*time.Second, 20*time.Millisecond)
	require.NoError(t, r.Shutdown(context.Background()))

	sink2 := new(consumertest.LogsSink)
	start(t, cfg, sink2, host)
	waitPolls(3)
	assert.Zero(t, sink2.LogRecordCount())
}

func TestMissingStorageExtensionFailsStart(t *testing.T) {
	id := component.MustNewID("file_storage")
	cfg := testCfg(t.TempDir())
	cfg.Storage = &id
	f := NewFactory()
	r, err := f.CreateLogs(context.Background(), receivertest.NewNopSettings(f.Type()), cfg, new(consumertest.LogsSink))
	require.NoError(t, err)
	assert.Error(t, r.Start(context.Background(), componenttest.NewNopHost()))
}

func TestShutdownStopsPolling(t *testing.T) {
	dir := t.TempDir()
	sink := new(consumertest.LogsSink)
	f := NewFactory()
	r, err := f.CreateLogs(context.Background(), receivertest.NewNopSettings(f.Type()), testCfg(dir), sink)
	require.NoError(t, err)
	require.NoError(t, r.Start(context.Background(), componenttest.NewNopHost()))
	require.NoError(t, r.Shutdown(context.Background()))
	write(t, filepath.Join(dir, "a.sigmf-meta"), oneAnnotation)
	waitPolls(3)
	assert.Zero(t, sink.LogRecordCount())
}

func TestShutdownWithoutStart(t *testing.T) {
	f := NewFactory()
	r, err := f.CreateLogs(context.Background(), receivertest.NewNopSettings(f.Type()), testCfg(t.TempDir()), new(consumertest.LogsSink))
	require.NoError(t, err)
	assert.NoError(t, r.Shutdown(context.Background()))
}
