# The Carnyx sensing contract — v0.2 (experimental)

This document defines how an adapter turns events from physical sensors —
RF, GNSS, network sensors, ship and aircraft broadcasts, radar, acoustic
arrays, imagery, vehicle buses, industrial control, seismic, weather and
CBRN — into OpenTelemetry logs (OTLP). Any implementation, in any language,
that follows it produces events that query the same way as Carnyx's.

> **Status.** The domain namespaces (`rf.*`, `gnss.*`, …) and `emitter.*`,
> `track.*`, `marking.*` and `custody.*` are **not** OpenTelemetry-registered
> semantic conventions. Contract versions `0.x` are experimental: names may
> change between minor versions. Version `1.0` will freeze them.
>
> **From v0.1.** v0.1 was the `rf.*` contract. Its output stays valid: `rf` is
> the first domain, and consumers accept `rf.contract.version` `"0.1"`.
> v0.2 adds domains (§3), `artifact.sha256`, the `frame_range` and
> `grid_cell` locators and `channel` on `sample_range` (§4), the
> cross-cutting attributes (§6) and the custody canonical form (§9).

The key words MUST, SHOULD and MAY are used as in RFC 2119.

## 1. Principles

- An event is the searchable *description* of something in a source: a
  context change, a fix, a track update, an alert, a detection. Bulk data
  (I/Q samples, radar video, packet payloads, audio, imagery) MUST NOT be put
  in OTLP. It stays in its native format and the event points to it.
- Shared attributes are small and generic. Format-specific detail goes in the
  body.
- Every event carries its domain, the format and version it came from, and,
  when the original data is retained, a reference precise enough to retrieve
  exactly what produced it.
- Where OpenTelemetry already has a name (`geo.*`, `network.*`,
  `source.*`/`destination.*`, `tls.*`, `dns.*`, `http.*`, `url.*`,
  `user_agent.*`, `server.*`), adapters MUST use it rather than invent one.

## 2. Log record

Each source event is exactly one OTLP `LogRecord`.

| OTLP field | Rule |
|---|---|
| `Timestamp` | The source's own time for the event, when the format provides one (a VITA 49 timestamp, a GNSS fix time, an ASTERIX time of day on the day it was received, a Suricata `timestamp`, a BWF origination time plus offset). MUST be left unset (0) when the source gives no time. Adapters MUST NOT fill it with the observed time. |
| `ObservedTimestamp` | MUST be set to when the adapter observed the event. |
| `EventName` | MUST be `<format>.<event>`, both parts matching `[a-z0-9_]+`, where `<format>` is the registered format name (see [registry.md](registry.md)). |
| `SeverityNumber` | SHOULD be `INFO` (9). Adapters MAY use higher severities for conditions the format or the sensor defines as alarms (jamming, spoofing, an emergency squawk, a severity-1 IDS alert) and for adapter decode errors (`WARN`, 13). `SeverityText` matches the number. |
| `Body` | A map of format-specific fields. Adapters SHOULD use the format's own field names where it defines them. Each format's body fields are documented under [formats/](formats/). |

## 3. Domains

An event belongs to exactly one **domain**, a top-level attribute family
named for what is sensed. The registered domains are:

| Domain | What it senses |
|---|---|
| `rf` | Radio spectrum: signals, spectrum and EW data |
| `gnss` | Satellite navigation receivers: fixes, signal strength, jamming, spoofing |
| `cyber` | Networks, through packet capture and network sensors |
| `ais` | Ships, through their AIS broadcasts |
| `adsb` | Aircraft, through their ADS-B broadcasts |
| `acoustic` | Sound in air and water: microphones, hydrophones, arrays |
| `radar` | Radar plots, tracks and radar status |
| `eoir` | Electro-optical and infrared imagery and full-motion video |
| `bus` | Vehicle and avionics data buses |
| `ot` | Industrial control systems |
| `seismic` | Ground motion |
| `metoc` | Weather and ocean |
| `cbrn` | Chemical, biological, radiological and nuclear detectors |

New domains are added only by a revision of this document. A domain name
matches `[a-z0-9_]+`.

## 4. Log record attributes

For an event in domain `<d>`:

