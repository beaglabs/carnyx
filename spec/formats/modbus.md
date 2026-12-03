# Format: `modbus` (domain `ot`) — spec

Modbus/TCP (port 502) traffic, read from packet captures or a tap, and
Modbus RTU from a serial feed. Requests and responses are paired by
transaction id.

- `ot.source.id`: the configured name of the segment, otherwise the capture
  directory.
- `ot.source.format_version`: `tcp` or `rtu`.
- `Timestamp`: the request packet's time.
- Locator: `packet_index` into the capture, or `byte_range` into the
  serial recording.
- Traffic: `source.address`/`.port` (the client), `destination.address`
  (the server), `network.transport` `tcp`.

## Events

| Event | When | Body |
|---|---|---|
| `modbus.write` | function codes 5, 6, 15, 16, 22, 23 | `unit_id`, `function`, `address`, `quantity`, `values` |
| `modbus.exception` | an exception response (`WARN`) | `unit_id`, `function`, `exception_code`, `exception` |
| `modbus.poll_summary` | every `summary_interval` | requests by function and unit, response times, clients |

The client writing is the emitter: `emitter.id` `ip:<client>`, class
`host`. A write from a client not seen before in the summary window is
`WARN`.
