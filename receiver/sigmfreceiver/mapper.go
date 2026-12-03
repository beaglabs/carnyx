// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sigmfreceiver

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/carnyx/carnyx/contract"
	"github.com/carnyx/carnyx/formats/sigmf"
)

const formatName = "sigmf"

// seenSet holds the keys of metadata elements already emitted for one file.
// A key is "<kind>|<sha256 of compacted JSON>|<occurrence>", so elements are
// matched by content: inserting or removing one does not re-emit the others,
// and an edited element gets a new key and is emitted again.
type seenSet map[string]struct{}

type keyer struct{ n map[string]int }

func (k *keyer) key(kind string, raw json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		buf.Reset()
		buf.Write(raw)
	}
	sum := sha256.Sum256(buf.Bytes())
	h := kind + "|" + hex.EncodeToString(sum[:])
	k.n[h]++
	return fmt.Sprintf("%s|%d", h, k.n[h])
}

// mapMeta returns the events for elements of m not in seen, in the order
// recording, captures, annotations, plus the seen set for m.
//
// A capture's length is known only once the next capture starts; the dataset
// size is not used because a live recorder is still appending to it. So the
// last capture is emitted without sample_count, and emitted once more, with
// its final count, when a following capture closes it.
func mapMeta(metaPath string, m *sigmf.Meta, seen seenSet, now time.Time) ([]contract.Event, seenSet) {
	next := seenSet{}
	k := keyer{n: map[string]int{}}
	var out []contract.Event
	dataPath := m.DataPath(metaPath)

	base := func(name string, body map[string]any) contract.Event {
		return contract.Event{
			Name: name, Format: formatName, FormatVersion: m.Version(), SourceID: metaPath,
			ObservedTime: now, Body: body,
		}
	}
	fresh := func(key string) bool {
		next[key] = struct{}{}
		_, old := seen[key]
		return !old
	}

	if fresh(k.key("global", m.Raw.Global)) {
		e := base("sigmf.recording", m.Global)
		if len(m.Captures) > 0 {
			start, _ := sigmf.Int(m.Captures[0], "core:sample_start")
			e.SourceTime, _ = m.TimeAt(start)
		}
		out = append(out, e)
	}

	for i, c := range m.Captures {
		n, closed := m.CaptureCount(i, -1)
		state := "open"
		if closed {
			state = fmt.Sprintf("count=%d", n)
		}
		if !fresh(k.key("capture", m.Raw.Captures[i]) + "|" + state) {
			continue
		}
		start, _ := sigmf.Int(c, "core:sample_start")
		e := base("sigmf.capture", c)
		e.SourceTime, _ = m.TimeAt(start)
		fields := map[string]any{"sample_start": start}
		if closed {
			fields["sample_count"] = n
		}
		e.ArtifactID = dataPath
		e.Locator = &contract.Locator{Kind: contract.SampleRange, Fields: fields}
		out = append(out, e)
	}

	for i, a := range m.Annotations {
		if !fresh(k.key("annotation", m.Raw.Annotations[i])) {
			continue
		}
		start, _ := sigmf.Int(a, "core:sample_start")
		e := base("sigmf.annotation", a)
		e.SourceTime, _ = m.TimeAt(start)
		fields := map[string]any{"sample_start": start}
		if n, ok := sigmf.Int(a, "core:sample_count"); ok {
			fields["sample_count"] = n
		}
		e.ArtifactID = dataPath
		e.Locator = &contract.Locator{Kind: contract.SampleRange, Fields: fields}
		out = append(out, e)
	}
	return out, next
}
