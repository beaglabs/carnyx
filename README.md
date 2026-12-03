# Carnyx

**OpenTelemetry Collector receivers for RF, spectrum and EW data.**

Carnyx turns specialized radio data into OpenTelemetry logs (OTLP). The events
and metadata become searchable in the observability backend you already run.
Full-rate samples stay in their native formats, and every event points back to
the exact data behind it.

| Receiver | Source | Events |
|---|---|---|
| `vita49` | VITA 49.0 / 49.2 packets over UDP | `vita49.context_change`, `vita49.stream_summary`, `vita49.decode_error` |
| `sigmf` | SigMF recordings (`.sigmf-meta`) in watched directories | `sigmf.recording`, `sigmf.capture`, `sigmf.annotation` |

> Status: alpha. The `rf.*` contract is v0.1 and experimental.

## The contract

Every event follows the [`rf.*` adapter contract](spec/contract.md), so all
sources query the same way:

| Where | What |
|---|---|
| `EventName` | `<format>.<event>`, e.g. `vita49.context_change` |
| `Timestamp` | The source's own time (left unset when the source has none) |
| `ObservedTimestamp` | When the receiver saw it |
| `rf.contract.version` | `0.1` |
| `rf.source.format` / `rf.source.format_version` | `vita49` / `49.0`, `sigmf` / `1.2.0`, … |
| `rf.source.id` | Stream ID, recording path, … |
| `rf.artifact.id` + `rf.locator.*` | The retained original data and where in it: `sample_range`, `time_range`, `packet_index`, `byte_range`, `dataset_path`, `record_id` |
| Body | Format-specific decoded fields ([vita49](spec/formats/vita49.md), [sigmf](spec/formats/sigmf.md)) |

## Quick start

Requires Go 1.26 or later.

```sh
make dist                                    # builds ./dist/carnyx-otelcol with ocb
./dist/carnyx-otelcol --config distribution/config.yaml
make sim ARGS="-record ./recordings"         # in another terminal
```

Or run the whole thing end to end, with no containers: `make demo` ([demo/](demo/README.md)).

The distribution includes the Carnyx receivers plus `otlp` and `syslog`
receivers, the `batch` and `resource` processors, the `debug`, `otlp`,
`otlphttp` and `file` exporters, and the `file_storage` extension.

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
    decode_error_limit: 10          # decode_error events per interval; the rest are counted
    artifact:                       # optional: a recording of each stream is retained
      sigmf_meta: /recordings/{stream_id}.sigmf-meta   # gives sample_range locators
      id: s3://bucket/{stream_id}.bin                  # alone: time_range locators
```

Context changes are emitted when a stream's context fields change (or its
change indicator is set). Data packets are never emitted one by one; they are
counted in periodic summaries, with gaps detected from packet counts.

### `sigmf`

```yaml
receivers:
  sigmf:
    include: [/recordings/*.sigmf-meta]
    poll_interval: 1s
    start_at: beginning      # or "end": only what changes after startup
    storage: file_storage    # optional: remember what was emitted across restarts
```

Recording, capture and annotation events are emitted once each. A live recorder
that appends annotations or captures produces events only for the new ones.

## Implementing the contract elsewhere

The contract is meant to be implemented in other languages and for other
formats. [`spec/`](spec/) defines it, [`spec/registry.md`](spec/registry.md)
lists formats and explains how to register one, and
[`testdata/vectors/`](testdata/vectors/) holds golden test vectors in a
canonical JSON form described in [`spec/contract.md`](spec/contract.md#8-canonical-form-and-test-vectors).
An implementation conforms when it reproduces every `expected.json`.

## Benchmark

See [bench/](bench/) and the results below.

<!-- bench:start -->
Not run yet.
<!-- bench:end -->

## Development

```sh
make test      # unit + golden vector tests, with -race
make smoke     # after make dist: runs the Collector + simulator and checks the events
make vectors   # regenerate golden vectors after an intended change (review the diff!)
```

## License

Apache-2.0
