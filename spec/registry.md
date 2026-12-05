# Format registry

Every format belongs to one domain ([contract.md](contract.md) §3). Status
`implemented` means Carnyx has a receiver and golden vectors; `spec` means
the mapping is defined here but no receiver exists yet; `reserved` means the
name is taken and the mapping is still to be written.

| Domain | Format | Spec | Event names | Locator kinds | Status |
|---|---|---|---|---|---|
| `rf` | `vita49` | [vita49.md](formats/vita49.md) | `context_change`, `stream_summary`, `decode_error` | `sample_range`, `time_range` | implemented |
| `rf` | `sigmf` | [sigmf.md](formats/sigmf.md) | `recording`, `capture`, `annotation` | `sample_range` | implemented |
| `gnss` | `nmea0183` | [nmea0183.md](formats/nmea0183.md) | `fix`, `signal_summary`, `jamming`, `decode_error` | `byte_range` | implemented |
| `gnss` | `ubx` | [ubx.md](formats/ubx.md) | `fix`, `signal_summary`, `jamming`, `spoofing`, `decode_error` | `byte_range` | implemented |
| `gnss` | `rinex` | [rinex.md](formats/rinex.md) | `observation_file`, `signal_summary` | `byte_range` | spec |
| `cyber` | `suricata_eve` | [suricata_eve.md](formats/suricata_eve.md) | `alert`, `anomaly`, `flow_summary`, `decode_error` | `byte_range`, `packet_index` | implemented |
| `cyber` | `zeek` | [zeek.md](formats/zeek.md) | `notice`, `weird`, `conn_summary`, `ssl_new_ja4`, `decode_error` | `byte_range` | implemented |
| `cyber` | `pcap` | [pcap.md](formats/pcap.md) | `capture`, `decode_error` | `packet_index` | implemented |
| `ais` | `aivdm` | [aivdm.md](formats/aivdm.md) | `track_start`, `track_change`, `track_end`, `static`, `summary`, `decode_error` | `byte_range` | implemented |
| `adsb` | `sbs1` | [sbs1.md](formats/sbs1.md) | `track_start`, `track_change`, `track_end`, `identification`, `summary`, `decode_error` | `byte_range` | implemented |
| `adsb` | `beast` | [beast.md](formats/beast.md) | as `sbs1` | `byte_range` | spec |
| `acoustic` | `bwf` | [bwf.md](formats/bwf.md) | `recording`, `decode_error` | `sample_range` | implemented |
| `acoustic` | `raven` | [raven.md](formats/raven.md) | `detection`, `decode_error` | `sample_range` | implemented |
| `radar` | `asterix` | [asterix.md](formats/asterix.md) | `track_start`, `track_change`, `track_end`, `plot_summary`, `status`, `decode_error`; `acas_ra` (spec) | `byte_range` | implemented |
| `radar` | `iq` | [radar_iq.md](formats/radar_iq.md) | `dwell`, `recording` | `sample_range`, `time_range` | spec |
| `eoir` | `misb0601` | [misb0601.md](formats/misb0601.md) | `platform_change`, `frame_center`, `summary` | `frame_range` | spec |
| `eoir` | `nitf` | [nitf.md](formats/nitf.md) | `image` | `record_id` | spec |
| `bus` | `ch10` | [ch10.md](formats/ch10.md) | `recording`, `bus_summary`, `message_change`, `bus_error` | `byte_range`, `time_range` | spec |
| `bus` | `candump` | [candump.md](formats/candump.md) | `bus_summary`, `frame_change`, `error_frame` | `byte_range` | spec |
| `ot` | `modbus` | [modbus.md](formats/modbus.md) | `write`, `exception`, `poll_summary` | `packet_index`, `byte_range` | spec |
| `ot` | `dnp3` | [dnp3.md](formats/dnp3.md) | `control`, `unsolicited`, `poll_summary` | `packet_index` | spec |
| `ot` | `iec61850` | [iec61850.md](formats/iec61850.md) | `goose_change`, `report`, `poll_summary` | `packet_index` | spec |
| `seismic` | `miniseed` | [miniseed.md](formats/miniseed.md) | `trace_summary`, `gap`, `detection` | `sample_range`, `byte_range` | spec |
| `seismic` | `segy` | [segy.md](formats/segy.md) | `survey_file` | `byte_range` | spec |
| `metoc` | `grib2` | [grib2.md](formats/grib2.md) | `field` | `grid_cell`, `byte_range` | spec |
| `metoc` | `bufr` | [bufr.md](formats/bufr.md) | `observation` | `byte_range` | spec |
| `metoc` | `netcdf` | [netcdf.md](formats/netcdf.md) | `dataset`, `field` | `grid_cell`, `dataset_path` | spec |
| `cbrn` | `n42` | [n42.md](formats/n42.md) | `measurement`, `alarm` | `record_id` | spec |

Reserved in `rf`: `hdf5`, `pdw`, `smadef`, `ssrf`, `jrfl`, `ewirdb`,
`usmtf`, `stix`. (`pcap` moved from `rf` to `cyber` in v0.2.)

Golden vectors for `spec` formats are added with their receivers, from
published sample files.

## Registering a format

A pull request that adds a format MUST:

1. Add a row here, in an existing domain, with a name matching `[a-z0-9_]+`.
2. Add `formats/<name>.md` defining: what `<domain>.source.id` and
   `<domain>.source.format_version` hold; every event name with when it is
   emitted; the body fields of each event; the `<domain>.emitter.*`
   attributes and how `emitter.*`, `track.*` and `emitter.geo.*` are filled;
   the locator kind and how its fields are computed; and how `Timestamp` is
   derived.
3. Add golden vectors under `testdata/vectors/<name>/` when it is implemented.
4. Use an existing locator kind if one fits. A new kind, or a new domain,
   needs a revision of [contract.md](contract.md).
