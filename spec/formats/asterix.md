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
  (the RA ended). A report repeated on every scan is not re-emitted.
  Transponders keep reporting an RA for 18 s after it ends, and this rule
  keeps that from repeating the event. The last RA per aircraft is forgotten
  after the track timeout.
- The ARA and RAC bits are carried as received in `ara_bits` and
  `rac_bits`, and are also decoded into words (below). A consumer can always
  check the words against the raw bits.
- When TTI = 1, the threat is another Mode S aircraft. `threat_emitter_id`
  is `icao:<address>`, so a consumer can join it to that aircraft's track.

#### Records that are not RAs

Radars are known to send I048/260 content that is not a real RA. Neither of
these cases produces an `acas_ra` event:

- **The first byte is not `0x30`.** The MB field holds a different register,
  usually because two radars asked one transponder for different registers
  at once (a "BDS swap", ICAO APAC DAPs WG/4 IP/03). The record is counted
  as `acas_ra_invalid` in `plot_summary`.
- **The rest of the field is all zeros** (`30 00 00 00 00 00 00`). This is
  the normal content when no RA is active. Some radars send it as if it were
  an RA (ICAO APAC DAPs WG/3 IP/10). The record is counted as
  `acas_ra_empty`.

#### Bit layout

MB bits are numbered 1–56. ICAO Annex 10 Volume IV §4.3.8.4.2.2 numbers
the same bits 33–88 of the reply, so ARA bit 41 is MB bit 9. Bit numbers
below are reply bits, as in Annex 10.

Since Amendment 91, BDS 3,0 has two layouts: one for TCAS II
(§4.3.8.4.2.2.1) and one for ACAS X (§4.3.8.4.2.2.2). The RMF subfield
(bits 53–54) says which layout applies. In TCAS II reports these bits fall
inside the reserved ARA bits 48–54, which are 0.

| RMF | Layout | Decoding |
|---|---|---|
| 0 | TCAS II, all versions | below, "TCAS II" |
| 1 | ACAS X | below, "ACAS X" |
| 2 | reserved for ACAS III | raw bits only, `advisory` unset |
| 3 | unallocated | raw bits only, `advisory` unset |

`ra_format` in the body is `tcas`, `acas_x`, `acas_iii` or `unallocated`.

**Fields in both layouts:**

| Reply bits | MB bits | Field |
|---|---|---|
| 33–40 | 1–8 | BDS code, `0x30` |
| 55–58 | 23–26 | RAC, RA complements received from other ACAS aircraft |
| 59 | 27 | RAT, RA terminated |
| 60 | 28 | MTE, multiple threat encounter |

#### TCAS II (RMF = 0)

| Reply bits | MB bits | Field |
|---|---|---|
| 41–54 | 9–22 | ARA, 14 bits. Bits 48–54 are reserved for ACAS III |
| 61–62 | 29–30 | TTI, threat type indicator, 2 bits |
| 63–88 | 31–56 | TID, threat identity |

**ARA bit 41 = 1** (an RA is active, MTE 0 or 1):

| Bit | 0 | 1 | Field |
|---|---|---|---|
| 42 | preventive | corrective | `advisory_type` |
| 43 | upward sense | downward sense | `sense` `up` or `down` |
| 44 | — | increased rate | `increased_rate` |
| 45 | — | sense reversal | `reversal` |
| 46 | — | altitude crossing | `crossing` |
| 47 | vertical speed limit | positive | `vertical_speed_limit` (`true` when 0) |

`advisory`, from the type, positive/limit and sense:

| | Up | Down |
|---|---|---|
| Corrective, positive | `climb` | `descend` |
| Corrective, vertical speed limit | `reduce descent` | `reduce climb` |
| Preventive | `limit descent` | `limit climb` |

The words are prefixed with `increase ` for an increased rate, `reversal: `
for a sense reversal, and `crossing ` for an altitude crossing, in that
order: for example `reversal: crossing climb`, `increase descend`.

**ARA bit 41 = 0, MTE = 1** (several threats needing different senses):
`sense` is `both` and `multiple_threat` is `true`.

| Bit | Meaning when 1 |
|---|---|
| 42 | an RA requires a correction in the upward sense |
| 43 | an RA requires a positive climb |
| 44 | an RA requires a correction in the downward sense |
| 45 | an RA requires a positive descent |
| 46 | an RA requires a crossing |
| 47 | an RA is a sense reversal |

`advisory` is `upward: <word>; downward: <word>`. For each sense the word is
`climb` or `descend` when its positive bit (43 or 45) is set, otherwise
`reduce descent` or `reduce climb` when its correction bit (42 or 44) is
set. A sense with neither bit set is left out. `crossing` and `reversal`
are set from bits 46 and 47.

**ARA bit 41 = 0, MTE = 0**: no vertical RA has been generated (Annex 10
§4.3.8.4.2.2.1, Note 1), and `advisory` is `none`.

**Threat identity** (TTI):

