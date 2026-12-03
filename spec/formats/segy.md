# Format: `segy` (domain `seismic`) — spec

SEG-Y rev 1/2 survey files. Headers only.

- `seismic.source.id`: the textual header's client/company/line, otherwise
  the file's directory.
- `seismic.source.format_version`: the binary header's revision (`1.0`,
  `2.0`).
- `seismic.artifact.id`: the file; `seismic.artifact.sha256` its hash.
- `Timestamp`: the first trace header's year/day/hour/minute/second.

`segy.survey_file` — one per file: textual header (as text), sample
interval, samples per trace, traces, data format, coordinate units, and
the bounding box of source/receiver coordinates. Locator `byte_range` over
the whole file.
