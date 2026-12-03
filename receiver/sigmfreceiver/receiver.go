// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sigmfreceiver

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"

	"github.com/carnyx/carnyx/contract"
	"github.com/carnyx/carnyx/formats/sigmf"
)

type fileState struct {
	mod  time.Time
	size int64
	seen seenSet
}

type sigmfReceiver struct {
	cfg    *Config
	set    receiver.Settings
	next   consumer.Logs
	store  stateStore
	files  map[string]*fileState
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func newReceiver(set receiver.Settings, cfg *Config, next consumer.Logs) *sigmfReceiver {
	return &sigmfReceiver{cfg: cfg, set: set, next: next, files: map[string]*fileState{}}
}

func (r *sigmfReceiver) Start(ctx context.Context, host component.Host) error {
	store, err := openStore(ctx, host, r.cfg.Storage, r.set.ID)
	if err != nil {
		return err
	}
	r.store = store
	runCtx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.wg.Add(1)
	go r.run(runCtx)
	return nil
}

func (r *sigmfReceiver) Shutdown(ctx context.Context) error {
	if r.cancel != nil {
		r.cancel()
	}
	r.wg.Wait()
	return r.store.close(ctx)
}

func (r *sigmfReceiver) run(ctx context.Context) {
	defer r.wg.Done()
	t := time.NewTicker(r.cfg.PollInterval)
	defer t.Stop()
	first := true
	for {
		r.poll(ctx, first && r.cfg.StartAt == startEnd)
		first = false
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (r *sigmfReceiver) matches() []string {
	set := map[string]struct{}{}
	for _, p := range r.cfg.Include {
		m, err := filepath.Glob(p)
		if err != nil {
			continue
		}
		for _, f := range m {
			if !strings.HasSuffix(f, ".sigmf-meta") {
				continue
			}
			if abs, err := filepath.Abs(f); err == nil {
				set[abs] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// poll checks every matching file once. With seedOnly, current contents are
// recorded as seen without emitting.
func (r *sigmfReceiver) poll(ctx context.Context, seedOnly bool) {
	present := map[string]bool{}
	for _, path := range r.matches() {
		if ctx.Err() != nil {
			return
		}
		present[path] = true
		r.check(ctx, path, seedOnly)
	}
	for path := range r.files {
		if !present[path] {
			delete(r.files, path)
			if err := r.store.forget(ctx, path); err != nil {
				r.set.Logger.Warn("forget state", zap.String("file", path), zap.Error(err))
			}
		}
	}
}

func (r *sigmfReceiver) check(ctx context.Context, path string, seedOnly bool) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return
	}
	fs := r.files[path]
	if fs == nil {
		seen, err := r.store.load(ctx, path)
		if err != nil {
			r.set.Logger.Warn("load state", zap.String("file", path), zap.Error(err))
		}
		fs = &fileState{seen: seen}
		r.files[path] = fs
	} else if fs.mod.Equal(st.ModTime()) && fs.size == st.Size() {
		return
	}

	m, err := readMeta(path)
	if err != nil {
		// Likely mid-write: retry on the next poll without emitting.
		r.set.Logger.Debug("unreadable metadata, will retry", zap.String("file", path), zap.Error(err))
		return
	}
	dataSize := int64(-1)
	if ds, err := os.Stat(m.DataPath(path)); err == nil && !ds.IsDir() {
		dataSize = ds.Size()
	}
	events, next := mapMeta(path, m, dataSize, fs.seen, time.Now())
	if !seedOnly && len(events) > 0 {
		ld, err := contract.NewLogs(adapterName, adapterVersion, scopeName, events)
		if err != nil {
			r.set.Logger.Error("build logs", zap.String("file", path), zap.Error(err))
			return
		}
		if err := r.next.ConsumeLogs(ctx, ld); err != nil {
			// Not committed: the same events are retried on the next poll.
			r.set.Logger.Warn("consume logs failed, will retry", zap.String("file", path), zap.Error(err))
			return
		}
	}
	fs.mod, fs.size, fs.seen = st.ModTime(), st.Size(), next
	if err := r.store.save(ctx, path, next); err != nil {
		r.set.Logger.Warn("save state", zap.String("file", path), zap.Error(err))
	}
}

func readMeta(path string) (*sigmf.Meta, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return sigmf.Parse(f)
}
