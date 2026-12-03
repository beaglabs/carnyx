# Format: `pcap` (domain `cyber`)

Packet captures in libpcap (`.pcap`, any of the four magic numbers) or
pcapng format, written by a capture tool that rotates files. The receiver
reads only headers, never payloads into OTLP.

- `cyber.source.id`: the configured `sensor_id`, otherwise the capture's
  directory.
- `cyber.source.format_version`: `2.4` for libpcap, `1.0` for pcapng.
- `cyber.artifact.id`: the capture path.
- `Timestamp`: the first packet's time (`open`) or the last packet's
  (`closed`).

## Events

### `pcap.capture`

`state` `open` when a capture file appears; `closed` once it is complete,
with `reason`:

- `rotated` — a newer capture appeared in the same directory;
- `idle` — it has not grown for `pcap_close_after` (1 min);
- `removed` — it was deleted (no hash).

On `closed`, `cyber.artifact.sha256` is the SHA-256 of the whole file and
the locator is `packet_index` with `packet_index` 0 and `packet_count`.
Body: `file_format` (`pcap`/`pcapng`), `link_type`, `snap_length`,
`packets`, `bytes`, `file_bytes`, `first_packet_unix_nano`,
`last_packet_unix_nano`, `state`, `reason`.

Alerts and log records from other sensors point into these captures with
`packet_index` locators ([suricata_eve.md](suricata_eve.md)).

### `pcap.decode_error`

`WARN`, body `error`: a file that is not a capture, or a truncated record.
