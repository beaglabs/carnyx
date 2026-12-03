// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sim

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/carnyx/carnyx/formats/sigmf"
	"github.com/carnyx/carnyx/formats/vita49"
)

type capture struct {
	mu      sync.Mutex
	packets []vita49.Packet
	bad     int
}

func listen(t *testing.T) (string, *capture) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	require.NoError(t, pc.(*net.UDPConn).SetReadBuffer(8<<20))
	c := &capture{}
	go func() {
		buf := make([]byte, 65536)
		for {
			n, _, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			raw, err := vita49.Split(append([]byte(nil), buf[:n]...))
			c.mu.Lock()
			if err != nil {
				c.bad++
			}
			for _, r := range raw {
				p, err := vita49.Decode(r)
				if err != nil {
					c.bad++
					continue
				}
				c.packets = append(c.packets, p)
			}
			c.mu.Unlock()
		}
	}()
	t.Cleanup(func() { pc.Close() })
	return pc.LocalAddr().String(), c
}

func opts(target string) Options {
	return Options{
		Target: target, StreamID: 0x2a, SampleRate: 100_000, SamplesPerPacket: 1000,
		ContextEvery: 50 * time.Millisecond, RetuneEvery: 100 * time.Millisecond,
		Duration: 350 * time.Millisecond, Freqs: []float64{2.40e9, 2.45e9, 2.48e9},
	}
}

func contexts(t *testing.T, c *capture) []vita49.Context {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []vita49.Context
	for _, p := range c.packets {
		if p.Header.IsContext() {
			ctx, err := vita49.DecodeContext(p)
			require.NoError(t, err)
			out = append(out, ctx)
		}
	}
	return out
}

func TestSimEmitsDecodablePackets(t *testing.T) {
	addr, c := listen(t)
	st, err := Run(context.Background(), opts(addr))
	require.NoError(t, err)
	time.Sleep(100 * time.Millisecond)

	assert.Zero(t, c.bad)
	assert.Zero(t, st.SendErrors)
	assert.InDelta(t, 35, st.DataPackets, 3) // 100 packets/s for 350 ms
	ctxs := contexts(t, c)
	assert.GreaterOrEqual(t, len(ctxs), 4)
	for _, cx := range ctxs {
		assert.Contains(t, []float64{2.40e9, 2.45e9, 2.48e9}, cx.Fields["rf_reference_frequency_hz"])
		assert.Equal(t, 100_000.0, cx.Fields["sample_rate_hz"])
	}
	assert.EqualValues(t, 4, st.ContextChanges) // initial tune + retunes at 100, 200, 300 ms

	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.packets {
		assert.EqualValues(t, 0x2a, p.StreamID)
		_, ok := p.Time()
		assert.True(t, ok)
	}
}

func TestDataTimestampsFollowSamples(t *testing.T) {
	addr, c := listen(t)
	_, err := Run(context.Background(), opts(addr))
	require.NoError(t, err)
	time.Sleep(100 * time.Millisecond)
	c.mu.Lock()
	defer c.mu.Unlock()
	var prev time.Time
	for _, p := range c.packets {
		if !p.Header.IsData() {
			continue
		}
		ts, _ := p.Time()
		if !prev.IsZero() {
			assert.Equal(t, 10*time.Millisecond, ts.Sub(prev)) // 1000 samples at 100 kS/s
		}
		prev = ts
	}
}

func TestRecordingConsistent(t *testing.T) {
	addr, c := listen(t)
	o := opts(addr)
	o.RecordDir = t.TempDir()
	st, err := Run(context.Background(), o)
	require.NoError(t, err)
	time.Sleep(100 * time.Millisecond)

	f, err := os.Open(filepath.Join(o.RecordDir, "0x0000002a.sigmf-meta"))
	require.NoError(t, err)
	defer f.Close()
	m, err := sigmf.Parse(f)
	require.NoError(t, err)
	assert.Equal(t, "ci16_le", m.Global["core:datatype"])
	assert.Equal(t, "1.2.0", m.Version())
	assert.Equal(t, "vita49sim", m.Global["core:recorder"])
	rate, _ := m.SampleRate()
	assert.Equal(t, 100_000.0, rate)
	require.Len(t, m.Captures, int(st.ContextChanges))

	data, err := os.Stat(filepath.Join(o.RecordDir, "0x0000002a.sigmf-data"))
	require.NoError(t, err)
	assert.EqualValues(t, st.DataPackets*1000*4, data.Size())

	// Each capture's datetime equals the timestamp of the context packet that
	// announced the tune.
	c.mu.Lock()
	var tunes []time.Time
	for _, p := range c.packets {
		if !p.Header.IsContext() {
			continue
		}
		cx, err := vita49.DecodeContext(p)
		require.NoError(t, err)
		if cx.ChangeIndicator {
			ts, _ := p.Time()
			tunes = append(tunes, ts)
		}
	}
	c.mu.Unlock()
	require.Len(t, tunes, len(m.Captures))
	for i, capt := range m.Captures {
		dt, err := time.Parse(time.RFC3339Nano, capt["core:datetime"].(string))
		require.NoError(t, err)
		assert.True(t, tunes[i].Equal(dt), "capture %d: %s vs %s", i, dt, tunes[i])
		assert.Equal(t, o.Freqs[i%len(o.Freqs)], mustNumber(t, capt, "core:frequency"))
		start, _ := sigmf.Int(capt, "core:sample_start")
		assert.EqualValues(t, i*10_000, start) // retune every 100 ms = 10 000 samples
	}
}

func mustNumber(t *testing.T, m map[string]any, k string) float64 {
	v, ok := sigmf.Number(m, k)
	require.True(t, ok, k)
	return v
}

func TestPacketsPerSecondOverride(t *testing.T) {
	addr, _ := listen(t)
	o := opts(addr)
	o.PacketsPerSecond = 2000
	o.Duration = 200 * time.Millisecond
	st, err := Run(context.Background(), o)
	require.NoError(t, err)
	assert.InDelta(t, 400, st.DataPackets, 40)
}

func TestRunStopsOnCancel(t *testing.T) {
	addr, _ := listen(t)
	o := opts(addr)
	o.Duration = 0
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Run(ctx, o)
	assert.NoError(t, err)
	assert.Less(t, time.Since(start), time.Second)
}

func TestValidateOptions(t *testing.T) {
	o := opts("127.0.0.1:1")
	o.Freqs = nil
	_, err := Run(context.Background(), o)
	assert.Error(t, err)
	o = opts("127.0.0.1:1")
	o.SampleRate = 0
	_, err = Run(context.Background(), o)
	assert.Error(t, err)
}
