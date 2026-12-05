# Format: `asterix` (domain `radar`)

EUROCONTROL ASTERIX data blocks over UDP (unicast or multicast), one or
more blocks per datagram. Categories mapped: **034** (monoradar service
messages), **048** (monoradar target reports, "plots") and **062** (system
tracks). Records of other categories are counted. Items are read with the
category's UAP, including compound, repetitive and explicit items, so
unknown items are skipped by length.

- `radar.source.id`: the record's data source identifier (I034/010,
  I048/010, I062/010) as `sac<SAC>sic<SIC>`.
- `radar.source.format_version`: not set. The body's `category` names the
  category.
- `Timestamp`: the record's time of day (I034/030, I048/140, I062/070) on
  the UTC day nearest the observed time.
- Sensor position: I034/120 (radar position, WGS-84) is the resource's
  `geo.location.lat`/`.lon`/`.alt_m`.
- Locator: `byte_range` of the record in the receiver's recording, when
  `record_path` is set.

## Tracks

CAT 062 system tracks are tracks: `track.id` `asterix:sac<S>sic<I>:cat062:trk<N>`
(I062/040), `track.source` `asterix:sac<S>sic<I>`. The emitter is
`icao:<address>` when the track carries a Mode S address (I062/380
subfield ADR), so it matches ADS-B; otherwise `emitter.id` is the track id.
`emitter.class` is `aircraft` when a Mode S address, Mode 3/A code or
callsign is known, otherwise `unknown`. `emitter.geo.location.*` is the
track's WGS-84 position (I062/105) and flight level (I062/136) in meters.

Default thresholds: heading 15°, speed 25 kt, altitude 1000 ft, refresh
1 min, timeout 30 s.

CAT 048 plots are not emitted one by one; they are counted into
`plot_summary` with the Mode S addresses seen.

### CAT 048 local tracks *(proposed, not implemented)*

A CAT 048 record carrying I048/161 (track number) is a report from the
radar's own tracker, not a bare plot. Many feeds come from a single radar
with no CAT 062 system tracker behind it. Their tracks are tracks too, and
they use the same `track_start`, `track_change` and `track_end` events as
CAT 062:

- `track.id` `asterix:sac<S>sic<I>:cat048:trk<N>` (I048/161, 12 bits),
  `track.source` `asterix:sac<S>sic<I>`. The `cat048` segment keeps a
  radar's local track numbers apart from CAT 062 system track numbers when
  one SAC/SIC sends both.
- `emitter.id` and `emitter.class` follow the CAT 062 rules, using I048/220
  (Mode S address), I048/070 (Mode 3/A) and I048/240 (aircraft
  identification).
- I048/170 (track status):
  - CNF = 1 (tentative): the track is not started until it is confirmed,
    unless `cat048.tentative` is `true`.
  - GHO = 1 (ghost): the track is not started. It is counted as
    `ghost_tracks` in `plot_summary`.
  - TRE = 1 (end of track): `track_end` with reason `track_service_end`.
- Position: I048/042 (calculated X/Y, radar-centred) is preferred. Without
  it, I048/040 (measured slant range and azimuth) is used, reduced to
  ground range with the track's altitude when one is known. Both are
  projected onto WGS-84 from the radar's position: I034/120 from the same
  SAC/SIC, otherwise `cat048.radars.<sacSsicI>` in the config (`lat`,
  `lon`, `alt_m`). With no radar position the events are still emitted, with
  no `lat`, `lon` or `emitter.geo.location.*`. Their body still carries the
  measured and calculated fields below.
- Speed and track angle come from I048/200.

Records with I048/161 are counted as `track_reports` in `plot_summary`, and
records without it as `plots`. Track reports are not counted as plots.

### Measured, reported and calculated values *(proposed, not implemented)*

One ASTERIX record can carry the same quantity more than once: a measured
range and azimuth next to a tracker's calculated position, or a transponder's
pressure flight level next to a 3D radar's measured height. Each one is kept
in its own body field and never merged with the others. A consumer must
always be able to tell which value it has.

The summary fields `lat`, `lon`, `altitude_ft`, `speed_kt` and `heading_deg`
drive the track thresholds and `emitter.geo.location.*`. Each is paired with
a field that says where its value came from:

| Field | Values |
|---|---|
| `position_source` | `tracker_calculated` (I048/042, I062/105), `radar_measured` (I048/040) |
| `altitude_source` | `tracker_calculated` (I062/130, I062/135), `aircraft_reported` (I048/090, I062/136), `radar_measured` (I048/110) |
| `velocity_source` | `tracker_calculated` (I048/200, I062/185) |

