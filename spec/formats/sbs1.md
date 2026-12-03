# Format: `sbs1` (domain `adsb`)

SBS-1 "BaseStation" CSV lines (`MSG,<1–8>,…`), as served by dump1090 and
readsb on port 30003. Only `MSG` lines are mapped; `SEL`, `ID`, `AIR`, `STA`
and `CLK` are counted.

- `adsb.source.id`: the configured `source_id`, otherwise the feed endpoint.
- `adsb.source.format_version`: not set.
- `Timestamp`: the message's generated date and time (fields 7–8), read as
  UTC.
- Locator: `byte_range` into the receiver's recording when `record_path` is
  set.

## Tracks

Each 24-bit ICAO address is a track: `track.id` = `emitter.id` =
`icao:<6 lowercase hex>`, `track.source` `adsb`, `emitter.class`
`aircraft`. `emitter.geo.location.*` is the last position, altitude in
meters. A value reported for the first time (the first velocity after a
position) does not count as a change.

Default thresholds: heading 15°, speed 25 kt, altitude 1000 ft, refresh
1 min, timeout 1 min.

## Events

| Event | When | Severity | Body |
|---|---|---|---|
| `sbs1.track_start` | first position of an address | `INFO` | `icao`, `transmission_type`, `lat`, `lon`, `altitude_ft`, `on_ground` |
| `sbs1.track_change` | threshold or refresh | `INFO` | plus `speed_kt`, `heading_deg`, `vertical_rate_fpm`, `changed` |
| `sbs1.track_end` | no message for the timeout | `INFO` | last state, `first_seen_unix_nano`, `last_seen_unix_nano`, `updates`, `reason` |
| `sbs1.identification` | the callsign changes, a known squawk changes, or an emergency squawk (7500, 7600, 7700) or emergency flag appears | `WARN` on emergency, else `INFO` | `icao`, `callsign`, `squawk`, `emergency` (`hijack`, `radio_failure`, `emergency`), `transmission_type`, `vertical_rate_fpm` |
| `sbs1.summary` | every `summary_interval` (10 s) | `INFO` | `messages`, `by_type`, `live_tracks`, `tracks_refused`, `decode_errors` |
| `sbs1.decode_error` | a malformed line | `WARN` | `error` |

## `adsb.emitter.*`

| Attribute | Meaning |
|---|---|
| `adsb.emitter.callsign` | flight identification (display name) |
| `adsb.emitter.squawk` | Mode 3/A code, 4 octal digits |
