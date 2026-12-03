#!/usr/bin/env python3
"""Follow Carnyx events back to the samples behind them.

Reads the OTLP JSON lines written by the demo Collector, lists every
vita49.context_change event, and for each one opens the SigMF recording its
locator names and reads the samples at rf.locator.sample_start.

Standard library only. Usage: open_event.py EVENTS_JSONL
"""
import json
import math
import struct
import sys


def value(v):
    """Decode an OTLP JSON AnyValue."""
    if "stringValue" in v:
        return v["stringValue"]
    if "intValue" in v:
        return int(v["intValue"])
    if "doubleValue" in v:
        return float(v["doubleValue"])
    if "boolValue" in v:
        return v["boolValue"]
    if "arrayValue" in v:
        return [value(x) for x in v["arrayValue"].get("values", [])]
    if "kvlistValue" in v:
        return {kv["key"]: value(kv.get("value", {})) for kv in v["kvlistValue"].get("values", [])}
    return None


def records(path):
    with open(path) as f:
        for line in f:
            if not line.strip():
                continue
            for rl in json.loads(line).get("resourceLogs", []):
                for sl in rl.get("scopeLogs", []):
                    for lr in sl.get("logRecords", []):
                        attrs = {kv["key"]: value(kv.get("value", {})) for kv in lr.get("attributes", [])}
                        yield lr.get("eventName", ""), attrs, value(lr.get("body", {})), int(lr.get("timeUnixNano", 0))


def read_samples(path, start, count=8):
    """Read ci16_le samples (I, Q int16 little-endian) starting at sample `start`."""
    with open(path, "rb") as f:
        f.seek(start * 4)
        raw = f.read(count * 4)
    return [complex(i, q) for i, q in struct.iter_unpack("<hh", raw)]


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    counts = {}
    changes = []
    for name, attrs, body, ts in records(sys.argv[1]):
        counts[name] = counts.get(name, 0) + 1
        if name == "vita49.context_change":
            changes.append((ts, attrs, body))

    print("Events received:")
    for name in sorted(counts):
        print(f"  {name:24} {counts[name]}")
    print()
    print("Retunes, and the samples each one points to:")
    if not changes:
        print("  none found")
        return 1
    for ts, attrs, body in sorted(changes, key=lambda c: c[0]):
        freq = body.get("fields", {}).get("rf_reference_frequency_hz")
        artifact = attrs.get("rf.artifact.id")
        start = attrs.get("rf.locator.sample_start")
        line = f"  stream {attrs.get('rf.source.id')}  {freq / 1e9:.3f} GHz"
        if artifact is None or start is None:
            print(line + "  (no locator)")
            continue
        try:
            samples = read_samples(artifact, start)
        except OSError as e:
            print(line + f"  sample {start}: cannot open {artifact}: {e}")
            continue
        if not samples:
            print(line + f"  sample {start}: past the end of {artifact}")
            continue
        rms = math.sqrt(sum(abs(s) ** 2 for s in samples) / len(samples))
        print(line + f"  -> {artifact} @ sample {start}: first I/Q {samples[0]}, RMS {rms:.0f}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
