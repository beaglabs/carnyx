# Format: `grib2` (domain `metoc`) — spec

GRIB2 messages (WMO FM 92) from model output and observations. Each
message is one field on a grid.

- `metoc.source.id`: originating centre / sub-centre and generating
  process (`<centre>/<subcentre>/<process>`, e.g. `kwbc/0/96`).
- `metoc.source.format_version`: GRIB edition `2` and master tables
  version.
- `metoc.artifact.id`: the file.
- `Timestamp`: reference time plus forecast time (the valid time).

`grib2.field` — one per message, or only for configured parameters.
Body: discipline, category, parameter (with its name and units), level
type and value, reference time, forecast hours, grid template, `ni`, `nj`,
min/max/mean. Locator `grid_cell` with `variable` = the parameter's short
name and `time_index`. The message's place in the file is in the body
(`message_offset`, `message_length`). For a configured point of interest,
the cell is named in `cell` and the value at it is in the body.
