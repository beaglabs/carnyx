# Format: `raven` (domain `acoustic`)

Raven Pro selection tables (`*.selections.txt`): tab-separated text, a
header row, then one row per selection per view. Each selection is one
detection, read from its first row; a later view's row fills in the
frequency band when the first lacks one. A table that grows or is rewritten
is read again, and only selections not yet reported (by number and row
content) are emitted.

- `acoustic.source.id`: the configured `sensor_id`, otherwise the table's
  directory.
- `acoustic.source.format_version`: not set.
- `acoustic.artifact.id`: the sound file: the `Begin Path` or `Begin File`
  column (relative to the table), otherwise the table's name before
  `.Table.` with `.wav`.
- `Timestamp`: the sound file's origination time ([bwf.md](bwf.md)) plus
  the selection's start; unset when the sound file has none.
- Sensor position: the sound file's iXML location, as in `bwf`.

## Events

### `raven.detection`

Locator `sample_range`: `sample_start` = start × sample rate, where start
is `File Offset (s)` when the table has that column and otherwise
`Begin Time (s)`; `sample_count` = (`End Time` − `Begin Time`) × sample
rate; `channel` = `Channel` − 1. No locator when the sound file cannot be
read.

Body: `table`, `sound_file`, `selection`, `view`, `channel`, `begin_s`,
`end_s`, `duration_s`, `low_hz`, `high_hz`, `label`, and `fields` (every
column, as written).

Attributes:

- `emitter.type`: the label, from `label_column`, or the first of
  `Annotation`, `Label`, `Class`, `Species`, `Tags`.
- `emitter.class`: the first word of the label found in the label map
  (`ship`, `vessel`, `cargo`, `propeller` → `vessel`; `drone`, `uas` →
  `uas`; `footsteps`, `voice` → `person`; `helicopter`, `jet` → `aircraft`;
  `truck`, `engine` → `vehicle`; …, extended by the `labels` setting),
  otherwise `unknown`.
- `emitter.confidence`: a `Confidence` or `Score` column between 0 and 1.
- `emitter.id`, `track.id` `acoustic:<value>` and `track.source` `raven`,
  from `emitter_id_column` when configured.
- `acoustic.emitter.blade_rate_hz` (`Blade Rate (Hz)` column) and
  `acoustic.emitter.peak_freq_hz` (`Peak Freq (Hz)`).

### `raven.decode_error`

`WARN`, body `error`: no `Selection`, `Begin Time (s)` or `End Time (s)`
column, or an unreadable number.

## `acoustic.emitter.*`

| Attribute | Meaning |
|---|---|
| `acoustic.emitter.blade_rate_hz` | propeller blade rate (DEMON analysis) |
| `acoustic.emitter.peak_freq_hz` | peak frequency of the detection |
