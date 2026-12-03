# Carnyx sensing domains, marking, custody and emitters — design

Status: approved 2026-12-03; being built
Repos: `~/carnyx` (contract, specs, receivers) and `~/papyrus` (ingest, display, enforcement)

## Why

Carnyx turns RF sources (VITA 49, SigMF) into OpenTelemetry logs under the `rf.*` contract, and Papyrus turns those
logs into machine identities with a full event history. The same need exists for every other kind of physical sensing
that OpenTelemetry has no conventions for: GNSS, network sensors, ship and aircraft broadcasts, acoustic arrays,
radar, imagery, vehicle buses, industrial control, seismic, weather, CBRN. Customers are mostly DoW, so every event
also needs a classification marking, a provable chain of custody, and a common way to say *what was sensed* (the
emitter) regardless of domain.

## Goals

- One contract (v0.2) that every sensing domain follows the way `rf.*` does today: source, artifact, locator,
  adapter, format registry, golden test vectors.
- Cross-cutting attributes any event can carry: `marking.*`, `custody.*`, `emitter.*`, `track.id`, and
  OpenTelemetry's own `geo.*`.
- Specs for 11 domains; working receivers for five: GNSS, cyber (packet capture), AIS/ADS-B, acoustic, radar.
- Papyrus shows any domain without per-domain code, refuses data above its system-high marking, verifies and
  countersigns custody, and lets agents query emitters and tracks.

## Non-goals

- Receivers for EO/IR, bus, OT, seismic, METOC, CBRN (specs only until a customer needs one).
- Raw radar I/Q, video frames, packet payloads or audio in OTLP: bulk data stays in its native file and the event
  points to it (unchanged principle from v0.1).
- A map view in Papyrus (locations are shown as values; a map is a later piece of work).
- Per-person clearances in Papyrus. Papyrus is system-high; marking enforcement is against the deployment's level.

## Anti-goals

- Inventing names where OpenTelemetry already has them (`geo.*`, `network.*`, `source.*`/`destination.*`, `tls.*`,
  `dns.*`, `http.*`). Using them as-is is what lets other tools read Carnyx output.
- Domain code in Papyrus. Adding a domain must not need a Papyrus change beyond a display name.
- Data above the deployment's classification ever being stored, shown or handed to an agent.

## Approaches considered

1. **Specs only for all domains.** Cheapest; but a contract no receiver has implemented tends to be wrong (VITA 49's
   GPS/INS fields only surfaced once the receiver was written).
2. **Receivers for every domain.** Validates everything; months of parsers for formats no customer has asked for.
3. **Specs for all 11, receivers for five (chosen).** Receivers prove the contract across very different shapes
   (files, serial/NMEA streams, JSON logs, binary UDP) and the emitter core outside RF; the rest stay spec-only.

Within the contract: separate top-level families per domain (chosen, mirrors `rf.*`, keeps each domain's names
self-describing) over one generic `sensor.*` namespace with a domain field (shorter, but every query needs the domain
filter and per-domain detail has nowhere natural to live).

## 1. Contract v0.2

`spec/contract.md` becomes the **Carnyx sensing contract**, v0.2 (still experimental). v0.1 `rf.*` output stays
valid: `rf` is simply the first domain.

### 1.1 Domains

Each domain is a top-level family `<domain>.*` with the same reserved sub-namespaces `rf.*` has today:

| Attribute | Rule |
|---|---|
| `<domain>.contract.version` | `"0.2"` |
| `<domain>.source.format` / `.format_version` | Registered format in that domain |
| `<domain>.source.id` | Stable source identity within the format |
| `<domain>.artifact.id` | Retained original data |
| `<domain>.artifact.sha256` | **New.** Hex SHA-256 of the artifact, on the event that closes it (end of a recording, capture file rotated). Absent while the artifact is still being written. |
| `<domain>.locator.kind` / `<domain>.locator.*` | As v0.1 §4, shared kinds across domains |
| Resource `<domain>.adapter.name` / `.version` | Receiver identity |

An event belongs to exactly one domain. `EventName` stays `<format>.<event>`. The registry (`spec/registry.md`) gains
a Domain column.

Domains and their formats:

| Domain | Formats | Status |
|---|---|---|
| `rf` | `vita49`, `sigmf` (existing); `hdf5`, `pdw`, `smadef`, `ssrf`, `jrfl`, `ewirdb`, `usmtf`, `stix` reserved | implemented / reserved |
| `gnss` | `nmea0183`, `ubx`, `rinex` | **receiver**: `nmea0183`, `ubx` |
| `cyber` | `suricata_eve`, `zeek`, `pcap` (moves here from `rf`) | **receiver**: all three |
| `ais` | `aivdm` | **receiver** |
| `adsb` | `sbs1`, `beast` | **receiver**: `sbs1` |
| `acoustic` | `bwf` (WAV/Broadcast Wave), `raven` (selection tables) | **receiver**: both |
| `radar` | `asterix` (CAT 034, 048, 062), `iq` (vendor) | **receiver**: `asterix` |
| `eoir` | `misb0601` (KLV in STANAG 4609), `nitf` | spec |
| `bus` | `ch10` (IRIG 106: 1553, ARINC 429), `candump` | spec |
| `ot` | `modbus`, `dnp3`, `iec61850` | spec |
| `seismic` | `miniseed`, `segy` | spec |
| `metoc` | `grib2`, `bufr`, `netcdf` | spec |
| `cbrn` | `n42` (ANSI N42.42) | spec |

`cyber` is the packet-capture domain (named for what it senses); traffic fields use OpenTelemetry's `network.*`,
`source.*`, `destination.*`, `tls.*`, `dns.*`, `http.*` as record attributes, not `cyber.*` names.

### 1.2 Locator kinds

v0.1's kinds are shared by every domain, plus:

| Kind | Fields | Use |
|---|---|---|
| `frame_range` | `frame_start` (int), optional `frame_count`, `box` (`x,y,w,h` string) | Video and imagery (eoir) |
| `grid_cell` | `variable` (string), `time_index` (int), `cell` (string, e.g. `i,j` or `lat,lon`) | Gridded data (metoc) |

and an optional `channel` (int) on `sample_range` for multichannel audio and seismic.

### 1.3 Cross-cutting attributes

Any event in any domain MAY carry these. They are not prefixed by domain.

**Location — OpenTelemetry `geo.*`, unchanged.** On the **resource**, `geo.location.lat`/`lon` (plus OTel's
`geo.country.iso_code`, `geo.locality.name` where known) is where the *sensor* is. Receivers fill it from the source
when it reports its own position (VITA 49 formatted GPS, NMEA fix, BWF `iXML` location); otherwise the operator sets it
with the standard `resource` processor. Carnyx adds `geo.location.alt_m` and `geo.location.uncertainty_m`
(not OTel names; registered here) because sensors need height and error.

**`emitter.*` — what was sensed, in every domain.** "Emitter" means whatever produced what was sensed: a radar, a
vessel, an aircraft, a host on a network, a propeller, a footstep.

| Attribute | Type | Meaning |
|---|---|---|
| `emitter.id` | string | Stable within the domain, prefixed by its scheme: `mmsi:366999000`, `icao:a1b2c3`, `ip:10.1.2.3`, `asterix:sac12sic4:trk118`, `ja4:t13d…` |
| `emitter.class` | string | Closed list: `vessel`, `aircraft`, `uas`, `vehicle`, `person`, `host`, `radar`, `comms`, `navigation`, `weather`, `unknown` |
| `emitter.type` | string | Free text, most specific known: `Tanker`, `B738`, `Windows workstation`, `Quadcopter` |
| `emitter.confidence` | double 0–1 | How sure the receiver or its source is about class/type |
| `emitter.geo.location.lat` / `.lon` / `.alt_m` / `.uncertainty_m` | double | Where the emitter is (as opposed to the sensor) |

Domain-specific emitter parameters are attributes under `<domain>.emitter.*` when they are comparable across formats
in that domain (`rf.emitter.pri_us`, `rf.emitter.pw_us`, `rf.emitter.modulation`, `acoustic.emitter.blade_rate_hz`,
`cyber.emitter.ja4`, `adsb.emitter.callsign`, `ais.emitter.ship_type`), otherwise body fields. Each domain spec lists
its `<domain>.emitter.*` names.

**`track.id`** — string. Groups events about the same emitter over time, in any domain. Set by whatever formed the
track (radar CAT 062 track number, AIS MMSI, ADS-B ICAO address, a correlation stage). With it, `track.source`
(string): who formed the track (`asterix:sac12sic4`, `ais`, `carnyx`). Not OTLP `trace_id`: trace tools assume
request-length spans.

**`marking.*` — classification marking.**

| Attribute | Meaning |
|---|---|
| `marking.classification` | `U`, `CUI`, `C`, `S`, `TS` |
| `marking.controls` | Comma list of SCI/dissemination controls, e.g. `NOFORN`, `SI,TK` |
| `marking.releasability` | Comma list of trigraphs/tetragraphs for REL TO, e.g. `USA,FVEY` |
| `marking.banner` | The full portion/banner line as authored, e.g. `SECRET//REL TO USA, FVEY`; authoritative when present |

