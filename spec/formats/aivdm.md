# Format: `aivdm` (domain `ais`)

AIS sentences (`!AIVDM` received, `!AIVDO` own ship; any talker) from a
shore receiver or a feed, optionally with NMEA 4.10 TAG blocks
(`\c:<unix>*hh\`). Multi-sentence messages are reassembled by sequence id
and channel. Message types 1, 2, 3 (Class A position), 18 (Class B
position), 5 (Class A static) and 24 (Class B static) are mapped; others are
counted.

- `ais.source.id`: the configured `source_id`, otherwise the feed endpoint.
- `ais.source.format_version`: not set.
- `Timestamp`: the TAG block's `c:` time; otherwise unset (AIS carries only a
  UTC second).
- Locator: `byte_range` into the receiver's recording when `record_path` is
  set.

## Tracks

Each MMSI is a track: `track.id` = `emitter.id` = `mmsi:<9 digits>`,
`track.source` `ais`. `emitter.class` is read from the MMSI (ITU-R M.585):
`111…` `aircraft` (SAR), `99…` and `970`–`974` `navigation`, otherwise
`vessel`. `emitter.type` is the ship type name once static data is known.
`emitter.geo.location.lat`/`.lon` is the reported position.

Default thresholds: course change 15°, speed change 3 kt, refresh 5 min,
timeout 10 min, at most 20 000 live tracks (`tracks_refused` counts the
rest).

## Events

| Event | When | Body |
|---|---|---|
| `aivdm.track_start` | first position of an MMSI | `mmsi`, `message_type`, `channel`, `lat`, `lon`, `speed_kt`, `course_deg`, `heading_deg`, `nav_status` |
| `aivdm.track_change` | a threshold is crossed or the refresh interval passes | as `track_start`, plus `changed` (the fields that crossed, or `refresh`) |
| `aivdm.track_end` | no message for the timeout | last kinematics, `first_seen_unix_nano`, `last_seen_unix_nano`, `updates`, `reason` `timeout` |
| `aivdm.static` | static data first seen or changed | `mmsi`, `message_type`, `name`, `callsign`, `imo`, `ship_type`, `ship_type_name`, `destination`, `draught_m`, `length_m`, `beam_m` |
| `aivdm.summary` | every `summary_interval` (1 min) | `messages`, `by_type`, `live_tracks`, `tracks_refused`, `decode_errors` |
| `aivdm.decode_error` | a bad checksum, an unassembled fragment, an undecodable payload (`WARN`) | `error` |

## `ais.emitter.*`

| Attribute | Meaning |
|---|---|
| `ais.emitter.name` | vessel name (display name) |
| `ais.emitter.callsign` | radio callsign |
| `ais.emitter.ship_type` | ship type number (0–99) |