| Attribute | Type | Requirement | Meaning |
|---|---|---|---|
| `<d>.contract.version` | string | required | Contract version: `"0.2"` for this document. |
| `<d>.source.format` | string | required | Registered format name, e.g. `nmea0183`, `asterix`. |
| `<d>.source.format_version` | string | when known | Version of the format or schema the source used. |
| `<d>.source.id` | string | required | Stable identity of the source within the format: a stream ID, a SAC/SIC, a sensor directory, a configured name… Defined per format. |
| `<d>.artifact.id` | string | when original data is retained | Identifier (path or URI) of the retained original data. |
| `<d>.artifact.sha256` | string | on the event that closes an artifact | Lowercase hex SHA-256 of the whole artifact, on the event emitted when it is complete (a recording finished, a capture file rotated). Absent while the artifact is still being written. |
| `<d>.locator.kind` | string | with a locator | One of the kinds in §5. |
| `<d>.locator.<field>` | int / string | per kind | Fields of the locator, see §5. |

A locator MUST NOT appear without `<d>.artifact.id`, nor
`<d>.artifact.sha256` without `<d>.artifact.id`. A record MUST NOT carry
attributes of a second domain.

## 5. Locators

A locator says where inside the artifact the data behind this event is. The
kinds are shared by every domain.

| Kind | Required field | Optional fields | Use |
|---|---|---|---|
| `sample_range` | `sample_start` (int, samples from the start of the artifact) | `sample_count` (int), `channel` (int, 0-based) | Sample streams: SigMF, raw I/Q, audio, seismic |
| `time_range` | `start_unix_nano` (int) | `end_unix_nano` (int) | Time-indexed recordings |
| `packet_index` | `packet_index` (int, 0-based) | `packet_count` (int) | PCAP and other packet captures |
| `byte_range` | `byte_start` (int) | `byte_count` (int) | Any file, including a receiver's recording of a byte stream and a line of a log file |
| `dataset_path` | `dataset_path` (string) | `selection` (string) | HDF5, NetCDF |
| `record_id` | `record_id` (string) | — | Documents and records: SMADEF-XML, SSRF, USMTF, STIX, N42 |
| `frame_range` | `frame_start` (int) | `frame_count` (int), `box` (string `x,y,w,h` in pixels) | Video and imagery |
| `grid_cell` | `variable` (string) | `time_index` (int), `cell` (string, `i,j` or `lat,lon`) | Gridded data: GRIB2, NetCDF |

Locator fields are written `<d>.locator.<field>`, e.g.
`acoustic.locator.channel`.

## 6. Cross-cutting attributes

Any event in any domain MAY carry these. They are not prefixed by domain.

### 6.1 Location: OpenTelemetry `geo.*`

On the **resource**, OpenTelemetry's `geo.location.lat` and
`geo.location.lon` (and `geo.country.iso_code`, `geo.locality.name` where
known) say where the *sensor* is. Adapters fill them when the source reports
its own position (VITA 49 formatted GPS, SigMF `core:geolocation`, a GNSS
fix, ASTERIX I034/120, BWF iXML); otherwise the operator sets them with the
standard `resource` processor. This contract adds `geo.location.alt_m`
(meters above mean sea level) and `geo.location.uncertainty_m`.

### 6.2 `emitter.*`: what was sensed

"Emitter" means whatever produced what was sensed: a radar, a vessel, an
aircraft, a host on a network, a propeller, a footstep.

| Attribute | Type | Meaning |
|---|---|---|
| `emitter.id` | string | Stable within its scheme, prefixed by the scheme: `mmsi:366999000`, `icao:a1b2c3`, `ip:10.1.2.3`, `ja4:t13d…`, `asterix:sac12sic4:cat062:trk118`, `acoustic:<track>`. The same emitter seen by different sensors or domains carries the same id (a radar track with a Mode S address is `icao:…`, as in ADS-B). |
| `emitter.class` | string | One of `vessel`, `aircraft`, `uas`, `vehicle`, `person`, `host`, `radar`, `comms`, `navigation`, `weather`, `unknown`. |
| `emitter.type` | string | Free text, the most specific known: `Tanker`, `B738`, `TLS client`, `cargo ship`. |
| `emitter.confidence` | double 0–1 | How sure the adapter or its source is about class and type. |
| `emitter.geo.location.lat` / `.lon` / `.alt_m` / `.uncertainty_m` | double | Where the emitter is, as opposed to the sensor. |

Domain-specific emitter parameters that are comparable across formats of a
domain are `<d>.emitter.*` attributes, listed in each format's spec
(`rf.emitter.pri_us`, `gnss.emitter.jam_indicator`, `ais.emitter.ship_type`,
`adsb.emitter.callsign`, `radar.emitter.mode_3a`, `cyber.emitter.ja4`,
`acoustic.emitter.blade_rate_hz`). By convention `<d>.emitter.name` and
`<d>.emitter.callsign` hold the most human name for the emitter, which
consumers may use as its display name.

### 6.3 `track.*`

