# Format: `bwf` (domain `acoustic`)

WAV and Broadcast Wave (EBU Tech 3285) recordings from microphones,
hydrophones and arrays. Only headers are read: `fmt `, `bext`, `iXML` and
the `data` chunk's size. RF64 is not supported.

- `acoustic.source.id`: the configured `sensor_id`, otherwise the
  recording's directory.
- `acoustic.source.format_version`: `bwf` when a `bext` chunk is present,
  otherwise `1` (plain RIFF/WAVE).
- `acoustic.artifact.id`: the file path; `acoustic.artifact.sha256` the
  SHA-256 of the whole file.
- `Timestamp`: `bext` OriginationDate plus `TimeReference` / sample rate
  (the first sample's time), or OriginationDate + OriginationTime.
- Sensor position: iXML `LOCATION/LOCATION_GPS` (`lat,lon`) is the
  resource's `geo.location.lat`/`.lon`.

## Events

### `bwf.recording`

Once per file, when it is complete: its size has not changed for `settle`
(5 s) and it is at least as long as the RIFF header declares (a recorder
patches the header when it closes the file). A file rewritten later is
reported again. Locator `sample_range`: `sample_start` 0, `sample_count`
the sample frames in `data`.

Body: `file`, `sample_rate`, `channels`, `bits_per_sample`,
`sample_format` (`pcm`, `ieee_float`, `extensible`), `samples`,
`duration_s`, `file_bytes`, and when present `description`, `originator`,
`originator_reference`, `location_name`, `coding_history`.

### `bwf.decode_error`

`WARN`, body `error`: a file that is not RIFF/WAVE or has no `fmt ` chunk.
