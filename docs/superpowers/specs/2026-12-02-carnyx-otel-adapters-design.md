# Carnyx: OpenTelemetry Collector receivers for RF, spectrum and EW data — Design

Date: 2026-12-02
Status: Draft, awaiting approval

## Intent

Spectrum, RF, EW and threat-intel data lives in specialized formats (VITA 49,
SigMF, HDF5, PCAP, SMADEF-XML, SSRF, JRFL, PDW, EWIRDB/CED, USMTF, STIX/TAXII…)
that ordinary observability stacks can't see. Carnyx is an open-source set of
**OpenTelemetry Collector receivers** that turn those sources into **OTLP
logs**, so the events and metadata become searchable next to everything else in
a team's existing backend. Full-rate samples, captures and arrays stay in their
native formats. Every event points back to the exact original data behind it.

The durable value is the **adapter contract**: a small, versioned spec under
the `rf.*` attribute namespace that every adapter follows. With it, new formats
and later use cases can be added by anyone and still query the same way. The
contract is written so others can implement it in other languages, but Carnyx
itself ships only Go Collector receivers. Carnyx's previous goals are dropped,
and this repo is now this project.

## Goals (v1)

1. A written, versioned **adapter contract** (`rf.*` attributes, timestamp
   rules, locator shapes, body conventions) with **golden test vectors** that
   any implementation can check itself against.
2. **Collector receivers in Go** for **VITA 49** (live UDP) and **SigMF**
   (directory watch).
3. A **runnable Collector distribution** that includes those receivers, so people
   can try Carnyx by editing config, with no code.
4. An **end-to-end demo**. A simulated radio changes its tuning. The
   context-change event appears in the observability backend, and its locator
   leads to the matching sample range in a SigMF recording.
5. A **latency/drop benchmark** harness (source → backend p95, dropped events)
   so any "real-time" claim is backed by numbers.

## Non-goals (v1)

- Libraries or SDKs in other languages (Python, C++, GNU Radio blocks). The spec
  and test vectors make these possible, but they're someone else's job.
- Adapters for the other formats on the list. The contract must accommodate
  them (see "Future adapters"), but none are built in v1.
- Putting sample-level I/Q data, full packet payloads or large arrays into OTLP.
- Building a backend, UI, or storage for the native recordings.
- Writing or producing VITA 49 or SigMF data. Carnyx is read-only, except for the
  demo simulator.
- Syslog and SNMP traps: they are already covered by Collector Contrib, and the
  distribution simply includes the syslog receiver.

## Anti-goals (failure even if it "works")

- Format-specific fields leaking into the shared `rf.*` attributes. Shared
  attributes stay small and generic, and format detail goes in the body.
- A contract shaped around Carnyx internals. It must make sense to someone
  implementing it from the spec alone.
- Requiring users to write code for the basic case (VITA 49 / SigMF → backend).
- Unbounded emission on high-rate feeds. Per-packet logs from a VITA 49 data
  stream at line rate would swamp backends, so data packets are summarized.
- Claiming real-time without published benchmark numbers.
- Depending on non-public or export-controlled specifications. v1 uses only
  public material.

## Constraints

- Receivers follow Collector component conventions (`receiver.Factory`,
  `confmap` config, `plog`, `component.Host` lifecycle). The distribution is built
  with the OpenTelemetry Collector Builder (`ocb`).
- The VITA 49.0/49.2 standards are sold by VITA, not freely published. The
  decoder must be written from publicly documented packet structure (header,
  stream ID, class ID, timestamps, CIF0 context fields) and tested against
  vectors we generate. Fields we can't verify are skipped, not guessed.
- SigMF is an open JSON spec (`.sigmf-meta` + `.sigmf-data`). v1 targets the
  SigMF 1.x core namespace.
- `rf.*` is not an OpenTelemetry-registered semantic convention namespace. The
  spec says so and marks the contract as experimental until v1.0.
- Go 1.25. License: MIT, as set on the GitHub repo.

