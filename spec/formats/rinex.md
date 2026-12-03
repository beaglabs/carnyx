# Format: `rinex` (domain `gnss`) — spec

RINEX 3/4 observation files (`*.rnx`, `*.obs`, Hatanaka-compressed `.crx`
after decompression). A file is read when its writer closes it.

- `gnss.source.id`: header `MARKER NAME`, otherwise the file's directory.
- `gnss.source.format_version`: header `RINEX VERSION / TYPE` version.
- `gnss.artifact.id`: the file path; `gnss.artifact.sha256` on
  `observation_file`.
- Sensor position: header `APPROX POSITION XYZ` converted from ECEF to
  `geo.location.*`.
- `Timestamp`: `TIME OF FIRST OBS`, or the epoch for `signal_summary`.

## Events

- `rinex.observation_file` — once per file. Body: `marker_name`,
  `receiver_type`, `antenna_type`, `interval_s`, `first_obs_unix_nano`,
  `last_obs_unix_nano`, `epochs`, `observation_types` (per constellation),
  `satellites`. Locator `byte_range` over the whole file.
- `rinex.signal_summary` — one per `summary_interval` of observation time:
  per-constellation satellites and mean/max `S` (signal strength) observables.
  Locator `byte_range` over the epochs summarized.

No `emitter.*`: RINEX carries no interference detection.
