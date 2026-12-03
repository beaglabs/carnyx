// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package bench

import (
	"io"
	"math"
	"net/http"
	"slices"
	"sync"
	"time"

	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
)

// Stats summarizes latencies with nearest-rank percentiles.
type Stats struct {
	Count         int
	P50, P95, P99 time.Duration
	Max           time.Duration
}

// Summarize computes Stats; it does not modify d.
func Summarize(d []time.Duration) Stats {
	if len(d) == 0 {
		return Stats{}
	}
	s := slices.Clone(d)
	slices.Sort(s)
	rank := func(p float64) time.Duration {
		i := int(math.Ceil(p/100*float64(len(s)))) - 1
		return s[max(i, 0)]
	}
	return Stats{Count: len(s), P50: rank(50), P95: rank(95), P99: rank(99), Max: s[len(s)-1]}
}

// Sink is an OTLP/HTTP logs endpoint (POST /v1/logs, protobuf) that records,
// per rf.source.id, the latency of every vita49.context_change: receive time
// minus the record's source Timestamp.
type Sink struct {
	mu  sync.Mutex
	lat map[string][]time.Duration
}

// NewSink returns an empty sink.
func NewSink() *Sink { return &Sink{lat: map[string][]time.Duration{}} }

// ServeHTTP implements http.Handler.
func (s *Sink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req := plogotlp.NewExportRequest()
	if err := req.UnmarshalProto(body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	for _, rl := range req.Logs().ResourceLogs().All() {
		for _, sl := range rl.ScopeLogs().All() {
			for _, lr := range sl.LogRecords().All() {
				if lr.EventName() != "vita49.context_change" || lr.Timestamp() == 0 {
					continue
				}
				id, _ := lr.Attributes().Get("rf.source.id")
				s.lat[id.Str()] = append(s.lat[id.Str()], now.Sub(lr.Timestamp().AsTime()))
			}
		}
	}
	s.mu.Unlock()
	resp, _ := plogotlp.NewExportResponse().MarshalProto()
	w.Header().Set("Content-Type", "application/x-protobuf")
	_, _ = w.Write(resp)
}

// Stats returns the latency summary for one source.
func (s *Sink) Stats(sourceID string) Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Summarize(s.lat[sourceID])
}
