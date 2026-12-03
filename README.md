<div align="center">

# Carnyx

**Put your signal, spectrum and EW data where the rest of your telemetry already lives.**

Carnyx is an open set of OpenTelemetry Collector receivers for the specialized
formats that observability stacks can't read. Each source becomes OTLP logs in
the backend you already run, and every event points back to the exact original
data behind it. VITA 49 streams and SigMF recordings are supported today. The
shared contract is built for the formats that come next.

[![CI](https://github.com/beaglabs/carnyx/actions/workflows/ci.yaml/badge.svg)](https://github.com/beaglabs/carnyx/actions/workflows/ci.yaml)
![Status: alpha](https://img.shields.io/badge/status-alpha-orange)
![Contract: rf.* v0.1](https://img.shields.io/badge/contract-rf.*%20v0.1-blue)
![Go 1.26+](https://img.shields.io/badge/go-1.26%2B-00ADD8)
[![License: MIT](https://img.shields.io/badge/license-MIT-green)](LICENSE)

[Try the demo](#try-it-in-two-minutes) · [What an event looks like](#what-an-event-looks-like) · [Configuration](#configuration) · [The contract](#the-rf-contract) · [Benchmark](#benchmark)

</div>

---

## Why Carnyx

Signal data lives in its own world: packet streams, recordings, HDF5 arrays,
pulse descriptor words, spectrum assignment records, threat-intel feeds. Your
dashboards, alerts and search run on OpenTelemetry. Today those don't meet. When
a source changes state or starts dropping data at 03:14, nothing in your
logging stack knows.

Carnyx closes that gap without moving the heavy data anywhere:

- **Events go to your backend, not the payloads.** State changes, stream health
  and metadata become OTLP logs. Samples, arrays and raw packets stay in their
  native formats.
- **Every event leads back to the data.** A locator tells you exactly where to
  look: a sample range, a packet index, a byte range, an HDF5 dataset path, a
  record ID or a time range.
- **No code for the basic case.** It's a Collector distribution: edit YAML and
  run it. Batching, retries and every OTLP exporter come built in.
- **One query shape for every format.** All receivers share the
  [`rf.*` contract](spec/contract.md), so `rf.source.format`, `rf.source.id` and
  `rf.artifact.id` mean the same thing whatever produced the event.
- **Safe at high rates.** High-rate feeds are summarized per source per interval,
  never logged one record at a time.

### Supported today, designed for more

| Status | Formats |
|---|---|
| Shipped | VITA 49 (live UDP), SigMF (recordings) |
| Contract ready, adapter not built yet | HDF5, PCAP, PDW, SMADEF-XML, SSRF, JRFL, USMTF, STIX/TAXII, EWIRDB/CED |

## How it works

```mermaid
flowchart LR
    R["Live source<br/>VITA 49 over UDP"] --> V["vita49 receiver"]
    F["Recordings<br/>.sigmf-meta + .sigmf-data"] --> S["sigmf receiver"]
    subgraph C["carnyx-otelcol (OpenTelemetry Collector)"]
        V --> P["batch / resource"]
        S --> P
    end
    P --> B["Your backend<br/>OTLP, file, debug…"]
    B -. "rf.artifact.id + rf.locator.*" .-> F
```

| Receiver | Reads | Emits |
|---|---|---|
| `vita49` | VITA 49.0 / 49.2 packets over UDP (unicast or multicast) | `vita49.context_change` · `vita49.stream_summary` · `vita49.decode_error` |
| `sigmf` | SigMF 1.x recordings in watched directories, including ones still being written | `sigmf.recording` · `sigmf.capture` · `sigmf.annotation` |

## Try it in two minutes

You need Go 1.26+ and Python 3. Docker isn't needed.

```sh
git clone https://github.com/beaglabs/carnyx && cd carnyx
make demo
```

The demo builds the Collector, starts a simulated radio that retunes every
5 seconds while recording itself to SigMF, and collects the events. Then it
follows each retune event back into the recording. Real output:

```text
Events received:
  sigmf.capture            7
  sigmf.recording          1
  vita49.context_change    4
  vita49.stream_summary    17

Retunes, and the samples each one points to:
  stream 0x0000002a  2.400 GHz  -> demo/out/recordings/0x0000002a.sigmf-data @ sample 0: first I/Q (8000+0j), RMS 8000
  stream 0x0000002a  2.450 GHz  -> demo/out/recordings/0x0000002a.sigmf-data @ sample 5000000: first I/Q (8000+0j), RMS 8000
  stream 0x0000002a  2.480 GHz  -> demo/out/recordings/0x0000002a.sigmf-data @ sample 10000000: first I/Q (8000+0j), RMS 8000
  stream 0x0000002a  2.400 GHz  -> demo/out/recordings/0x0000002a.sigmf-data @ sample 15000000: first I/Q (8000+0j), RMS 8000
```

See [`demo/README.md`](demo/README.md) for the walkthrough and how to point it at
your own backend.

### Run it yourself

```sh
make dist                                               # builds ./dist/carnyx-otelcol
./dist/carnyx-otelcol --config distribution/config.yaml
make sim ARGS="-record ./recordings"                    # in a second terminal
```

The distribution also includes the `otlp` and `syslog` receivers, the `batch`
and `resource` processors, the `debug`, `otlp`, `otlphttp` and `file`
exporters, and the `file_storage` extension.

## What an event looks like

Each event is one OTLP log record. Here is a real retune from the demo, shortened:

```yaml
eventName:   vita49.context_change
timestamp:   2026-12-03T02:07:59.706420Z      # the source's own VITA 49 time
severity:    INFO

attributes:                                   # rf.*: the same keys for every format
  rf.contract.version:      "0.1"
  rf.source.format:         vita49
  rf.source.format_version: "49.0"
  rf.source.id:             0x0000002a        # stream ID
  rf.artifact.id:           recordings/0x0000002a.sigmf-data
  rf.locator.kind:          sample_range
  rf.locator.sample_start:  5000000           # where this moment is in the file

body:                                         # the format's own detail
  changed: [rf_reference_frequency_hz]
  fields:
    rf_reference_frequency_hz: 2450000000
    bandwidth_hz:              800000
    sample_rate_hz:            1000000
    reference_level_dbm:       -20
```

**Attributes are for searching. The body holds the detail. The locator tells you where the data is.**
SigMF events keep SigMF's own key names (`core:label`, `core:freq_lower_edge`, …)
in the body, so nothing gets renamed under you.

## Configuration

### `vita49`

```yaml
receivers:
  vita49:
    endpoint: 0.0.0.0:4991          # UDP listen address
    multicast_group: 239.1.2.3      # optional
    multicast_interface: eth0       # optional
    read_buffer_bytes: 4194304
    summary_interval: 1s            # one stream_summary per stream per interval
    stream_timeout: 60s             # forget idle streams
    max_streams: 10000              # beyond this, packets are only counted (rf.source.id "overflow")
    decode_error_limit: 10          # decode_error events per interval; the rest are counted
    artifact:                       # optional: a recording of each stream is retained
      sigmf_meta: /recordings/{stream_id}.sigmf-meta   # gives sample_range locators
      id: s3://bucket/{stream_id}.bin                  # alone: time_range locators
```

| Event | When |
|---|---|
| `vita49.context_change` | A stream's context fields change, or the source sets its change indicator. Carries the new values and the list of what changed. |
| `vita49.stream_summary` | Once per stream per interval: packets, bytes, packet-count gaps (drops), first and last timestamps. |
| `vita49.decode_error` | A packet that can't be decoded. WARN, rate-limited, with a count of suppressed errors. |

### `sigmf`

```yaml
receivers:
  sigmf:
    include: [/recordings/*.sigmf-meta]
    poll_interval: 1s
    start_at: beginning      # or "end": only what changes after startup
    storage: file_storage    # optional: remember what was emitted across restarts
```

Each recording, capture and annotation is emitted once. A live recorder that
appends annotations or captures produces events only for the new ones. A capture
that is still being written is sent first without a length, then once more with
its final `sample_count` when the next capture begins.

## The `rf.*` contract

The contract is what keeps every receiver, current and future, queryable the
same way. It's small on purpose:

| Field | Rule |
|---|---|
| `EventName` | `<format>.<event>`, e.g. `vita49.context_change` |
| `Timestamp` | The source's own time; left unset when the source has none |
| `ObservedTimestamp` | When the receiver saw it |
| `rf.contract.version` | `0.1` |
| `rf.source.format` / `rf.source.format_version` | `vita49` / `49.0`, `sigmf` / `1.2.0`, … |
| `rf.source.id` | Stream ID, recording path, … |
| `rf.artifact.id` + `rf.locator.*` | The retained original data and where in it: `sample_range`, `time_range`, `packet_index`, `byte_range`, `dataset_path`, `record_id` |
| Body | Format-specific fields ([vita49](spec/formats/vita49.md), [sigmf](spec/formats/sigmf.md)) |

Resource attributes `rf.adapter.name` and `rf.adapter.version` identify the receiver.

> `rf.*` is not an OpenTelemetry-registered semantic convention. The contract is
> experimental until v1.0.

### Build your own adapter

The contract is written so anyone can implement it, in any language and for any
format: HDF5, PCAP, PDW, SSRF, STIX and more all have a locator kind waiting.

- [`spec/contract.md`](spec/contract.md) defines the rules.
- [`spec/registry.md`](spec/registry.md) lists formats and explains how to claim one.
- [`testdata/vectors/`](testdata/vectors/) holds golden test vectors in a
  [canonical JSON form](spec/contract.md#8-canonical-form-and-test-vectors).
  An implementation conforms when it reproduces every `expected.json`.

## Benchmark

<!-- bench:start -->
Measured with `./bench/run.sh`: the simulator sends VITA 49 to the Collector over
loopback, and the Collector exports OTLP/HTTP back to a sink in `rfbench`.
Latency = time the sink receives a `vita49.context_change` − the event's
source timestamp.

Run 2026-12-03T01:57:35Z on darwin/arm64, 8 CPUs; 30s per rate, 256 samples (1024 B payload) per packet, retune every 50 ms.

| Data packets/s | Packets sent | Send errors | Tunes sent | Events received | Lost | p50 | p95 | p99 | max |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 1000 | 30000 | 0 | 600 | 600 | 0 | 100.9 ms | 193.0 ms | 200.0 ms | 214.1 ms |
| 10000 | 300000 | 0 | 600 | 600 | 0 | 100.7 ms | 197.8 ms | 199.1 ms | 200.7 ms |
| 50000 | 1500000 | 0 | 600 | 600 | 0 | 81.9 ms | 180.7 ms | 181.7 ms | 183.0 ms |

What these numbers mean:

- **All loopback, one machine.** Real networks and backends add their own delay.
- **Latency here is mostly the `batch` processor's 200 ms timeout.** A shorter
  timeout lowers it at the cost of more export requests.
- **Runs vary.** A shorter 10 s run on the same machine had p99 743 ms at
  50 000 packets/s, still with no events lost. Run the benchmark on your own
  hardware before claiming real-time behavior.
<!-- bench:end -->

Run it on your own hardware with `make bench` ([details](bench/README.md)).

## Project layout

```text
spec/                      the rf.* contract, format registry, JSON Schema
testdata/vectors/          golden vectors any implementation can check against
contract/                  Go helpers that build contract-conformant log records
formats/vita49, sigmf/     pure decoders, no OpenTelemetry dependencies
receiver/                  the vita49 and sigmf Collector receivers
distribution/              ocb build config and a sample Collector config
cmd/vita49sim/             a simulated radio that can record itself to SigMF
demo/, bench/              the end-to-end demo and the latency benchmark
```

## Development

```sh
make test      # unit + golden vector tests, with -race
make smoke     # after make dist: runs the Collector + simulator and checks the events
make vectors   # regenerate golden vectors after an intended change (review the diff)
```

Issues and pull requests are welcome. New format adapters should add golden
vectors and a page under [`spec/formats/`](spec/formats/).

## License

[MIT](LICENSE) © Beag Labs