`altitude_ft` is taken from the first of these that the record carries:

- CAT 062: I062/130 geometric, then I062/135 barometric, then I062/136
  flight level × 100.
- CAT 048: I048/110 3D height, then I048/090 flight level × 100.

When `altitude_source` changes between two updates, the change does not count
as an altitude change. Geometric and barometric altitude can differ by
hundreds of feet, and a switch between sources must not fire
`track_change`. `changed` lists `altitude_source` instead.

`heading_deg` is the track angle, meaning the direction of travel over the
ground, as in `sbs1`. It is not the direction the aircraft's nose points.

The individual values, each present only when its item is:

| Category | Body field | Item | Kind |
|---|---|---|---|
| 048 | `measured_range_nm`, `measured_azimuth_deg` | I048/040 | radar-measured, slant |
| 048 | `calc_x_nm`, `calc_y_nm` | I048/042 | tracker-calculated, radar-centred, Y toward north |
| 048 | `flight_level`, `flight_level_validated`, `flight_level_garbled` | I048/090 (V, G bits) | aircraft-reported |
| 048 | `height_3d_ft` | I048/110 | radar-measured |
| 048 | `doppler_speed_ms`, `doppler_doubtful` | I048/120 subfield CAL | radar-measured, along the line of sight, signed as the item defines |
| 048 | `ground_speed_kt`, `track_angle_deg` | I048/200 | tracker-calculated |
| 048 | `track_type`, `climb_state`, `tentative`, `doubtful`, `manoeuvre` | I048/170 (RAD, CDM, CNF, DOU, MAH) | tracker status |
| 062 | `vx_ms`, `vy_ms` | I062/185 | tracker-calculated |
| 062 | `geo_alt_ft` | I062/130 | tracker-calculated |
| 062 | `baro_alt_ft`, `baro_alt_qnh_corrected` | I062/135 | tracker-calculated |
| 062 | `flight_level` | I062/136 | aircraft-reported |
| 062 | `climb_fpm` | I062/220 | tracker-calculated |

These fields appear on `track_start` and `track_change`, and on `track_end`
as part of the last state. They are body fields, so the contract needs no
new attributes (contract §8). Items not listed here stay in the original
record, which the `byte_range` locator points to.

### ACAS resolution advisories *(proposed, not implemented)*

I048/260 carries the 56-bit Mode S MB field of BDS 3,0: the resolution
advisory (RA) that an aircraft's collision avoidance system (ACAS/TCAS) is
currently issuing. An RA is a safety event, so each one is reported as its
own `asterix.acas_ra` event rather than counted.

- The aircraft is identified by its Mode S address (I048/220), otherwise by
  its track id. Its attributes are those of its track, when it has one.
- An event is emitted when an aircraft's RA (ARA, RAC, MTE, TTI and TID)
  differs from the last one reported for it, and once when RAT changes to 1
  (the RA ended). A report repeated on every scan is not re-emitted. The
  last RA per aircraft is forgotten after the track timeout.
- The ARA and RAC bits are carried as received in `ara_bits` and
  `rac_bits`, and are also decoded into words (below). A consumer can always
  check the words against the raw bits.
- When TTI = 1, the threat is another Mode S aircraft. `threat_emitter_id`
  is `icao:<address>`, so a consumer can join it to that aircraft's track.

#### Decoding the advisory

Bits are numbered as in ICAO Annex 10 Volume IV §4.3.8.4.2.2, where the
14 ARA bits are 41–54 and the 4 RAC bits are 55–58. In the MB field these
are bits 9–22 and 23–26. The decoding below covers ACAS II (TCAS II
versions 7.0 and 7.1). Bit 47 and bits 48–54 are reserved for ACAS III and
are kept only in `ara_bits`. **Before this ships, the implementation must be
checked against the Annex 10 text and against recorded RAs from a real
feed.**

**One threat, or several threats needing the same sense** (ARA bit 41 = 1,
MTE = 0):

| Bit | 0 | 1 | Field |
|---|---|---|---|
| 42 | upward sense | downward sense | `sense` `up` or `down` |
| 43 | — | increased rate | `increased_rate` |
| 44 | — | sense reversal | `reversal` |
| 45 | — | altitude crossing | `crossing` |
| 46 | vertical speed limit (preventive) | positive (corrective) | `advisory_type` `preventive` or `corrective` |

`advisory`, from the sense and type:

| | Corrective | Preventive |
|---|---|---|
| Up | `climb` | `limit descent` |
| Down | `descend` | `limit climb` |

The words are prefixed with `increase ` for an increased rate, `reversal: `
for a sense reversal, and `crossing ` for an altitude crossing, in that
order: for example `reversal: crossing climb`, `increase descend`.

**Several threats needing different senses** (ARA bit 41 = 0, MTE = 1):
`sense` is `both`, `multiple_threat` is `true`.

| Bit | Meaning when 1 |
|---|---|
| 42 | an RA requires a correction in the upward sense |
| 43 | an RA requires a positive climb |
| 44 | an RA requires a correction in the downward sense |
| 45 | an RA requires a positive descent |
| 46 | an RA requires a crossing |
| 47 | an RA is a sense reversal |

`advisory` is `upward: <word>; downward: <word>`. For each sense the word is
`climb` or `descend` when the positive bit (43 or 45) is set, otherwise
`limit descent` or `limit climb` when the correction bit (42 or 44) is set.
A sense with neither bit set is left out. `crossing` and `reversal` are set
from bits 46 and 47.

**No vertical RA** (ARA bit 41 = 0, MTE = 0): `advisory` is `none` when
the RA has not ended. When RAT = 1, `advisory` is `clear of conflict`
whatever the ARA bits say.

**Complements** (RAC). `complements` lists the bits that are set:

| Bit | Word |
|---|---|
| 55 | `do not pass below` |
| 56 | `do not pass above` |
| 57 | `do not turn left` |
| 58 | `do not turn right` |

## Events

| Event | When | Severity | Body |
|---|---|---|---|
| `asterix.track_start` | a new track number | `INFO` | `track_number`, `category`, `lat`, `lon`, `altitude_ft`, `speed_kt`, `heading_deg`, `climb_fpm`, `mode_3a`, `mode_s`, `callsign`, `coasting`, `monosensor`; *proposed:* `position_source`, `altitude_source`, `velocity_source` and the measured, reported and calculated fields above |
| `asterix.track_change` | threshold or refresh | `INFO` | as `track_start`, plus `changed` |
| `asterix.track_end` | I062/080 TSE (track service end), or no update for the timeout | `INFO` | last state, `first_seen_unix_nano`, `last_seen_unix_nano`, `duration_s`, `updates`, `reason` (`track_service_end`, `timeout`) |
| `asterix.status` | a CAT 034 message changing the radar's state, or a jamming strobe | `WARN` for a strobe, else `INFO` | `message_type`, `sac`, `sic`, `rotation_s`, `sector_deg`, `operational`, `overload`, `reason` (`first`, `operational_change`, `overload_change`, `rotation_change`, `jamming_strobe`) |
| `asterix.acas_ra` *(proposed)* | an aircraft's ACAS resolution advisory starts, changes or ends (I048/260) | `WARN` | `category`, `track_number`, `mode_s`, `mode_3a`, `callsign`, `advisory`, `advisory_type`, `sense`, `increased_rate`, `reversal`, `crossing`, `complements`, `ara_bits` (14-character binary string), `rac_bits` (4-character binary string), `terminated`, `multiple_threat`, `threat_type` (`none`, `mode_s`, `range_bearing_altitude`, `reserved`), `threat_emitter_id` (TTI = 1), `threat_altitude_ft`, `threat_range_nm`, `threat_bearing_deg` (TTI = 2), `mb_hex`, last known `lat`, `lon`, `altitude_ft` |
| `asterix.plot_summary` | every `summary_interval` (10 s) | `INFO` | `records`, `plots`, `by_type`, `north_markers`, `mode_s_addresses`, `live_tracks`, `tracks_refused`; *proposed:* `track_reports`, `ghost_tracks`, `acas_ra_reports` |
| `asterix.decode_error` | a truncated block or a record without its data source (`WARN`) | `WARN` | `error`, `sender` |

A rotation period change of more than `rotation_change_s` (0.5 s) is a
`rotation_change`. On a jamming strobe (CAT 034 message type 4) the
attributes carry `emitter.class` `unknown`, `emitter.type` `Radar jammer` and
`radar.emitter.bearing_deg`.

## `radar.emitter.*`

| Attribute | Meaning |
|---|---|
| `radar.emitter.callsign` | target identification (display name) |
| `radar.emitter.mode_3a` | Mode 3/A code, 4 octal digits |
| `radar.emitter.bearing_deg` | bearing of a jamming strobe |