Receivers do not decide classification. The operator sets marking per pipeline with OpenTelemetry's standard
`attributes` processor (action `insert`, so a marking the source already carried wins). Formats that carry their own
markings (NITF, USMTF, STIX) map them into `marking.*` in their receiver.

**`custody.*` — chain of custody.** A new Carnyx processor, `custodyprocessor`, signs each record:

| Attribute | Meaning |
|---|---|
| `custody.sha256` | SHA-256 of the record's canonical form (§8 of the contract), computed before `custody.*` is added |
| `custody.prev_sha256` | The previous record's `custody.sha256` from the same pipeline: a hash chain, so a gap or edit is detectable |
| `custody.signature` | Ed25519 signature over `custody.sha256` + `custody.prev_sha256`, base64 |
| `custody.key_id` | Which key signed (fingerprint) |

Keys: an Ed25519 key file named in the processor config (`key_file`), its public half exported with
`carnyx-custody pubkey -key <file>` (`carnyx-custody keygen -out <file>` makes one; ocb builds carnyx-otelcol, so the key tool is its own command). (My call: file keys now; PKCS#11/KMS is a later backend behind the same config.)
Together with `<domain>.artifact.sha256`, this proves both the event and the data it points to.

### 1.4 High-rate domains

§7 of v0.1 applies to every domain and is spelled out for the new ones: radar plots, AIS and ADS-B positions are
emitted as track start, change (heading/speed/altitude beyond a configurable threshold), track end, and a periodic
`<format>.summary` per source; Suricata/Zeek flows as alerts and notable events plus periodic summaries. Counts of
what was dropped are in the summaries.

## 2. Domain specs (all 11)

One file per format under `spec/formats/`, as today: source id and version, every event name and when it is
emitted, body fields, `<domain>.emitter.*` and how `emitter.*`/`track.id`/`emitter.geo.*` are filled, locator kind,
timestamp derivation, and golden vectors. Spec-only formats get vectors made from published sample files.

Event names for the five receivers:

| Format | Events |
|---|---|
| `nmea0183`, `ubx` (gnss) | `fix` (position/quality change), `signal_summary` (per-constellation C/N0, satellites used), `jamming` (UBX MON-RF `jamInd` / AGC beyond threshold), `spoofing` (UBX NAV-STATUS `spoofDetState`), `decode_error` |
| `suricata_eve` (cyber) | `alert`, `anomaly`, `flow_summary` |
| `zeek` (cyber) | `notice`, `weird`, `conn_summary`, `ssl_new_ja4` (first sighting of a fingerprint) |
| `pcap` (cyber) | `capture` (file opened/rotated, with `artifact.sha256` on close) — locator `packet_index` for the others |
| `aivdm` (ais) | `track_start`, `track_change`, `track_end`, `static` (ship name/type), `summary` |
| `sbs1` (adsb) | `track_start`, `track_change`, `track_end`, `identification` (callsign), `summary` |
| `bwf` (acoustic) | `recording` (file, sample rate, channels, origin time, `artifact.sha256` on close) |
| `raven` (acoustic) | `detection` (one per selection: time span, frequency band, label → `emitter.class`/`type`), locator `sample_range` with `channel` |
| `asterix` (radar) | `track_start`, `track_change`, `track_end` (CAT 062), `plot_summary` (CAT 048 counts), `status` (CAT 034: north marker, sector, radar health) |

## 3. Receivers (five)

Go, in the existing distribution (`distribution/builder-config.yaml`), each a receiver package like `vita49receiver`:
`gnssreceiver` (serial, TCP, file), `cyberreceiver` (tail EVE/Zeek JSON, watch pcap directory), `aisreceiver` and
`adsbreceiver` (TCP/UDP), `acousticreceiver` (watch BWF directory + Raven tables), `radarreceiver` (ASTERIX over UDP,
multicast). Plus `custodyprocessor`. Each ships with a simulator or sample feed in `cmd/` for `make demo`, golden
vectors, and an end-to-end run into Papyrus like the RF one on 2026-12-03.

Order: contract → `custodyprocessor` → GNSS → AIS/ADS-B → radar → cyber → acoustic. (My call: GNSS first because
jamming/spoofing is the most asked-for and its formats are simplest; AIS/ADS-B and radar next because together they
exercise tracks end to end; cyber and acoustic last.)

## 4. Papyrus

### 4.1 Ingest (any domain, no domain code)

- `telemetry/resolve.ts` recognises a domain by `<domain>.source.format` + `<domain>.source.id`, for any `<domain>`
  matching `[a-z0-9_]+`, not just `rf`. Machine key `<domain>:<format>:<source.id>:<host>`; display names from a
  small table of format names (`nmea0183` → "NMEA 0183"), falling back to the format id.
- Kept attributes extend to `geo.*`, `emitter.*`, `track.*`, `marking.*`, `custody.*` and `<domain>.*`.
- Events gain indexed columns in `telemetry_events`: `domain`, `emitter_id`, `emitter_class`, `track_id`,
  `classification` — so emitters and tracks can be queried without parsing JSON.

### 4.2 Marking enforcement

- A record whose marking is **above** the deployment's `security.classification`, or whose controls the deployment
  doesn't carry, is **rejected at ingest** (counted as rejected in the OTLP partial-success response, with the reason)
  and never stored. A record with no marking is treated as the deployment's level. (My call: reject rather than store
  and hide, because storing above system-high is the failure to prevent.)
