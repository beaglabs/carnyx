# Format: `candump` (domain `bus`) — spec

CAN frames from Linux SocketCAN: live from a `can://<iface>` feed, or the
`candump -l` log format (`(<seconds>.<micros>) <iface> <id>#<data>`). J1939
PGNs are named when the identifier is 29-bit.

- `bus.source.id`: `<host>/<iface>` (configured), otherwise the interface.
- `bus.source.format_version`: not set.
- `Timestamp`: the frame time.
- Locator: `byte_range` in the log or the receiver's recording.

## Events

| Event | When | Body |
|---|---|---|
| `candump.bus_summary` | every `summary_interval` | frames, by id (count, period), bus load, error frames |
| `candump.frame_change` | a configured id's payload changes (or a new id appears) | `id`, `dlc`, `data` (hex), `previous`, `pgn`, `source_address` |
| `candump.error_frame` | an error frame (`WARN`) | the error class and controller state |

`emitter.id` `can:<iface>:<source address>` for J1939 nodes, class
`vehicle`.
