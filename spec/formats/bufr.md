# Format: `bufr` (domain `metoc`) — spec

BUFR edition 3/4 messages (WMO FM 94): surface, upper-air, ship and buoy
observations.

- `metoc.source.id`: WMO station identifier (block + station number), ship
  callsign or buoy id from the decoded subset.
- `metoc.source.format_version`: BUFR edition and master table version.
- `metoc.artifact.id`: the file or bulletin.
- `Timestamp`: the subset's observation time.
- `geo.location.*` on the resource: the station's position; for ships and
  buoys the observation's position is `emitter.geo.location.*` with
  `emitter.class` `vessel` (ships) or `weather` (buoys).

`bufr.observation` — one per subset. Body: decoded descriptors by name
(temperature, dew point, wind, pressure, visibility, sea state …) with
units. Locator `byte_range` of the message.
