# Format: `suricata_eve` (domain `cyber`)

Suricata EVE JSON, one object per line, tailed from `eve.json`.

- `cyber.source.id`: the configured `sensor_id`, otherwise the EVE file
  path.
- `cyber.source.format_version`: not set.
- `cyber.artifact.id`: the EVE file, locator `byte_range` (`byte_start`,
  `byte_count`) of the line. When the event names its capture
  (`pcap_filename`), the artifact is that capture and the locator is
  `packet_index` (`pcap_cnt` − 1).
- `Timestamp`: the EVE `timestamp`.

Traffic uses OpenTelemetry names: `source.address`, `source.port`,
`destination.address`, `destination.port`, `network.transport` (`proto`
lowercased), `network.protocol.name` (`app_proto`),
`tls.client.server_name`, `tls.client.ja3`, `dns.question.name`,
`http.request.method`, `url.path`, `server.address`,
`user_agent.original`. The source host is the emitter: `emitter.id`
`ip:<src_ip>`, `emitter.class` `host`.

## Events

| Event | When | Severity | Body |
|---|---|---|---|
| `suricata_eve.alert` | every `event_type: alert` | signature severity 1 → `ERROR`, 2 → `WARN`, else `INFO` | `alert` (signature, signature_id, category, severity, action, rev, gid), `flow_id`, `direction`, `app_proto`, the app-layer object (`tls`, `dns`, `http`) |
| `suricata_eve.anomaly` | every `event_type: anomaly` | `WARN` | `anomaly` |
| `suricata_eve.flow_summary` | every `summary_interval` (1 min) | `INFO` | `flows`, `bytes_toserver`, `bytes_toclient`, `alerts`, `anomalies`, `by_event_type`, `by_app_proto`, `top_sources` (the `top_talkers` busiest source addresses by bytes), `decode_errors` |
| `suricata_eve.decode_error` | a line that is not a JSON object | `WARN` | `error` |

Flow, stats, dns, http, tls and fileinfo records are counted into the
summary, not emitted one by one. `cyber.emitter.ja4` is set on an alert
whose `tls.ja4` is present.
