# Format: `netcdf` (domain `metoc`) — spec

NetCDF 3 and 4 (HDF5-based) datasets following CF conventions: model
output, satellite products, ocean gliders.

- `metoc.source.id`: global attribute `institution`/`source`, otherwise the
  directory.
- `metoc.source.format_version`: the file format (`classic`, `64bit`,
  `netcdf4`) and `Conventions` (e.g. `CF-1.8`).
- `metoc.artifact.id`: the file; `metoc.artifact.sha256` on `dataset`.
- `Timestamp`: the first value of the `time` coordinate.

## Events

- `netcdf.dataset` — once per file: dimensions, variables (name,
  `standard_name`, units, shape), global attributes, time coverage,
  geospatial bounds. Locator `dataset_path` `/`.
- `netcdf.field` — per configured variable and time step: min/max/mean and
  the value at configured points. Locator `grid_cell` (`variable`,
  `time_index`, `cell`).
