# Carnyx demo

Runs entirely on your machine with no containers. You need Go and Python 3 (standard library only).

```sh
make demo
```

The demo does the following:

1. Builds the Carnyx Collector (`make dist`) if it isn't built yet.
2. Starts it with [`collector.yaml`](collector.yaml), which has the `vita49` receiver on UDP 4991 and the `sigmf` receiver watching `demo/out/recordings/`. Logs go to `demo/out/events.jsonl` (OTLP JSON, one export per line) and briefly to the console.
3. Runs `vita49sim` for 16 seconds. It streams VITA 49 at 1 MS/s, retunes every 5 s across 2.40 / 2.45 / 2.48 GHz, and records the same samples as a SigMF recording.
4. Runs [`open_event.py`](open_event.py), which lists the events received. For every `vita49.context_change` it opens the file named by `rf.artifact.id` at `rf.locator.sample_start` and reads the samples there.

Expected output (paths shortened):

```
Events received:
  sigmf.capture            7
  sigmf.recording          1
  vita49.context_change    4
  vita49.stream_summary    17

Retunes, and the samples each one points to:
  stream 0x0000002a  2.400 GHz  -> …/0x0000002a.sigmf-data @ sample 0: first I/Q (8000+0j), RMS 8000
  stream 0x0000002a  2.450 GHz  -> …/0x0000002a.sigmf-data @ sample 5000000: …
  stream 0x0000002a  2.480 GHz  -> …/0x0000002a.sigmf-data @ sample 10000000: …
  stream 0x0000002a  2.400 GHz  -> …/0x0000002a.sigmf-data @ sample 15000000: …
```

Each retune happens 5 s × 1 MS/s = 5,000,000 samples after the previous one. The
`sigmf.capture` events for the same recording carry the same sample offsets.
There are 7 of them: each capture is reported when it starts, then once
more with its final `sample_count` when the next capture closes it. The capture
still being recorded at the end has no count.

Set `DEMO_SECONDS=30` to run longer. To send the events to a real backend,
add an `otlp` or `otlphttp` exporter to `collector.yaml`. Both are built into
the distribution.
