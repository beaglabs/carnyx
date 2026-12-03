# Format: `zeek` (domain `cyber`)

Zeek logs, in either TSV (`#separator`, `#fields`, `#types` headers) or JSON
lines, tailed by glob. The log is named by the file (`notice.log` →
`notice`) or the TSV `#path` header.

- `cyber.source.id`: the configured `sensor_id`, otherwise the log's
  directory.
- `cyber.source.format_version`: not set.
- `cyber.artifact.id`: the log file; locator `byte_range` of the line.
- `Timestamp`: the record's `ts`.
- Connection fields map to OpenTelemetry names: `id.orig_h`/`id.orig_p` →
  `source.address`/`.port`, `id.resp_h`/`id.resp_p` →
  `destination.address`/`.port`, `proto` → `network.transport`. The
  originator is the emitter (`ip:<orig_h>`, class `host`).

## Events

| Event | Log | When | Body |
|---|---|---|---|
| `zeek.notice` | `notice` | every record (`WARN`) | the record's fields, plus `log` |
| `zeek.weird` | `weird` | every record | the record's fields, plus `log` |
| `zeek.ssl_new_ja4` | `ssl` | the first time a JA4 client fingerprint is seen (bounded memory) | the record's fields. Attributes: `emitter.id` `ja4:<fingerprint>`, `emitter.class` `host`, `emitter.type` `TLS client`, `cyber.emitter.ja4`, `tls.client.server_name` |
| `zeek.conn_summary` | `conn` and all other logs | every `summary_interval` | `connections`, `orig_bytes`, `resp_bytes`, `by_service`, `by_conn_state`, `by_log`, `top_originators`, `decode_errors` |
| `zeek.decode_error` | any | an unparseable line or a TSV line before its `#fields` header (`WARN`) | `error` |

## `cyber.emitter.*`

| Attribute | Meaning |
|---|---|
| `cyber.emitter.ja4` | JA4 TLS client fingerprint |