| TTI | `threat_type` | TID |
|---|---|---|
| 0 | `none` | not used |
| 1 | `mode_s` | bits 63–86: the threat's 24-bit address, as `threat_emitter_id` `icao:<address>` |
| 2 | `range_bearing_altitude` | bits 63–75: altitude, TIDA. Bits 76–82: range, TIDR. Bits 83–88: bearing, TIDB |
| 3 | `reserved` | not used |

TIDA is a 13-bit Mode C altitude code, in the same bit order as Annex 10's
other Mode C fields: C1 A1 C2 A2 C4 A4 0 B1 D1 B2 D2 B4 D4. It is decoded
as a Gillham code into `threat_altitude_ft`. TIDR and TIDB are decoded as
in the ACAS X layout below.

#### ACAS X (RMF = 1)

From Annex 10 Volume IV §4.3.8.4.2.2.2 as amended by Amendment 91:

| Reply bits | MB bits | Field |
|---|---|---|
| 41 | 9 | 1 when one vertical sense has been generated, in a single- or multi-threat encounter. 0 when different senses have been generated (MTE = 1), or when there is no RA (MTE = 0) |
| 42 | 10 | crossing, `crossing` |
| 43 | 11 | 0 upward sense, 1 downward sense, `sense` |
| 44–47 | 12–15 | strength, 4 bits, `strength` |
| 48–50 | 16–18 | AHRA, horizontal RA, always 0 |
| 51–52 | 19–20 | LDI, low-level descend inhibit, `descend_inhibit` |
| 53–54 | 21–22 | RMF = 1 |
| 61 | 29 | CNT, a follow-on message exists, `continuation` |
| 62 | 30 | TTI: 0 altitude, range and bearing; 1 aircraft address |
| 63–86 | 31–54 | TID |
| 87 | 55 | DSI, the threat is designated for Xo, `designated` |
| 88 | 56 | SPI. In a single-threat encounter, the RA is suppressed and not announced to the crew (`suppressed`). In a multi-threat encounter, another threat is designated for Xo (`other_designated`) |

`advisory`, from the strength and the sense:

| Strength | Annex 10 meaning | `advisory` (up / down) |
|---|---|---|
| 0 | clear of conflict | `clear of conflict` |
| 1 | monitor vertical speed | `monitor vertical speed` |
| 2 | level-off; weakening of positive RA | `level off` |
| 3 | level-off; corrective when climbing/descending | `level off` |
| 4 | climb/descend at 1500 ft/min | `climb` / `descend` |
| 5 | reversal to climb/descend | `reversal: climb` / `reversal: descend` |
| 6 | increase climb/descend | `increase climb` / `increase descend` |
| 7 | maintain rate; at current rate > 1500 ft/min | `maintain climb` / `maintain descend` |
| 8 | reversal to maintain | `reversal: maintain climb` / `reversal: maintain descend` |
| 9 | level-off; reversal to corrective negative RA | `reversal: level off` |
| 10 | monitor vertical speed; following descend RA, descend inhibited | `monitor vertical speed` |
| 11 | monitor vertical speed; reversal to preventive negative RA | `reversal: monitor vertical speed` |
| 12, 13 | unallocated | unset |
| 14 | preventive multi-threat level off (MTLO) while level | `level off` |
| 15 | corrective MTLO while climbing/descending | `level off` |

`crossing ` comes before the sense word when bit 42 is set, for example
`crossing climb`. `advisory_text` carries the Annex 10 meaning from the
table as written, so the detail lost in the short words is kept.

`descend_inhibit` (LDI): `none` (0), `increase_descend` (1),
`descend` (2), `all` (3).

TID: when TTI = 1, bits 63–86 are the threat's address, as
`threat_emitter_id`. When TTI = 0:

- **TIDA** (bits 63–73): an 11-bit binary altitude in 100 ft steps. 0 is
  no data. 1 is below −950 ft. Code n ≥ 2 is the band from
  (100n − 1150) ft to (100n − 1050) ft, reported as its centre,
  (100n − 1100) ft.
- **TIDR** (bits 74–80): range. 0 is no estimate. 1 is less than
  0.05 NM. Codes 2–126 are (n − 1)/10 NM ± 0.05. 127 is more than
  12.55 NM. 0 and 127 leave `threat_range_nm` unset.
- **TIDB** (bits 81–86): bearing relative to the ACAS aircraft's heading.
  0 is no estimate. Codes 1–60 are between 6(n − 1)° and 6n°, reported as
  the centre in `threat_relative_bearing_deg`. 61–63 are not assigned. 0
  and 61–63 leave it unset.

#### Both layouts

**RA ended** (RAT = 1): `advisory` is `clear of conflict`, and
`ended_advisory` holds the words the ARA bits still decode to. Annex 10
requires the transponder to keep reporting an RA for 18 ± 1 s after it
ends (§4.3.8.4.2.2.2.5, Note 1).

**Complements** (RAC). These are restrictions received from the other ACAS
aircraft in the encounter. `complements` lists the bits that are set:

