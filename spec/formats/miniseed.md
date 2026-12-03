# Format: `miniseed` (domain `seismic`) — spec

miniSEED 2 and 3 records from files or a SeedLink feed. Samples stay in the
records.

- `seismic.source.id`: the FDSN source identifier
  `FDSN:<NET>_<STA>_<LOC>_<BAND>_<SOURCE>_<SUBSOURCE>`.
- `seismic.source.format_version`: `2` or `3`.
- `seismic.artifact.id`: the file or the receiver's recording.
- `Timestamp`: the record's start time.
- Sensor position: station coordinates from configured StationXML, as
  `geo.location.*`.

## Events

| Event | When | Body |
|---|---|---|
| `miniseed.trace_summary` | every `summary_interval` per channel | records, samples, sample rate, min/max/RMS, timing quality, clock-lock flag |
| `miniseed.gap` | a gap or overlap between records larger than one sample (`WARN`) | `gap_s`, previous end, next start |
| `miniseed.detection` | an STA/LTA trigger on a configured channel | `sta_s`, `lta_s`, `ratio`, `on`, `off`; locator `sample_range` (with `channel`) |

`emitter.*` is not used for natural sources; a detection may carry
`emitter.class` `vehicle` or `person` when a classifier says so.
