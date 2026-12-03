# Format: `vita49` (domain `rf`)

VITA 49.0 / 49.2 (VRT) packet streams, received over UDP.

- `rf.source.id`: the packet stream ID as `0x` + 8 lowercase hex digits
  (`0x0000002a`), or `unidentified` for data packets without a stream ID
  (types 0 and 2).
- `rf.source.format_version`: `49.2` once any VITA 49.2-only header bit has
  been seen on the stream (bit 25, or a command packet type), else `49.0`.
- `Timestamp`: the packet timestamp when TSI is UTC and TSF is none or
  real-time (picoseconds). GPS, other and sample-count/free-running timestamps
  are reported in the body but leave `Timestamp` unset.
- Sensor position: a context packet's formatted GPS field (CIF0 bit 14)
  is decoded into the body (`gps_latitude_deg`, `gps_longitude_deg`,
  `gps_altitude_m`, `gps_speed_mps`, `gps_heading_deg`, `gps_track_deg`,
  `gps_magnetic_variation_deg`, `gps_oui`, `gps_fix_integer_timestamp`) and
  becomes the resource's `geo.location.lat` / `.lon` / `.alt_m` for the
  stream's later events.

Only publicly documented structure is decoded. Fields the decoder cannot
verify are reported as present, never interpreted.

## Events

### `vita49.context_change`

Emitted when a stream's decoded context fields differ from the last context
packet on that stream (always for the first one), or when the context packet's
change indicator (CIF0 bit 31) is set.

| Body field | Type | Meaning |
|---|---|---|
| `stream_id` | string | As `rf.source.id` |
| `sender` | string | UDP source address |
| `packet_type` | int | VITA 49 packet type (always 4: extension context packets, type 5, have vendor-defined payloads and are counted in summaries but never decoded) |
| `tsi`, `tsf` | int | Timestamp type codes |
| `integer_timestamp` | int | Raw integer timestamp |
| `fractional_timestamp` | int | Raw fractional timestamp |
| `change_indicator` | bool | CIF0 bit 31 |
| `fields` | map | Decoded context fields (table below) |
| `changed` | []string | Sorted names of fields that differ from the previous context, including fields that disappeared |
| `present` | []string | Fields present in CIF0 but not decoded |
| `cif_extensions` | bool | CIF1/2/3/7 enabled (their fields are not decoded) |

Context fields (CIF0). Frequencies are 64-bit two's-complement with 20 fractional bits; levels and gains are 16-bit with 7 fractional bits; temperature has 6.

| CIF0 bit | Field | Type / unit |
|---|---|---|
| 30 | `reference_point_id` | int |
| 29 | `bandwidth_hz` | double, Hz |
| 28 | `if_reference_frequency_hz` | double, Hz |
| 27 | `rf_reference_frequency_hz` | double, Hz |
| 26 | `rf_reference_frequency_offset_hz` | double, Hz |
| 25 | `if_band_offset_hz` | double, Hz |
| 24 | `reference_level_dbm` | double, dBm |
| 23 | `gain_stage1_db`, `gain_stage2_db` | double, dB |
| 22 | `over_range_count` | int |
| 21 | `sample_rate_hz` | double, Hz |
| 20 | `timestamp_adjustment_fs` | int, fs |
| 19 | `timestamp_calibration_time` | int, s |
| 18 | `temperature_c` | double, °C |
| 17 | `device_oui`, `device_code` | int |
| 16 | `state_event_indicators` | int (raw word) |
| 15 | `data_payload_format` | string, `0x` + 16 hex digits (raw 64 bits) |
| 14–10 | `formatted_gps`, `formatted_ins`, `ecef_ephemeris`, `relative_ephemeris`, `ephemeris_reference_id` | listed in `present` |
| 9, 8 | `gps_ascii`, `context_association_lists` | listed in `present`; variable length, decoding stops |

### `vita49.stream_summary`

One per stream with traffic, every summary interval (default 1 s). Data packet
payloads are never emitted.

| Body field | Type | Meaning |
|---|---|---|
| `stream_id`, `sender` | string | |
| `packets`, `bytes` | int | Since the last summary |
| `data_packets`, `context_packets` | int | |
| `gaps` | int | Packets missing according to the 4-bit packet count (a lower bound) |
| `first_timestamp_unix_nano`, `last_timestamp_unix_nano` | int | Packet times, when available |
| `dropped_events` | int | Events this adapter failed to deliver since the last summary (only when > 0) |

The adapter tracks at most `max_streams` streams at once (default 10 000).
Packets from streams beyond that are not decoded. Instead, one summary per
interval has `rf.source.id` = `overflow` and body `packets`, `bytes` and
`untracked_packets`.

### `vita49.decode_error` (severity WARN)

| Body field | Type | Meaning |
|---|---|---|
| `error` | string | Decoder error |
| `sender` | string | UDP source address |
| `datagram_bytes` | int | Datagram length |
| `suppressed` | int | Errors not reported individually because of rate limiting (only on the summary record) |

## Locators

- With a SigMF recording of the stream configured: `sample_range` into the
  recording's `.sigmf-data` file. `sample_start` = round((event time − first
  capture `core:datetime`) × `core:sample_rate`). Summaries also carry `sample_count`.
- With only an artifact ID configured: `time_range` with `start_unix_nano`
  (and `end_unix_nano` for summaries).
- Events without a source time carry no locator.

## Golden vectors

`testdata/vectors/vita49/<case>/input.bin` is a sequence of datagrams, each
prefixed by its length as a big-endian uint32. `meta.json` gives:

- `start_unix_nano`: observed time of datagram 0. Datagram *i* is observed at
  `start_unix_nano + i × step_ns`.
- `sender`: the UDP source address of every datagram.
- `ticks_after`: indexes of datagrams after which the summary interval ends.
  Summaries and the rate-limited error count are emitted at that point, with
  that datagram's observed time.
- `artifact_id` (optional): the artifact ID template (`{stream_id}` expanded).

The adapter runs with a 60 s stream timeout and a limit of 10 decode errors
per summary interval. Inputs are regenerated with
`go run testdata/vectors/vita49/gen.go`. The `context-retune` case includes the
hand-written packets from the decoder tests.