| Bit | Word |
|---|---|
| 55 | `do not pass below` |
| 56 | `do not pass above` |
| 57 | `reserved_57`. Reserved for horizontal coordination in ACAS X. Some decoders call it "do not turn left" |
| 58 | `reserved_58`. Reserved for horizontal coordination in ACAS X. Some decoders call it "do not turn right" |

#### Test vector

From a real RA recorded at Incheon (ICAO APAC DAPs WG/3 IP/10):
I048/260 = `30 C2 00 29 F4 09 B6`. RMF is 0, so the TCAS II layout
applies. It must decode to:

| Field | Value |
|---|---|
| `ra_format` | `tcas` |
| `advisory` | `clear of conflict` |
| `ended_advisory` | `climb` |
| `advisory_type` | `corrective` |
| `sense` | `up` |
| `vertical_speed_limit` | `false` |
| `complements` | empty |
| `terminated` | `true` |
| `multiple_threat` | `false` |
| `threat_type` | `range_bearing_altitude` |
| `threat_altitude_ft` | 18900 (TIDA `0111110100000`) |
| `threat_range_nm` | 3.7 |
| `threat_relative_bearing_deg` | 321 |

There is no ACAS X test vector yet. One must be taken from a real feed or
built from the Annex 10 tables before that layout ships.

#### Sources

- **ICAO Annex 10 Volume IV, Amendment 91** (the ICAO State letter
  reproduced in APAC SURICG/7 IP/04, 2022). It gives verbatim the full
  ACAS X layout above and the RAT, MTE, TIDR, TIDB and RMF codings. It also
  confirms for TCAS II the 14-bit ARA (41–54), RAC (55–58), RAT (59), MTE
  (60), and that ARA bit 41 = 0 with MTE = 0 means no vertical RA.
- **The TCAS II bit meanings for ARA bits 42–47 and TTI/TID** are not in
  that text, which leaves the unchanged TCAS II section out. They were
  checked against three independent decoders, which agree:
  - J. Sun, *The 1090 MHz Riddle*, ACAS chapter
    (mode-s.org/1090mhz/content/mode-s/4-acas.html)
  - pyModeS, `decoder/bds/bds30.py`
  - rs1090, `decode/bds/bds30.rs`
- **The Mode C bit order** comes from the Annex 10 Amendment 91 text for
  the RA broadcast's CAC field. The test vector's altitude was decoded two
  independent ways (an XOR table and Gray-to-binary), which agree on
  18,900 ft.
- **The test vector and the invalid-record cases** come from ICAO APAC
  DAPs WG/3 IP/10 (ROK) and DAPs WG/4 IP/03 (CHN).

## Events

| Event | When | Severity | Body |
|---|---|---|---|
| `asterix.track_start` | a new track number | `INFO` | `track_number`, `category`, `lat`, `lon`, `altitude_ft`, `speed_kt`, `heading_deg`, `climb_fpm`, `mode_3a`, `mode_s`, `callsign`, `coasting`, `monosensor`; *proposed:* `position_source`, `altitude_source`, `velocity_source` and the measured, reported and calculated fields above |
| `asterix.track_change` | threshold or refresh | `INFO` | as `track_start`, plus `changed` |
| `asterix.track_end` | I062/080 TSE (track service end), or no update for the timeout | `INFO` | last state, `first_seen_unix_nano`, `last_seen_unix_nano`, `duration_s`, `updates`, `reason` (`track_service_end`, `timeout`) |
| `asterix.status` | a CAT 034 message changing the radar's state, or a jamming strobe | `WARN` for a strobe, else `INFO` | `message_type`, `sac`, `sic`, `rotation_s`, `sector_deg`, `operational`, `overload`, `reason` (`first`, `operational_change`, `overload_change`, `rotation_change`, `jamming_strobe`) |
| `asterix.acas_ra` *(proposed)* | an aircraft's ACAS resolution advisory starts, changes or ends (I048/260) | `WARN` | `category`, `track_number`, `mode_s`, `mode_3a`, `callsign`, `ra_format`, `advisory`, `ended_advisory`, `advisory_text` (ACAS X), `strength` (ACAS X), `descend_inhibit` (ACAS X), `continuation` (ACAS X), `designated` (ACAS X), `suppressed` (ACAS X), `other_designated` (ACAS X), `advisory_type`, `sense`, `vertical_speed_limit`, `increased_rate`, `reversal`, `crossing`, `complements`, `ara_bits` (14-character binary string), `rac_bits` (4-character binary string), `terminated`, `multiple_threat`, `threat_type` (`none`, `mode_s`, `range_bearing_altitude`, `reserved`), `threat_emitter_id` (TTI = 1), `threat_altitude_ft`, `threat_range_nm`, `threat_relative_bearing_deg`, `mb_hex`, last known `lat`, `lon`, `altitude_ft` |
| `asterix.plot_summary` | every `summary_interval` (10 s) | `INFO` | `records`, `plots`, `by_type`, `north_markers`, `mode_s_addresses`, `live_tracks`, `tracks_refused`; *proposed:* `track_reports`, `ghost_tracks`, `acas_ra_reports`, `acas_ra_invalid`, `acas_ra_empty` |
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
