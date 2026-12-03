# Format registry

| Format name | Spec | Event names | Locator kinds | Status |
|---|---|---|---|---|
| `vita49` | [formats/vita49.md](formats/vita49.md) | `vita49.context_change`, `vita49.stream_summary`, `vita49.decode_error` | `sample_range`, `time_range` | implemented |
| `sigmf` | [formats/sigmf.md](formats/sigmf.md) | `sigmf.recording`, `sigmf.capture`, `sigmf.annotation` | `sample_range` | implemented |

Reserved for future adapters: `hdf5`, `pcap`, `smadef`, `ssrf`, `jrfl`, `pdw`,
`ewirdb`, `usmtf`, `stix`.

## Registering a format

A pull request that adds a format MUST:

1. Add a row here with a name matching `[a-z0-9_]+`.
2. Add `formats/<name>.md` defining: what `rf.source.id` and
   `rf.source.format_version` hold; every event name with when it is emitted;
   the body fields of each event; the locator kind and how its fields are
   computed; and how `Timestamp` is derived.
3. Add golden vectors under `testdata/vectors/<name>/`.
4. Use an existing locator kind if one fits. A new kind needs a revision of
   [contract.md](contract.md).
