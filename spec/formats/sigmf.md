# Format: `sigmf` (domain `rf`)

SigMF 1.x recordings: a `.sigmf-meta` JSON file describing a `.sigmf-data`
sample file. `.sigmf` tar archives are not covered.

- `rf.source.id`: the path of the `.sigmf-meta` file.
- `rf.source.format_version`: global `core:version`.
- `rf.artifact.id`: the dataset path: `core:dataset` resolved in the metadata
  file's directory when set, otherwise the metadata path with `.sigmf-meta`
  replaced by `.sigmf-data`.
- Sensor position: global `core:geolocation` (a GeoJSON Point,
  `[lon, lat, alt]`) is the resource's `geo.location.lon` / `.lat` /
  `.alt_m`.
- Validation is lenient: unknown namespaces and fields pass through into the
  body unchanged. Integers stay integers.

## Time

The time of sample *n* comes from the **governing capture**: the last capture
whose `core:sample_start` ≤ *n*. If that capture has `core:datetime`, the time is
`core:datetime + (n − core:sample_start) / core:sample_rate`. A sample at the
capture start needs no sample rate. Otherwise there is no source time, and
`Timestamp` is left unset.

## Events

Events are emitted in the order recording, captures (file order), annotations
(file order). A watcher emits each element once (captures: once while open,
once when closed). Elements are matched by
content (SHA-256 of compacted JSON, plus an occurrence count for identical
elements). An edited element is emitted again, removed elements are
forgotten, and inserting one element does not re-emit the others.

### `sigmf.recording`

Body: the `global` object. `Timestamp`: the time of the first capture's start,
when available. No locator.

### `sigmf.capture`

Body: the capture object. `Timestamp`: the time at `core:sample_start`.
Locator `sample_range`:
- `sample_start` = `core:sample_start`
- `sample_count` = the next capture's start − this start. The last capture has no
  `sample_count`, because a live recorder is still writing it. When a following
  capture appears, the closed capture is emitted **once more** with its final
  `sample_count`. Consumers should treat the later event for the same capture
  (`rf.source.id` and `rf.locator.sample_start`) as authoritative.

### `sigmf.annotation`

Body: the annotation object. `Timestamp`: the time at `core:sample_start`.
Locator `sample_range` with `sample_start` = `core:sample_start` and
`sample_count` = `core:sample_count` when present.

## Golden vectors

`testdata/vectors/sigmf/<case>/input.sigmf-meta` is mapped as
`/recordings/<case>.sigmf-meta` with nothing seen before.