## Approaches considered

| | Approach | Trade-off |
|---|---|---|
| **A** | **Go Collector receivers** | Config-only use with batching/retry/export for free. SDR apps in other languages can't embed it; they send their data to the Collector instead. |
| B | Python library that SDR apps call | Fits GNU Radio / SigMF tooling. Still needs a Collector, and VITA 49 at packet rate is slow in Python. |
| C | Spec + Go receivers + Python library | Reaches both audiences but doubles the work and adds sync burden. |

**Chosen: A** (your decision). Others can build B on the published spec.

## Design

### Repository layout (single Go module)

```
spec/                       adapter contract (markdown) + JSON Schema for the event shape
testdata/vectors/<format>/  golden vectors: input (packet bytes / .sigmf-meta)
                            + expected OTLP-JSON log records
contract/                   helpers that build contract-conformant plog.LogRecords
formats/vita49/             pure decoder (no OTel deps)
formats/sigmf/              pure parser (no OTel deps)
receiver/vita49receiver/    Collector receiver: UDP listener
receiver/sigmfreceiver/     Collector receiver: directory watcher
cmd/vita49sim/              demo: emits VITA 49 context + data packets over UDP,
                            optionally writing a matching SigMF recording
distribution/               ocb builder-config.yaml + sample collector config
demo/                       docker compose: Carnyx Collector + backend + simulator
bench/                      latency/drop harness
```

### The adapter contract (v0.1)

Each source event is one OTLP **LogRecord**:

| OTLP field | Rule |
|---|---|
| `Timestamp` | Source timestamp when the format provides one (e.g. VITA 49 integer+fractional timestamp, SigMF `core:datetime` + sample offset / sample rate). Empty otherwise. |
| `ObservedTimestamp` | Always set: when the adapter observed the event. |
| `EventName` | `<format>.<event>`, e.g. `vita49.context_change`, `vita49.stream_summary`, `sigmf.capture`, `sigmf.annotation`. |
| `SeverityNumber` | INFO by default. Adapters may raise it for format-defined error/alarm conditions. |
| `Body` | Map of format-specific decoded fields, using the format's own names where they exist (e.g. `core:sample_rate`). |

Shared log attributes (namespace `rf.*`, stable across all adapters):

| Attribute | Required | Meaning |
|---|---|---|
| `rf.contract.version` | yes | Contract version, `0.1` |
| `rf.source.format` | yes | `vita49`, `sigmf`, … (registry in spec) |
| `rf.source.format_version` | when known | e.g. `49.2`, `1.2.0` |
| `rf.source.id` | yes | Stable source identity: VITA 49 stream ID (hex), SigMF file path / `core:collection` |
| `rf.artifact.id` | when data is retained | ID of the retained original (file path or URI) |
| `rf.locator.kind` | with artifact | `sample_range`, `packet_index`, `byte_range`, `dataset_path`, `record_id`, `time_range` |
| `rf.locator.*` | per kind | e.g. `rf.locator.sample_start`, `rf.locator.sample_count`, `rf.locator.packet_index`, `rf.locator.dataset_path`, `rf.locator.record_id` |

Resource attributes identify the adapter: `service.name` (user-set),
`rf.adapter.name`, `rf.adapter.version`.

The `rf.*` namespace leaves room for later use cases. The spec reserves
`rf.source.*`, `rf.artifact.*`, `rf.locator.*`, `rf.adapter.*` and
`rf.contract.*`, and says new sub-namespaces are added by spec revision.
It also has a **format registry** and states how a future format claims a
name and defines its event names, body fields, and locator kind.

### VITA 49 receiver

- Decodes: packet header (type, C/T flags, TSI/TSF, packet count, size),
  stream ID, class ID (OUI, info/packet class), integer and fractional
  timestamps, trailer, and **context packet CIF0** fields: change indicator,
  reference point, bandwidth, IF ref freq, RF ref freq, RF offset, IF band
  offset, reference level, gains, over-range count, sample rate, timestamp
  adjustment, temperature, device ID, state/event indicators. Formatted GPS/INS,
  ECEF, CIF1–3 and extension packets are **skipped correctly by length and
  noted in the body as present**, not decoded, in v1.
