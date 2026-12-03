// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

// Package sim simulates a radio that streams VITA 49 over UDP: data packets
// carrying a ci16 tone, periodic context packets, and retunes across a list
// of frequencies. It can also record the same samples as a SigMF recording
// whose captures line up exactly with the retunes.
package sim

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"time"

	"github.com/carnyx/carnyx/formats/vita49"
)

// Options configures a run.
type Options struct {
	Target           string // UDP host:port
	StreamID         uint32
	SampleRate       float64 // samples per second
	SamplesPerPacket int
	ContextEvery     time.Duration
	RetuneEvery      time.Duration // 0 disables retuning
	Duration         time.Duration // 0 runs until ctx is done
	Freqs            []float64     // RF frequencies, cycled on each retune
	RecordDir        string        // write <stream_id>.sigmf-{meta,data} here when set
	// PacketsPerSecond, when > 0, paces data packets at this rate instead of
	// SampleRate/SamplesPerPacket (for benchmarks). Timestamps follow the
	// packet rate; recording is not allowed in this mode.
	PacketsPerSecond int
}

// Stats counts what a run sent.
type Stats struct {
	DataPackets    int64
	ContextPackets int64
	// ContextChanges counts tunes (the first one plus each retune): every one
	// of them should produce a vita49.context_change event.
	ContextChanges int64
	SendErrors     int64
}

func (o Options) validate() error {
	var errs []error
	if o.SampleRate <= 0 {
		errs = append(errs, errors.New("sample rate must be positive"))
	}
	if o.SamplesPerPacket <= 0 || o.SamplesPerPacket*4 > 60000 {
		errs = append(errs, errors.New("samples per packet must be between 1 and 15000"))
	}
	if len(o.Freqs) == 0 {
		errs = append(errs, errors.New("at least one frequency is required"))
	}
	if o.ContextEvery <= 0 {
		errs = append(errs, errors.New("context interval must be positive"))
	}
	if o.PacketsPerSecond > 0 && o.RecordDir != "" {
		errs = append(errs, errors.New("recording needs sample-rate pacing; unset packets per second"))
	}
	return errors.Join(errs...)
}

// StreamName formats a stream ID the way rf.source.id does.
func StreamName(id uint32) string { return fmt.Sprintf("0x%08x", id) }

const toneLen = 100

// tone is one period of a complex tone at SampleRate/100, amplitude 8000.
var tone = func() [toneLen][2]int16 {
	var t [toneLen][2]int16
	for k := range t {
		ph := 2 * math.Pi * float64(k) / toneLen
		t[k] = [2]int16{int16(8000 * math.Cos(ph)), int16(8000 * math.Sin(ph))}
	}
	return t
}()

// Run streams until Duration of simulated time has been sent or ctx ends.
func Run(ctx context.Context, o Options) (Stats, error) {
	var st Stats
	if err := o.validate(); err != nil {
		return st, err
	}
	conn, err := net.Dial("udp", o.Target)
	if err != nil {
		return st, err
	}
	defer conn.Close()

	period := float64(o.SamplesPerPacket) / o.SampleRate
	if o.PacketsPerSecond > 0 {
		period = 1 / float64(o.PacketsPerSecond)
	}
	start := time.Now().UTC().Round(0).Truncate(time.Microsecond)
	at := func(i int64) time.Duration { return time.Duration(math.Round(float64(i) * period * 1e9)) }

	var rec *recorder
	if o.RecordDir != "" {
		if rec, err = newRecorder(o.RecordDir, StreamName(o.StreamID), o.SampleRate); err != nil {
			return st, err
		}
		defer rec.close()
	}

	var dataCount, ctxCount uint8
	send := func(b []byte) {
		if _, err := conn.Write(b); err != nil {
			st.SendErrors++
		}
	}
	sendContext := func(ts time.Time, freq float64, change bool) error {
		payload, err := vita49.EncodeContextPayload(vita49.Context{ChangeIndicator: change, Fields: map[string]any{
			"bandwidth_hz":              0.8 * o.SampleRate,
			"rf_reference_frequency_hz": freq,
			"reference_level_dbm":       -20.0,
			"sample_rate_hz":            o.SampleRate,
		}})
		if err != nil {
			return err
		}
		b, err := vita49.Encode(packet(vita49.IFContext, o.StreamID, ctxCount, ts, payload))
		if err != nil {
			return err
		}
		ctxCount++
		st.ContextPackets++
		send(b)
		return nil
	}

	payload := make([]byte, o.SamplesPerPacket*4)
	var fileBuf []byte
	if rec != nil {
		fileBuf = make([]byte, o.SamplesPerPacket*4)
	}
	tuneIdx := 0
	var nextContext, nextRetune time.Duration
	for i := int64(0); ; i++ {
		offset := at(i)
		if o.Duration > 0 && offset >= o.Duration {
			break
		}
		if wait := time.Until(start.Add(offset)); wait > 0 {
			select {
			case <-ctx.Done():
				return st, nil
			case <-time.After(wait):
			}
		} else if ctx.Err() != nil {
			return st, nil
		}
		ts := start.Add(offset)
		sample := i * int64(o.SamplesPerPacket)

		switch {
		case i == 0 || (o.RetuneEvery > 0 && offset >= nextRetune):
			if i > 0 {
				tuneIdx++
			}
			freq := o.Freqs[tuneIdx%len(o.Freqs)]
			if rec != nil {
				if err := rec.addCapture(sample, freq, ts); err != nil {
					return st, err
				}
			}
			if err := sendContext(ts, freq, true); err != nil {
				return st, err
			}
			st.ContextChanges++
			nextRetune = offset + o.RetuneEvery
			nextContext = offset + o.ContextEvery
		case offset >= nextContext:
			if err := sendContext(ts, o.Freqs[tuneIdx%len(o.Freqs)], false); err != nil {
				return st, err
			}
			nextContext = offset + o.ContextEvery
		}

		for j := range o.SamplesPerPacket {
			s := tone[(sample+int64(j))%toneLen]
			binary.BigEndian.PutUint16(payload[4*j:], uint16(s[0]))
			binary.BigEndian.PutUint16(payload[4*j+2:], uint16(s[1]))
			if fileBuf != nil {
				binary.LittleEndian.PutUint16(fileBuf[4*j:], uint16(s[0]))
				binary.LittleEndian.PutUint16(fileBuf[4*j+2:], uint16(s[1]))
			}
		}
		b, err := vita49.Encode(packet(vita49.IFData, o.StreamID, dataCount, ts, payload))
		if err != nil {
			return st, err
		}
		dataCount++
		st.DataPackets++
		send(b)
		if rec != nil {
			if err := rec.writeSamples(fileBuf); err != nil {
				return st, err
			}
		}
	}
	return st, nil
}

func packet(t vita49.PacketType, sid uint32, count uint8, ts time.Time, payload []byte) vita49.Packet {
	return vita49.Packet{
		Header:   vita49.Header{Type: t, TSI: vita49.TSIUTC, TSF: vita49.TSFRealTime, Count: count & 0xF},
		StreamID: sid, HasStreamID: true,
		IntegerTS:    uint32(ts.Unix()),
		FractionalTS: uint64(ts.Nanosecond()) * 1000,
		Payload:      payload,
	}
}
