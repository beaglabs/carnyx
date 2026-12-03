// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package rx is the shared body of the stream receivers: it reads feeds,
// hands every chunk and a periodic tick to one mapper goroutine, and sends
// what the mapper returns down the pipeline.
package rx

import (
	"context"
	"sync"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/internal/feed"
)

// Mapper turns chunks into events. Calls are serialized.
type Mapper interface {
	Chunk(c feed.Chunk) []contract.Event
	Tick(now time.Time) []contract.Event
	// AddDropped counts events the pipeline refused, for the next summary.
	AddDropped(n int)
}

// Producer reads a source of its own (a watched directory, say) into out.
type Producer func(ctx context.Context, log *zap.Logger, out chan<- feed.Chunk)

// Receiver runs feeds and producers into a mapper.
type Receiver struct {
	Set       receiver.Settings
	Adapter   contract.Adapter
	Feeds     []feed.Config
	Producers []Producer
	Interval  time.Duration
	Mapper    Mapper
	Next      consumer.Logs

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// Start launches the readers and the mapper goroutine.
func (r *Receiver) Start(context.Context, component.Host) error {
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	ch := make(chan feed.Chunk, 1024)
	for _, f := range r.Feeds {
		r.wg.Add(1)
		go func() { defer r.wg.Done(); feed.Run(ctx, f, r.Set.Logger, ch) }()
	}
	for _, p := range r.Producers {
		r.wg.Add(1)
		go func() { defer r.wg.Done(); p(ctx, r.Set.Logger, ch) }()
	}
	r.wg.Add(1)
	go r.process(ctx, ch)
	return nil
}

// Shutdown stops everything and waits.
func (r *Receiver) Shutdown(context.Context) error {
	if r.cancel != nil {
		r.cancel()
	}
	r.wg.Wait()
	return nil
}

func (r *Receiver) process(ctx context.Context, ch <-chan feed.Chunk) {
	defer r.wg.Done()
	t := time.NewTicker(r.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case c := <-ch:
			r.emit(ctx, r.Mapper.Chunk(c))
		case now := <-t.C:
			r.emit(ctx, r.Mapper.Tick(now))
		}
	}
}

func (r *Receiver) emit(ctx context.Context, events []contract.Event) {
	if len(events) == 0 {
		return
	}
	ld, err := contract.Build(r.Adapter, events)
	if err == nil {
		err = r.Next.ConsumeLogs(ctx, ld)
	}
	if err != nil {
		r.Mapper.AddDropped(len(events))
		r.Set.Logger.Warn("dropped events", zap.Int("count", len(events)), zap.Error(err))
	}
}