- Events:
  - `vita49.context_change`: emitted when a stream's decoded context differs
    from the last one seen, or the context change indicator is set. The body
    carries the new values and the list of changed fields.
  - `vita49.stream_summary`: one per stream per interval (default 1s): packets,
    bytes, packet-count gaps (drops), first/last timestamps. Data packet
    payloads are never emitted.
  - `vita49.decode_error`: rate-limited.
- Config: listen address, socket buffer size, summary interval, optional
  multicast group, and an optional `artifact` template. The template tells the
  receiver a recording of the stream is retained (path/URI), which adds a
  `time_range` locator.

### SigMF receiver

- Parses `.sigmf-meta` (global, captures, annotations). Validation is lenient:
  unknown namespaces pass through into the body.
- Events: `sigmf.recording` (global metadata, one per file), `sigmf.capture`
  (one per capture segment), `sigmf.annotation` (one per annotation). Locator:
  `sample_range` over the `.sigmf-data` file, using `core:sample_start` /
  `core:sample_count`.
- Timestamps: from `core:datetime` when present, plus sample offset / sample
  rate.
- Watches directories (glob). It emits on new or changed meta files and
  de-duplicates by (file, element kind, index, content hash), so a live recorder
  appending annotations emits only the new ones. Dedupe state is in memory, with
  optional persistence through the Collector storage extension. `.sigmf` tar
  archives are out of scope for v1.

### Golden test vectors

`testdata/vectors/<format>/<case>/` holds an input (packet bytes,
`.sigmf-meta`) and `expected.json` (normalized OTLP log records with observed
timestamp and adapter resource attributes masked). Go tests run every case.
The vectors live at the top level and are documented in `spec/`, so
implementations in other languages can reuse them. New adapters must add
vectors.

### Demo

`docker compose up` starts the Carnyx Collector, a backend, and `vita49sim`.
The simulator retunes every few seconds while writing a SigMF recording of the
same stream. The user sees `vita49.context_change` events in the backend, each
with a `sample_range` locator into the recording. A short README walks through
opening that sample range.

Backend for the demo: the Collector's `debug` exporter plus an OTLP-capable
open-source backend, chosen by the builder (e.g. OpenObserve or Grafana Loki
with OTLP ingest).

### Benchmark

`bench/` drives `vita49sim` at configurable packet rates into the Collector
with an OTLP sink that records receive time. It reports p50/p95/p99
source→sink latency for context events and dropped events at each rate. The
results go in the README.

## Future adapters (contract must fit, not built in v1)

HDF5 (`dataset_path` locator, SWMR polling), PCAP (`packet_index`),
SMADEF-XML / SSRF / JRFL (`record_id`, schema version in `format_version`),
PDW (summarized like VITA 49 data), USMTF (message type in `format_version`),
STIX/TAXII (`record_id` = STIX id, relationships in the body),
EWIRDB/CED (needs a real export spec).

## Decided by you

- Approach A: Go Collector receivers only. Other languages are out of scope.
- Attribute namespace `rf.*`, chosen so later use cases can extend it.
- Start with VITA 49 and SigMF.
- Carnyx's legacy goals are dropped. This repo becomes this project.

## My calls (correct any)

- Project name stays **Carnyx**.
- MIT license (the GitHub repo's choice; Apache-2.0 was the first proposal).
- Single Go module at the repo root.
- VITA 49 data packets are summarized, never emitted per-packet.
- Go module path is `github.com/<org>/carnyx`; the builder fills in `<org>` when
  a remote exists (placeholder `github.com/beaglabs/carnyx` until then).

## Left to the builder

- Exact Collector versions (latest stable at build time).
- Internal package structure below the layout above.
- Choice of demo backend.
- File-watching mechanism (fsnotify, with polling as a fallback).
