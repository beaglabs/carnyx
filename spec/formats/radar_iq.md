# Format: `iq` (domain `radar`) — spec

Raw radar I/Q recordings: per-pulse or per-dwell complex samples, stored as
SigMF with the radar extension or as VITA 49 streams. Only the metadata is
read; samples stay in the artifact.

- `radar.source.id`: the radar's configured name or the VITA 49 stream id.
- `radar.source.format_version`: the container's version.
- `radar.artifact.id`: the recording.
- `Timestamp`: the dwell's first pulse time.

## Events

- `iq.dwell` — one per coherent processing interval when the recording
  marks them, or per `summary_interval`: `center_frequency_hz`,
  `sample_rate_hz`, `pri_us`, `pulse_width_us`, `pulses`, `azimuth_deg`,
  `elevation_deg`, `waveform`. Locator `sample_range`, or `time_range`.
- `iq.recording` — when a recording closes, with `radar.artifact.sha256`.
