// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package rx

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"time"

	"go.uber.org/zap"

	"github.com/beaglabs/carnyx/internal/feed"
)

// WatchFiles is a Producer that reports, every poll, each file matching the
// patterns as a chunk from "<scheme>://<path>" with no bytes and Offset =
// its size, and once with Offset -1 after it disappears. The mapper reads
// the files itself.
func WatchFiles(scheme string, patterns []string, every time.Duration) Producer {
	return func(ctx context.Context, log *zap.Logger, out chan<- feed.Chunk) {
		seen := map[string]bool{}
		t := time.NewTicker(every)
		defer t.Stop()
		send := func(c feed.Chunk) bool {
			select {
			case out <- c:
				return true
			case <-ctx.Done():
				return false
			}
		}
		for {
			now := time.Now()
			present := map[string]bool{}
			var paths []string
			for _, p := range patterns {
				m, err := filepath.Glob(p)
				if err != nil {
					log.Warn("bad pattern", zap.String("pattern", p), zap.Error(err))
				}
				paths = append(paths, m...)
			}
			sort.Strings(paths)
			for _, path := range paths {
				st, err := os.Stat(path)
				if err != nil || st.IsDir() || present[path] {
					continue
				}
				present[path], seen[path] = true, true
				if !send(feed.Chunk{From: scheme + "://" + path, At: now, Offset: st.Size()}) {
					return
				}
			}
			for path := range seen {
				if !present[path] {
					delete(seen, path)
					if !send(feed.Chunk{From: scheme + "://" + path, At: now, Offset: -1}) {
						return
					}
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}
}
