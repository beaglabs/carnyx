<div align="center">

# Carnyx

**Your sensors, in the OpenTelemetry pipeline you already run.**

Carnyx is an OpenTelemetry Collector distribution for the data observability
tools can't read: RF, GNSS, AIS, ADS-B, radar, network sensors and hydrophones.
It turns each feed into OTLP logs that name what was sensed, point back to the
exact original data, carry a classification marking and arrive signed into a
chain of custody.

[![CI](https://github.com/beaglabs/carnyx/actions/workflows/ci.yaml/badge.svg)](https://github.com/beaglabs/carnyx/actions/workflows/ci.yaml)
![Status: alpha](https://img.shields.io/badge/status-alpha-orange)
![Contract: v0.2](https://img.shields.io/badge/contract-v0.2-blue)
![Go 1.26+](https://img.shields.io/badge/go-1.26%2B-00ADD8)
[![License: MIT](https://img.shields.io/badge/license-MIT-green)](LICENSE)

[Run the demo](#run-every-domain-in-45-seconds) · [What an event looks like](#what-an-event-looks-like) · [Configuration](#configuration) · [The contract](#the-contract) · [Benchmark](#benchmark)

</div>

---

## Why Carnyx

A GNSS receiver gets jammed. A radar track squawks 7700. A hydrophone picks up
a small boat while Zeek flags a new TLS client on the pier network. Each of
those lives in its own format, on its own box, read by its own tool, and none
of it reaches the dashboards, alerts and search your team already runs on
OpenTelemetry.

Carnyx puts it there:

- **One pipeline for every sensor.** VITA 49, NMEA and UBX, AIVDM, BaseStation,
  ASTERIX, Suricata, Zeek, pcap and Broadcast Wave all come out as OTLP logs
  with the same keys. Batching, retries and every OTLP exporter come with the
  Collector.
- **The target, not just the sensor.** `emitter.id` names what was sensed the
  same way in every domain: `icao:a1b2c3` is the same aircraft whether its
  transponder or a radar saw it, `mmsi:…` the same ship, `ip:…` the same host.
  `track.id` ties a track's events together.
- **Every event leads back to the data.** Samples, packets and recordings stay
  where they are. A locator says exactly where: a sample range, packet index,
  byte range, frame range or record ID.
- **Marked and signed.** The pipeline stamps `marking.*` on every record, and
  the `custody` processor signs each one into an Ed25519 hash chain, so a
  missing or altered record shows.
- **Events, not floods.** Tracks report start, change and end. Busy feeds are
  summarized per source per interval, never logged one position or packet at a
  time.
- **YAML, not code.** It's a Collector build: edit the config and run it.

### What it reads

| Domain | Shipped | Specified, receiver not built yet |
|---|---|---|
| `rf` | VITA 49 (live UDP), SigMF | HDF5, PDW, SMADEF-XML, SSRF, JRFL, USMTF, STIX, EWIRDB |
| `gnss` | NMEA 0183, u-blox UBX (jamming, spoofing) | RINEX |
| `ais` | AIVDM/AIVDO | |
| `adsb` | SBS-1 BaseStation | Beast |
| `radar` | ASTERIX CAT 034/048/062 | radar I/Q |
| `cyber` | Suricata EVE, Zeek (TSV/JSON), pcap/pcapng | |
| `acoustic` | Broadcast Wave, Raven selection tables | |
| `eoir`, `bus`, `ot`, `seismic`, `metoc`, `cbrn` | | MISB 0601, NITF, IRIG 106 Ch10, SocketCAN, Modbus, DNP3, IEC 61850, miniSEED, SEG-Y, GRIB2, BUFR, NetCDF, N42.42 |

Thirteen domains, one [contract](spec/contract.md). See the
[format registry](spec/registry.md).

## Run every domain in 45 seconds

You need Go 1.26+ and Python 3. Docker isn't needed.

```sh
git clone https://github.com/beaglabs/carnyx && cd carnyx
make demo-domains
```

This builds the Collector, makes a custody key, and runs `carnyxsim`: a GNSS
mast, an AIS shore station, an ADS-B receiver, two ASTERIX radars, a network
tap and a hydrophone, all off the Virginia capes. Every record is marked and
signed. Real output:

```text
  acoustic  bwf.recording                1
  acoustic  raven.detection              2
  adsb      sbs1.identification          3
  adsb      sbs1.track_start             3
  ais       aivdm.track_start            3
  cyber     pcap.capture                 5
  cyber     zeek.notice                  2
  cyber     zeek.ssl_new_ja4             2
  gnss      nmea0183.fix                 4
  gnss      ubx.signal_summary           3
  radar     asterix.plot_summary         2
  radar     asterix.track_start          4
  …
demo: 40 events, 40 signed into the custody chain
```

The events land in `demo/out/domains.jsonl` and the public key in
`demo/out/custody.pub`. For RF, `make demo` runs a simulated radio that retunes
every 5 seconds and follows each retune back to the exact samples in its SigMF
recording ([walkthrough](demo/README.md)).

### Run it yourself

```sh
make dist                                                   # builds ./dist/carnyx-otelcol
export CARNYX_DEMO_DIR=$PWD/demo/out
go run ./cmd/carnyx-custody keygen -out $CARNYX_DEMO_DIR/custody.pem
go run ./cmd/carnyxsim all -dir $CARNYX_DEMO_DIR/domains &  # the simulated sensors
./dist/carnyx-otelcol --config demo/domains.yaml
```

Swap the receivers' feeds and paths in `demo/domains.yaml` for your own
sensors, and the `file` exporter for your backend.

The build also includes the `otlp` and `syslog` receivers, the `batch`,
`resource`, `resourcedetection` and `attributes` processors, the `debug`,
`otlp`, `otlphttp` and `file` exporters, and the `file_storage` extension.
With `resourcedetection` first, every event carries `host.name`, `os.type`
and, on AWS, Azure or GCP, `cloud.*`.

## How it works

```mermaid
flowchart LR
    S["Sensors<br/>UDP, TCP, serial, files"] --> R["Carnyx receivers<br/>one per domain"]
    subgraph C["carnyx-otelcol (OpenTelemetry Collector)"]
        R --> M["marking"] --> B["batch"] --> K["custody<br/>sign + chain"]
    end
    K --> O["Your backend<br/>Papyrus, OTLP, file…"]
    O -. "artifact.id + locator.*" .-> D["Original recordings<br/>and captures"]
```

| Receiver | Reads | Emits |
|---|---|---|
| `vita49` | VITA 49.0 / 49.2 packets over UDP (unicast or multicast) | `context_change` · `stream_summary` |
| `sigmf` | SigMF 1.x recordings in watched directories, including ones still being written | `recording` · `capture` · `annotation` |
| `gnss` | NMEA 0183 and UBX, interleaved, from TCP, UDP, serial or files | `fix` · `signal_summary` · `jamming` · `spoofing` |
| `ais` | AIVDM sentences with TAG blocks | `track_start` · `track_change` · `track_end` · `static` · `summary` |
| `adsb` | SBS-1 BaseStation lines (dump1090, readsb) | `track_start` · `track_change` · `track_end` · `identification` · `summary` |
| `radar` | ASTERIX CAT 034/048/062 over UDP | `track_*` · `status` · `plot_summary` |
| `cyber` | Suricata `eve.json`, Zeek logs, rotating pcaps | `alert` · `anomaly` · `notice` · `weird` · `ssl_new_ja4` · `capture` · summaries |
| `acoustic` | WAV/BWF recordings and Raven selection tables | `recording` · `detection` |

Stream feeds take `tcp://host:port`, `tcp-listen://addr`, `udp://addr`
(multicast with `?iface=`), `serial:///dev/ttyUSB0` (set its speed with
`stty`) and `file:///path/*.log`. Every receiver also emits a rate-limited
`decode_error`.

## What an event looks like

Each event is one OTLP log record. Here is a radar picking up an airliner in
the domains demo, shortened:

```yaml
eventName:   asterix.track_start
timestamp:   2026-12-03T11:58:04.796875Z      # the radar's own time
severity:    INFO

attributes:
  radar.contract.version:   "0.2"             # <domain>.*: the same keys in every domain
  radar.source.format:      asterix
  radar.source.id:          sac12sic100       # which radar
  emitter.id:               icao:a1b2c3       # what it saw: same id ADS-B uses
  emitter.class:            aircraft
  emitter.geo.location.lat: 36.8066
  emitter.geo.location.lon: -76.5918
  radar.emitter.callsign:   AAL1942
  track.id:                 asterix:sac12sic100:cat062:trk100
  marking.classification:   U
  marking.banner:           UNCLASSIFIED
  custody.sha256:           08a21841e075b298…  # this record
  custody.prev_sha256:      2460d1d776a8018f…  # the one before it
  custody.signature:        5TVEbNfSfl17aJP7…  # Ed25519
  custody.key_id:           1e409ae5719d3a6a

body:                                         # the format's own detail
  altitude_ft: 31000
  speed_kt:    419.9
  heading_deg: 45
  mode_3a:     "4521"
```

**Attributes are for searching. The body holds the detail. The locator, on
events that have one, says where the original data is.** Formats keep their
own field names in the body, so nothing gets renamed under you.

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

### `gnss`, `ais`, `adsb`, `radar`

```yaml
receivers:
  gnss:
    feeds: [{ endpoint: "tcp://gpsd-host:2947" }]
    source_id: mast-1
    record_path: /recordings/{source}.gnss   # optional: byte_range locators into a recording
  ais:
    feeds: [{ endpoint: "udp://0.0.0.0:10110" }]
    tracks: { heading_deg: 15, speed_kt: 3, refresh: 5m, timeout: 10m }
  adsb:
    feeds: [{ endpoint: "tcp://readsb:30003" }]
  radar:
    feeds: [{ endpoint: "udp://239.1.1.1:8600?iface=eth1" }]
```

Ships, aircraft and radar tracks are reported as start, change (beyond the
`tracks` thresholds, or a refresh interval), end, and a periodic summary,
never one record per position.

### `cyber` and `acoustic`

```yaml
receivers:
  cyber:
    suricata_eve: [/var/log/suricata/eve.json]
    zeek: [/opt/zeek/logs/current/*.log]
    pcap: [/captures/*.pcap]
    sensor_id: enclave-tap-1
  acoustic:
    recordings: [/hydrophone/*.wav]
    selection_tables: [/hydrophone/*.selections.txt]
    labels: { rhib: vessel }      # label words → emitter.class
```

### Marking and custody

```yaml
processors:
  attributes/marking:              # the operator marks the pipeline
    actions:
      - { key: marking.classification, value: S, action: insert }
      - { key: marking.banner, value: "SECRET//REL TO USA, FVEY", action: insert }
  custody:
    key_file: /etc/carnyx/custody.pem
```

`go run ./cmd/carnyx-custody keygen -out custody.pem` makes a key and prints
its `key_id` and public key, which Papyrus (or anyone) uses to verify
`custody.signature`. Put `custody` last in the pipeline.

### Sending to Papyrus

[Papyrus](https://papyrus.beaglabs.com) takes OTLP logs at `/v1/logs`. Make an
API key in Papyrus (Settings, API keys) and add an exporter:

```yaml
exporters:
  otlphttp/papyrus:
    endpoint: https://papyrus.example.mil
    headers:
      Authorization: Bearer ${env:PAPYRUS_API_KEY}

service:
  pipelines:
    logs:
      receivers: [gnss, ais, adsb, radar, cyber, acoustic]
      processors: [resourcedetection, attributes/marking, batch, custody]
      exporters: [otlphttp/papyrus]
```

What Papyrus does with it:

- **Sensors check themselves in.** Each source becomes a machine identity the
  first time it reports, keyed by domain, format, source ID and host. Nobody
  registers it.
- **So does what they see.** Every `emitter.id` becomes a machine too. When
  ADS-B and radar both report `icao:a1b2c3`, Papyrus shows one aircraft seen by
  two sensors, with every event from both.
- **Markings are enforced at the door.** A record marked above the
  deployment's level is refused and audited, never stored.
- **Custody is verified.** Add the collector's public key on the sensor's
  Custody tab (`carnyx-custody pubkey -key custody.pem` prints it). Each event
  then shows Verified, Failed or a broken chain, and Papyrus countersigns every
  delivery.
- **Agents read it under access profiles.** `list_emitters` and `read_track`
  answer "which vessels were near Norfolk last night" with the same
  Allow / Request / Block rules as every other tool.

## The contract

The contract is what keeps every receiver, current and future, queryable the
same way. It's small on purpose. For an event in domain `<d>`:

| Field | Rule |
|---|---|
| `EventName` | `<format>.<event>`, e.g. `asterix.track_change` |
| `Timestamp` | The source's own time; left unset when the source has none |
| `ObservedTimestamp` | When the receiver saw it |
| `<d>.contract.version` | `0.2` |
| `<d>.source.format` / `.format_version` | `vita49` / `49.0`, `pcap` / `2.4`, … |
| `<d>.source.id` | Stream ID, SAC/SIC, sensor name, … |
| `<d>.artifact.id` / `.sha256` + `<d>.locator.*` | The retained original data, its hash once complete, and where in it: `sample_range`, `time_range`, `packet_index`, `byte_range`, `dataset_path`, `record_id`, `frame_range`, `grid_cell` |
| `emitter.*`, `track.*` | What was sensed (`emitter.id` `mmsi:…`, `icao:…`, `ip:…`; `emitter.class`) and the track it belongs to |
| `geo.location.*` | OpenTelemetry's names: where the sensor is (resource) |
| `marking.*`, `custody.*` | Classification marking; hash chain and signature |
| Body | Format-specific fields ([spec/formats/](spec/formats/)) |

Resource attributes `<d>.adapter.name` and `<d>.adapter.version` identify the
receiver. The domains are `rf`, `gnss`, `cyber`, `ais`, `adsb`, `acoustic`,
`radar`, `eoir`, `bus`, `ot`, `seismic`, `metoc` and `cbrn`.

> These names are not OpenTelemetry-registered semantic conventions. The
> contract is experimental until v1.0. v0.1 (`rf.*`) output stays valid.

### Build your own adapter

The contract is written so anyone can implement it, in any language and for any
format: MISB 0601, Ch10, Modbus, miniSEED, GRIB2, N42 and more are specified and waiting.

- [`spec/contract.md`](spec/contract.md) defines the rules.
- [`spec/registry.md`](spec/registry.md) lists formats and explains how to claim one.
- [`testdata/vectors/`](testdata/vectors/) holds golden test vectors in a
  [canonical JSON form](spec/contract.md#9-canonical-form-custody-hash-and-test-vectors).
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
spec/                      the contract, format registry, per-format specs, JSON Schema
testdata/vectors/          golden vectors any implementation can check against
contract/                  Go helpers that build contract-conformant log records
formats/                   pure decoders and encoders, no OpenTelemetry dependencies
receiver/                  the Collector receivers, one per domain (two for rf)
processor/custodyprocessor the custody hash chain and signer
internal/                  shared feeds, receiver loop, tracker and simulator scenarios
distribution/              ocb build config and a sample Collector config
cmd/                       vita49sim, carnyxsim (every other domain), carnyx-custody (keys)
demo/, bench/              the end-to-end demos and the latency benchmark
```

## Development

```sh
make test      # unit + golden vector tests, with -race
make smoke     # after make dist: runs the Collector + simulator and checks the events
make demo-domains  # every domain end to end through carnyxsim, marked and signed
make vectors   # regenerate golden vectors after an intended change (review the diff)
```

Issues and pull requests are welcome. New format adapters should add golden
vectors and a page under [`spec/formats/`](spec/formats/).

## License

[MIT](LICENSE) © Beag Labs
