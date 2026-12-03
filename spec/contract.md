# The `rf.*` adapter contract — v0.1 (experimental)

This document defines how an adapter turns events from RF, spectrum, EW and
threat-intel sources into OpenTelemetry logs (OTLP). Any implementation, in any
language, that follows it produces events that query the same way as Carnyx's.

> **Status.** `rf.*` is **not** an OpenTelemetry-registered semantic convention
> namespace. Contract versions `0.x` are experimental: names may change between
> minor versions. Version `1.0` will freeze them.

The key words MUST, SHOULD and MAY are used as in RFC 2119.

## 1. Principles

- An event is the searchable *description* of something in a source: a
  context change, a capture segment, an annotation, a message. Bulk data
  (I/Q samples, packet payloads, large arrays) MUST NOT be put in OTLP. It stays
  in its native format and the event points to it.
- Shared attributes are small and generic. Format-specific detail goes in the
  body.
- Every event carries the format and version it came from. When the original
  data is retained, every event also carries a reference to that data precise
  enough to retrieve exactly what produced it.

## 2. Log record

Each source event is exactly one OTLP `LogRecord`.

| OTLP field | Rule |
|---|---|
| `Timestamp` | The source's own time for the event, when the format provides one (e.g. a VITA 49 timestamp, a SigMF `core:datetime` plus sample offset ÷ sample rate). MUST be left unset (0) when the source gives no time. Adapters MUST NOT fill it with the observed time. |
| `ObservedTimestamp` | MUST be set to when the adapter observed the event. |
| `EventName` | MUST be `<format>.<event>`, both parts matching `[a-z0-9_]+`, where `<format>` is the registered format name (see [registry.md](registry.md)). |
| `SeverityNumber` | SHOULD be `INFO` (9). Adapters MAY use higher severities for conditions the format defines as errors or alarms, and for adapter decode errors (`WARN`, 13). `SeverityText` matches the number. |
| `Body` | A map of format-specific fields. Adapters SHOULD use the format's own field names where it defines them (e.g. SigMF `core:sample_rate`). Each format's body fields are documented under [formats/](formats/). |

## 3. Log record attributes

| Attribute | Type | Requirement | Meaning |
|---|---|---|---|
| `rf.contract.version` | string | required | Contract version. `"0.1"` for this document. |
| `rf.source.format` | string | required | Registered format name, e.g. `vita49`, `sigmf`. |
| `rf.source.format_version` | string | when known | Version of the format or schema the source used, e.g. `49.2`, `1.2.0`. |
| `rf.source.id` | string | required | Stable identity of the source within the format: a VITA 49 stream ID, a SigMF metadata file path, a message originator… Defined per format. |
| `rf.artifact.id` | string | when original data is retained | Identifier (path or URI) of the retained original data. |
| `rf.locator.kind` | string | with a locator | One of the kinds in §4. |
| `rf.locator.<field>` | int / string | per kind | Fields of the locator, see §4. |

A locator MUST NOT appear without `rf.artifact.id`.

## 4. Locators

A locator says where inside the artifact the data behind this event is.

| Kind | Required field | Optional fields | Use |
|---|---|---|---|
| `sample_range` | `rf.locator.sample_start` (int, samples from the start of the artifact) | `rf.locator.sample_count` (int) | Sample streams: SigMF, raw I/Q |
| `time_range` | `rf.locator.start_unix_nano` (int) | `rf.locator.end_unix_nano` (int) | Time-indexed recordings |
| `packet_index` | `rf.locator.packet_index` (int, 0-based) | `rf.locator.packet_count` (int) | PCAP and other packet captures |
| `byte_range` | `rf.locator.byte_start` (int) | `rf.locator.byte_count` (int) | Any file |
| `dataset_path` | `rf.locator.dataset_path` (string) | `rf.locator.selection` (string) | HDF5 |
| `record_id` | `rf.locator.record_id` (string) | — | Documents and records: SMADEF-XML, SSRF, USMTF, STIX |

## 5. Resource attributes

| Attribute | Requirement | Meaning |
|---|---|---|
| `service.name` | set by the user | Who is running the adapter. |
| `rf.adapter.name` | required | Adapter name, e.g. `vita49receiver`. |
| `rf.adapter.version` | required | Adapter version. |

## 6. Namespace

The following sub-namespaces of `rf.*` are reserved by this contract:
`rf.contract.*`, `rf.source.*`, `rf.artifact.*`, `rf.locator.*`, `rf.adapter.*`.
New sub-namespaces (for later use cases) are added only by a revision of this
document. Adapters MUST NOT invent `rf.*` attributes. Format-specific data
belongs in the body.

## 7. High-rate sources

Adapters for high-rate sources (VITA 49 data, PDW feeds) MUST bound their
output. They SHOULD emit change events and periodic summaries rather than one
record per packet, and MUST count what they drop.

## 8. Canonical form and test vectors

To compare implementations, a log record is rendered in a canonical JSON form,
which [event.schema.json](event.schema.json) describes:

```json
{
  "event_name": "sigmf.capture",
  "time_unix_nano": 1767225600000000000,
  "severity_number": 9,
  "attributes": { "rf.contract.version": "0.1", "...": "..." },
  "body": { "core:frequency": 2400000000 }
}
```

- A vector's output is a JSON array of these records in emit order,
  indented with two spaces, object keys sorted, and ending with a newline.
- `ObservedTimestamp` and resource attributes are left out.
- Integers are JSON integers. Doubles are JSON numbers, so a double with no
  fraction prints as an integer.

The golden vectors live in [`testdata/vectors/<format>/<case>/`](../testdata/vectors).
Each case has its inputs and `expected.json`. The per-format docs say how each
case's inputs are fed to an adapter. An implementation in another language
conforms when it reproduces every `expected.json`.
