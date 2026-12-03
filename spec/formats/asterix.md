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

CAT 062 system tracks are tracks: `track.id` `asterix:sac<S>sic<I>:trk<N>`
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

## Events

| Event | When | Severity | Body |
|---|---|---|---|
| `asterix.track_start` | a new track number | `INFO` | `track_number`, `category`, `lat`, `lon`, `altitude_ft`, `speed_kt`, `heading_deg`, `climb_fpm`, `mode_3a`, `mode_s`, `callsign`, `coasting`, `monosensor` |
| `asterix.track_change` | threshold or refresh | `INFO` | as `track_start`, plus `changed` |
| `asterix.track_end` | I062/080 TSE (track service end), or no update for the timeout | `INFO` | last state, `first_seen_unix_nano`, `last_seen_unix_nano`, `duration_s`, `updates`, `reason` (`track_service_end`, `timeout`) |
| `asterix.status` | a CAT 034 message changing the radar's state, or a jamming strobe | `WARN` for a strobe, else `INFO` | `message_type`, `sac`, `sic`, `rotation_s`, `sector_deg`, `operational`, `overload`, `reason` (`first`, `operational_change`, `overload_change`, `rotation_change`, `jamming_strobe`) |
| `asterix.plot_summary` | every `summary_interval` (10 s) | `INFO` | `records`, `plots`, `by_type`, `north_markers`, `mode_s_addresses`, `live_tracks`, `tracks_refused` |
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
