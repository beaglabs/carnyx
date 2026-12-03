# Format: `ubx` (domain `gnss`)

u-blox UBX binary frames: `NAV-PVT` (fix), `NAV-SAT` (signals),
`NAV-STATUS` (spoofing detection) and `MON-RF` (jamming). Frames may be
interleaved with NMEA ([nmea0183.md](nmea0183.md)); the source id, sensor
position, time, locator and the `fix`, `signal_summary` and `decode_error`
events are as there, with `ubx.` names. A bad UBX checksum is a
`ubx.decode_error`.

- `gnss.source.format_version`: not set.
- `Timestamp`: `NAV-PVT` UTC date and time when `validDate` and `validTime`
  are set.

## Events

### `ubx.fix`, `ubx.signal_summary`, `ubx.decode_error`

As in [nmea0183.md](nmea0183.md). `NAV-PVT` `fixType` 0–5 maps to `none`,
`dead_reckoning`, `fix` (2d), `fix` (3d), `dead_reckoning`, `time_only`;
`carrSoln` 1/2 gives `rtk_float`/`rtk_fixed`, `diffSoln` gives `dgps`.

### `ubx.jamming`

`method` `monrf`: `MON-RF` `jammingState` 2 (warning) or 3 (critical), or
`jamInd` ≥ `jam_indicator` (64), declares `detected` (`WARN`); falling back
clears it. Body: `rf_block`, `jam_indicator`, `jam_state`, `agc_count`,
`method`, `state`. Attributes: `emitter.class` `unknown`, `emitter.type`
`GNSS jammer`, `gnss.emitter.jam_indicator`. The `cn0_drop` method also
applies.

### `ubx.spoofing`

`NAV-STATUS` `spoofDetState` 2 (indicated) or 3 (multiple indications):
`state` `detected` (`WARN`); back to 1: `cleared`. Body: `spoof_det_state`,
`multiple_indications`. Attributes: `gnss.emitter.reported_lat` /
`reported_lon`, the position reported at detection, which a consumer
compares with the true one.