| Attribute | Type | Meaning |
|---|---|---|
| `track.id` | string | Groups events about the same emitter over time, in any domain. Set by whatever formed the track: an ASTERIX system track, an AIS MMSI, an ADS-B address, a correlation stage. |
| `track.source` | string | Who formed the track: `asterix:sac12sic100`, `ais`, `adsb`, `raven`. Requires `track.id`. |

`track.id` is not OTLP's `trace_id`: tracing tools assume request-length spans.

### 6.4 `marking.*`: classification marking

| Attribute | Meaning |
|---|---|
| `marking.classification` | `U`, `CUI`, `C`, `S` or `TS` |
| `marking.controls` | Comma list of SCI and dissemination controls, e.g. `NOFORN`, `SI,TK` |
| `marking.releasability` | Comma list of trigraphs and tetragraphs for REL TO, e.g. `USA,FVEY` |
| `marking.banner` | The full banner or portion line as authored, e.g. `SECRET//REL TO USA, FVEY`; authoritative when present |

Adapters do not decide classification. The operator marks each pipeline
with OpenTelemetry's standard `attributes` processor, action `insert`, so a
marking the source already carried wins. Formats that carry their own
markings (NITF, USMTF, STIX) map them into `marking.*` in their adapter.

### 6.5 `custody.*`: chain of custody

Set only by the custody processor (§9), never by adapters.

| Attribute | Meaning |
|---|---|
| `custody.sha256` | Hex SHA-256 of the record's canonical form (§9), computed before `custody.*` is added |
| `custody.prev_sha256` | The previous record's `custody.sha256` in the same pipeline; absent on the first record after the processor starts |
| `custody.signature` | Base64 Ed25519 signature over `custody.sha256 + "\n" + custody.prev_sha256` (the latter empty when absent) |
| `custody.key_id` | The first 16 hex digits of the SHA-256 of the raw 32-byte public key |

Together with `<d>.artifact.sha256` this proves both the event and the data
it points to.

## 7. Resource attributes

| Attribute | Requirement | Meaning |
|---|---|---|
| `service.name` | set by the user | Who is running the adapter. |
| `<d>.adapter.name` | required | Adapter name, e.g. `gnssreceiver`. |
| `<d>.adapter.version` | required | Adapter version. |
| `geo.location.*` | when known | Where the sensor is (§6.1). |

## 8. Namespace and rates

The sub-namespaces `<d>.contract.*`, `<d>.source.*`, `<d>.artifact.*`,
`<d>.locator.*`, `<d>.adapter.*` and `<d>.emitter.*` are reserved by this
contract in every domain. Adapters MUST NOT invent other `<d>.*`
attributes; format-specific data belongs in the body.

Adapters for high-rate sources MUST bound their output. They SHOULD emit
change events and periodic summaries rather than one record per input, and
MUST count what they drop. In particular: radar plots, AIS and ADS-B
positions are emitted as track start, change (heading, speed or altitude
beyond a configurable threshold, or a refresh interval), track end, and a
periodic summary per source; network flows as alerts and notable events plus
periodic summaries.

## 9. Canonical form, custody hash and test vectors

To compare implementations, a log record is rendered in a canonical JSON
form, which [event.schema.json](event.schema.json) describes:

```json
{
  "event_name": "nmea0183.fix",
  "time_unix_nano": 1796299200000000000,
  "severity_number": 9,
  "attributes": { "gnss.contract.version": "0.2", "...": "..." },
  "body": { "quality": "fix" }
}
```

- `ObservedTimestamp` and resource attributes are left out.
- Integers are JSON integers. Doubles are JSON numbers formatted as
  ECMAScript `Number.prototype.toString` does, so a double with no fraction
  prints as an integer. Byte values are base64 strings.
- Strings are escaped as JSON requires, without escaping `<`, `>` or `&`;
  U+2028 and U+2029 are written ` ` and ` `.

A **golden vector** output is a JSON array of these records in emit order,
indented with two spaces, object keys sorted, ending with a newline. The
vectors live in [`testdata/vectors/<format>/<case>/`](../testdata/vectors).
Each case has its inputs, an optional `meta.json` saying how they are fed,
and `expected.json`. An implementation in another language conforms when it
reproduces every `expected.json`.

The **custody hash** of a record is the SHA-256 of its canonical form with
every `custody.*` attribute left out, written as compact JSON (no
whitespace) and no trailing newline. The record's own fields stay in the
order listed above (`event_name`, `time_unix_nano`, `severity_number`,
`attributes`, `body`); keys inside `attributes`, `body` and any nested map
are sorted.
