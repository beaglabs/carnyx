# Format: `beast` (domain `adsb`) — spec

The Mode-S Beast binary format (port 30005): `0x1a`-escaped frames of type
`1` (Mode A/C), `2` (Mode S short) and `3` (Mode S long) with a 48-bit
12 MHz timestamp and a signal level. Mode S DF17/18 extended squitter is
decoded (CPR position with global/local decoding, velocity,
identification, squawk from DF5/21).

Source id, tracks, thresholds, events, body fields and `adsb.emitter.*` are
exactly as in [sbs1.md](sbs1.md), with `beast.` event names, so one
consumer serves both. Additional body fields: `signal_level` (dBFS) and
`df` (downlink format).

- `adsb.source.format_version`: not set.
- `Timestamp`: unset unless the feed's timestamps are GPS-disciplined
  (configured), then the frame time on the UTC day nearest the observed time.
- Locator: `byte_range` into the receiver's recording.
