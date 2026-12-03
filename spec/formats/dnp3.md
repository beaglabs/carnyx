# Format: `dnp3` (domain `ot`) — spec

DNP3 over TCP/UDP (port 20000), read from captures. Link, transport and
application layers are reassembled.

- `ot.source.id`: the configured segment name, otherwise the capture
  directory.
- `ot.source.format_version`: not set.
- `Timestamp`: the packet's time.
- Locator: `packet_index`.
- Traffic as in [modbus.md](modbus.md); DNP3 addresses in the body.

## Events

| Event | When | Body |
|---|---|---|
| `dnp3.control` | function codes SELECT, OPERATE, DIRECT_OPERATE, WRITE, COLD/WARM_RESTART, … (`WARN` for restarts) | `src`, `dst`, `function`, objects (group/variation, index, value, control code) |
| `dnp3.unsolicited` | an unsolicited response | `src`, `dst`, IIN flags, objects |
| `dnp3.poll_summary` | every `summary_interval` | requests by function, outstations, IIN flags seen |

`emitter.id` `ip:<master>`, class `host`, for controls.