- Every event shows its marking (portion mark before the event name, banner in the event panel). Agent tool results
  include each event's marking; exports carry the highest marking in them, using the existing
  `classification-marking.ts`.

### 4.3 Custody

- Papyrus stores each source's custody public keys (added by an administrator on the machine's page, or
  `custody.keys` in `papyrus.yaml`) and verifies `custody.signature` and the hash chain on ingest. Each event shows
  Verified / Unsigned / Failed; a broken chain marks the gap.
- Papyrus countersigns: on receipt it signs `custody.sha256` with the deployment's existing signer (the roster's
  virtual-key signing) and stores the receipt with the event, so it can later prove what it received and when.

### 4.4 Display (generic)

- Attribute families on the machine page: Source (`<domain>.source.*`, `.adapter.*`), Location (`geo.*`), Marking,
  Custody, then the OTel families already there.
- The event list's Readings column learns units by attribute name (Hz, S/s, dBm, knots, ft, dB-Hz), and the Data
  column uses any domain's locator.
- New history tabs when the source has them: **Emitters** (distinct `emitter.id` seen, class, type, last seen, last
  location) and **Tracks** (distinct `track.id`, first/last seen, event count). Clicking opens the existing event
  panel filtered to that emitter or track.
- The event panel adds Emitter, Track, Marking and Custody sections when present.

### 4.5 Agents

- `list_telemetry_sources` gains a `domain` filter.
- New `list_emitters` (filters: domain, class, since, near `lat,lon,radius_km`) and `read_track` (a track's events in
  order). Sources are checked as `telemetry-source`, emitters as `emitter` (§4.6); results carry markings.

### 4.6 Emitters as identities

- Every distinct `emitter.id` becomes an identity: kind `nhi`, `nhiKind: 'emitter'`, `origin: 'telemetry'`, id
  `nhi:emitter-<sha256(tenant, domain, emitter.id) prefix 24>`. One emitter seen by several sensors, or in several
  domains under the same `emitter.id`, is one identity.
- Name: the most human field available (AIS ship name, ADS-B callsign, reverse-DNS or host name for `ip:`), else
  `emitter.type` + the id (`Tanker mmsi:366999000`). Detail line: class · domain · last sensor that saw it.
- Resources → Identities gets a fourth tab, **Emitters**, beside People, Machines and Agents, so the Machines tab
  stays the sensors and services that report. The Emitters tab is a data table with class, type, domains, last seen,
  last location and sensor count, filterable by class and domain.
- An emitter's page is the same layout as a sensor's (header readout, attributes, history frame, event panel); its
  history is every event *about* it, across all sensors and domains (`telemetry_events.emitter_id`), with a Sensor
  column. The sensor's Emitters tab rows open the emitter's page.
- Access: a new resource type `emitter`. The built-in "Telemetry sources (read)" profile also allows `emitter:*`, so
  agents can read emitters by default; an administrator can Request or Block specific emitters or classes in a
  profile. `list_emitters` and `read_track` honour those verdicts.
- Lifecycle: an emitter identity is removed by the hourly maintenance job once it has no events left within
  retention (it reappears if seen again).
- Audit: a new sensor is still audited once ("Identity seen in telemetry"); new emitters are not audited one by one
  (thousands an hour from AIS/ADS-B). The maintenance job writes one `resource.identity.discovered` digest per hour
  with the count of new emitters by class. (My call.)


## 5. Decided after review

- **Emitters are Papyrus identities** (2026-12-03, the user's choice over a tab and agent tools only), so profiles
  can allow or block access per emitter. See §4.6.

## 6. Left to the builder

Exact thresholds for track change events and summary intervals (configurable, with defaults in each format spec);
the units table; how Raven labels map to `emitter.class` (a configurable map with sensible defaults); vector file
choices for spec-only formats.
