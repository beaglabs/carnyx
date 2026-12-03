# Carnyx OTel Receivers Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship Go OpenTelemetry Collector receivers that turn VITA 49 (UDP) and SigMF (directory) sources into contract-conformant OTLP logs under the `rf.*` namespace, with a runnable Collector distribution, demo and benchmark.

**Architecture:** One Go module. `contract/` turns format-neutral `Event` values into `plog.Logs` and defines the canonical JSON used by golden vectors. `formats/*` are pure decoders with no OTel deps. Each receiver splits into a transport-free *event mapper* (driven directly by golden vectors) and a thin Collector component (UDP listener / polling watcher). The distribution is built with `ocb`.

**Tech Stack:** Go 1.26.0; `go.opentelemetry.io/collector/{receiver,component,consumer,pdata,confmap}` v1.72.0 and their `*test`/`x*` companions plus `extension/xextension/storage` at v0.166.0; `github.com/santhosh-tekuri/jsonschema/v6` (schema check in tests); `ocb` = `go.opentelemetry.io/collector/cmd/builder@v0.166.0`; demo backend `grafana/otel-lgtm`.

**Spec:** `docs/superpowers/specs/2026-12-02-carnyx-otel-adapters-design.md`

## Global Constraints

- Module path `github.com/beaglabs/carnyx` (placeholder until a remote exists). `go.mod`: `go 1.26.0`.
- Collector requires Go ≥ 1.26. On this machine run every Go command with `GOTOOLCHAIN=go1.26.0` (the cached go1.26.11 toolchain is incomplete).
- License MIT (originally planned as Apache-2.0). Every `.go` file starts with `// Copyright The Carnyx Authors` / `// SPDX-License-Identifier: MIT`.
- Contract version string is exactly `0.1`.
- Shared attributes use only `rf.contract.*`, `rf.source.*`, `rf.artifact.*`, `rf.locator.*`; resource attributes `rf.adapter.name`, `rf.adapter.version`, plus `service.name` left to the user. Format detail lives in the body only.
- Event names are `<format>.<event>`: `vita49.context_change`, `vita49.stream_summary`, `vita49.decode_error`, `sigmf.recording`, `sigmf.capture`, `sigmf.annotation`.
- Severity defaults to `SEVERITY_NUMBER_INFO`; `vita49.decode_error` uses `WARN`.
- VITA 49 data packet payloads are never emitted; data packets only feed `vita49.stream_summary`.
- Format registry names: `vita49`, `sigmf`. Format versions: VITA 49 → `"49.2"` when any 49.2-only bit is observed, else `"49.0"`; SigMF → `global["core:version"]`.
- `.sigmf` tar archives are out of scope.
- No guessed decoding: VITA 49 fields not listed in Task 3/4 are reported as present, never interpreted.
- Receiver component types: `vita49`, `sigmf`. Stability: alpha.

## Review Focus

1. **Malformed datagrams** (length not a multiple of 4, header size 0 or larger than the datagram, truncated prologue) → one rate-limited `vita49.decode_error`, no panic, remaining packets in the datagram are dropped. Pinned by `FuzzDecode` + `TestSplitMalformed` (Task 3) and `TestDecodeErrorRateLimit` (Task 5).
2. **Packet-count wraparound and multiple packets per datagram** → `gaps` in `stream_summary` counts missing packets across 15→0 wrap correctly. Pinned by `TestGapAcrossWrap` (Task 6).
3. **Stream churn** (thousands of transient stream IDs) → idle streams evicted after `stream_timeout`, memory bounded. Pinned by `TestIdleStreamEvicted` (Task 6).
4. **SigMF meta mid-write** (truncated JSON while a recorder rewrites it) → silently skipped and retried on the next poll; no annotation lost or duplicated. Pinned by `TestPartialMetaRetried` (Task 8).
5. **Edited/removed annotations and missing `core:datetime` / `core:sample_rate`** → edited annotation re-emitted once, removed ones ignored, events without a computable source time have `Timestamp` 0. Pinned by `TestAnnotationEdited` and the `no-datetime` vector (Task 7).

---

### Task 1: Module scaffold and `contract` package

**Files:**
- Create: `go.mod`, `LICENSE` (Apache-2.0 text), `.gitignore` (append `/dist/`, `/bench/results/`), `contract/contract.go`, `contract/locator.go`
- Test: `contract/contract_test.go`

**Interfaces:**
- Produces:
  ```go
  package contract
  const Version = "0.1"
  const (
      AttrContractVersion     = "rf.contract.version"
      AttrSourceFormat        = "rf.source.format"
      AttrSourceFormatVersion = "rf.source.format_version"
      AttrSourceID            = "rf.source.id"
      AttrArtifactID          = "rf.artifact.id"
      AttrLocatorKind         = "rf.locator.kind"
      LocatorPrefix           = "rf.locator."
      ResAdapterName          = "rf.adapter.name"
      ResAdapterVersion       = "rf.adapter.version"
  )
  type LocatorKind string // SampleRange="sample_range", PacketIndex="packet_index", ByteRange="byte_range", DatasetPath="dataset_path", RecordID="record_id", TimeRange="time_range"
  type Locator struct { Kind LocatorKind; Fields map[string]any } // keys without prefix, e.g. "sample_start"
  type Event struct {
      Name, Format, FormatVersion, SourceID string
      SourceTime, ObservedTime time.Time      // zero SourceTime => Timestamp unset
      Severity plog.SeverityNumber            // 0 => INFO
      Body map[string]any
      ArtifactID string
      Locator *Locator
  }
  func (e Event) Validate() error
  func NewLogs(adapterName, adapterVersion, scopeName string, events []Event) (plog.Logs, error)
  ```
  Locator required fields: `sample_range` → `sample_start`; `packet_index` → `packet_index`; `byte_range` → `byte_start`; `dataset_path` → `dataset_path`; `record_id` → `record_id`; `time_range` → `start_unix_nano`.

- [ ] **Step 1:** `GOTOOLCHAIN=go1.26.0 go mod init github.com/beaglabs/carnyx && go mod edit -go=1.26.0`; add LICENSE and the `.gitignore` entries.
- [ ] **Step 2: Write failing tests** in `contract/contract_test.go`:
  - `TestValidate`: table — missing Name/Format/SourceID → error; Name not prefixed by `Format+"."` → error; `Locator` without `ArtifactID` → error; `Locator{Kind: SampleRange}` without `sample_start` → error; unknown kind → error; valid event → nil.
  - `TestNewLogs`: one event `{Name:"sigmf.capture", Format:"sigmf", FormatVersion:"1.2.0", SourceID:"/r/a.sigmf-meta", SourceTime: time.Unix(10,5), ObservedTime: time.Unix(20,0), Body:{"core:frequency":1e9}, ArtifactID:"/r/a.sigmf-data", Locator:{SampleRange, {"sample_start":int64(0),"sample_count":int64(100)}}}` → assert resource attrs `rf.adapter.name`/`version`, scope name, `EventName()=="sigmf.capture"`, `Timestamp()==10_000_000_005`, `ObservedTimestamp()==20e9`, `SeverityNumber()==plog.SeverityNumberInfo`, attrs `rf.contract.version=="0.1"`, `rf.source.format_version=="1.2.0"`, `rf.locator.kind=="sample_range"`, `rf.locator.sample_count==100`, body map `core:frequency==1e9`.
  - `TestNewLogsOmitsEmpty`: zero `SourceTime` → `Timestamp()==0`; empty `FormatVersion`/`ArtifactID` → attribute absent.
  - `TestNewLogsRejectsInvalid`: invalid event → error, no partial output.
- [ ] **Step 3:** Run `GOTOOLCHAIN=go1.26.0 go test ./contract/` → FAIL (undefined).
- [ ] **Step 4:** Implement. Body via `pcommon.Map.FromRaw`; locator fields written as `LocatorPrefix+key` via `pcommon.Value.FromRaw`.
- [ ] **Step 5:** Run tests → PASS. `go vet ./...` clean.
- [ ] **Step 6: Commit** `feat(contract): event model and OTLP mapping for rf.* contract v0.1`

### Task 2: Contract spec, canonical JSON, schema and golden-vector harness

**Files:**
- Create: `spec/contract.md`, `spec/registry.md`, `spec/event.schema.json`, `spec/formats/vita49.md`, `spec/formats/sigmf.md`, `contract/canonical.go`, `contract/vectortest/vectortest.go`
- Test: `contract/canonical_test.go`

**Interfaces:**
- Consumes: Task 1 `NewLogs`, `Event`.
- Produces:
  ```go
  // Canonical renders logs as a JSON array (2-space indent, trailing newline) of
  // {"event_name","time_unix_nano","severity_number","attributes","body"};
  // ObservedTimestamp and resource attributes are omitted. Records keep emit order;
  // map keys sorted (encoding/json on AsRaw()).
  func Canonical(ld plog.Logs) ([]byte, error)
  // package vectortest
  // Run walks dir/<case>/, calls gen(caseDir), compares Canonical(output) to
  // caseDir/expected.json, validates each record against spec/event.schema.json.
  // `go test ... -update` rewrites expected.json.
  func Run(t *testing.T, dir string, gen func(t *testing.T, caseDir string) plog.Logs)
  ```
- `spec/contract.md` must document: every row of the spec's OTLP-field and attribute tables, locator required keys (Task 1), reserved `rf.*` sub-namespaces and that new ones come by spec revision, that `rf.*` is not an OTel-registered namespace and v0.x is experimental, and the canonical JSON format (so other-language implementations can use `testdata/vectors`). `spec/registry.md`: format names, event names, locator kinds, how a new format registers. `spec/formats/*.md`: body field tables, filled in alongside Tasks 3–7 (stub headings now).
- `event.schema.json` (draft 2020-12): requires `event_name` matching `^[a-z0-9_]+\.[a-z0-9_]+$`, `attributes` requiring `rf.contract.version` (const `"0.1"`), `rf.source.format`, `rf.source.id`; `rf.locator.kind` enum as in Task 1; if `rf.locator.kind` present then `rf.artifact.id` required.

- [ ] **Step 1: Write failing tests** `TestCanonicalStable` (same logs → byte-identical output across 20 runs, body with 10 keys); `TestCanonicalShape` (unmarshal and assert the five keys, no `observed_time_unix_nano`); `TestSchemaRejects` (record missing `rf.source.id` fails schema validation via the vectortest helper's exported `ValidateRecord(raw []byte) error`).
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement `Canonical`, `vectortest.Run`, `vectortest.ValidateRecord` (schema loaded from `spec/event.schema.json` located by walking up to `go.mod`), and write the spec files.
- [ ] **Step 4:** Run `GOTOOLCHAIN=go1.26.0 go test ./contract/...` → PASS.
- [ ] **Step 5: Commit** `feat(spec): contract v0.1 document, JSON schema and golden-vector harness`

### Task 3: VITA 49 packet framing (`formats/vita49`)

**Files:**
- Create: `formats/vita49/packet.go`, `formats/vita49/encode.go`
- Test: `formats/vita49/packet_test.go`, `formats/vita49/fuzz_test.go`

**Interfaces:**
- Produces:
  ```go
  type PacketType uint8 // 0 IFDataNoSID,1 IFData,2 ExtDataNoSID,3 ExtData,4 IFContext,5 ExtContext,6 Command,7 ExtCommand
  type TSI uint8        // 0 None,1 UTC,2 GPS,3 Other
  type TSF uint8        // 0 None,1 SampleCount,2 RealTime(ps),3 FreeRunning
  type ClassID struct { OUI uint32; InfoClass, PacketClass uint16 }
  type Header struct {
      Type PacketType; HasClassID, HasTrailer bool
      TSI TSI; TSF TSF; Count uint8; SizeWords uint16
      Indicator49_2 bool // bits 26..24 that only 49.2 defines for the packet type
  }
  type Packet struct {
      Header Header
      StreamID uint32; HasStreamID bool
      Class *ClassID
      IntegerTS uint32; FractionalTS uint64
      Payload []byte   // between prologue and trailer, aliases input
      Trailer uint32
  }
  func (h Header) IsContext() bool          // types 4,5
  func (p Packet) Time() (time.Time, bool)  // only TSI=UTC with TSF None or RealTime
  func Decode(b []byte) (Packet, error)     // exactly one packet; len(b) must equal SizeWords*4
  func Split(datagram []byte) (packets [][]byte, err error) // walks size fields; err on the first bad packet, returns packets before it
  func Encode(p Packet) ([]byte, error)     // inverse of Decode; computes SizeWords
  var ErrTruncated, ErrBadSize, ErrUnaligned error
  ```
- Bit layout (big-endian 32-bit header): 31–28 type; 27 C; 26 T (data types only); 23–22 TSI; 21–20 TSF; 19–16 count; 15–0 size in words. Stream ID present for odd data types and all context/command types. Class ID = 2 words: OUI in low 24 bits of word 1; word 2 = InfoClass<<16 | PacketClass. Integer TS 1 word if TSI≠0; fractional 2 words if TSF≠0. Trailer = last word if T.

- [ ] **Step 1: Write failing tests:**
  - `TestDecodeHandVector`: a hex literal written by hand, one commented line per 32-bit word (never produced by `Encode`), for: type 1, C=1, T=1, TSI=1 (UTC), TSF=2 (real time), count=3, stream `0x0000002a`, OUI `0xFFFFFA`, info class 1, packet class 2, integer TS 1767225600 (2026-01-01T00:00:00Z), fractional TS 500_000_000_000 ps, one payload word `0xDEADBEEF`, trailer `0x00000000`. Size = 10 words. Assert every field, `Payload` == `DEADBEEF`, and `Time()` == `2026-01-01T00:00:00.5Z`.
  - `TestEncodeRoundTrip`: table of 6 packets covering each TSI/TSF combo, with/without class ID and trailer → `Decode(Encode(p))` equals p.
  - `TestSplit`: two concatenated packets → two slices.
  - `TestSplitMalformed`: len%4≠0 → `ErrUnaligned`; size 0 → `ErrBadSize`; size > remaining → `ErrTruncated` with the earlier valid packet still returned.
  - `FuzzDecode`: seed with the hand vector; property: `Split` and `Decode` never panic.
- [ ] **Step 2:** Run `go test ./formats/vita49/` → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run tests → PASS; `go test -run=^$ -fuzz=FuzzDecode -fuzztime=30s ./formats/vita49/` → no failures.
- [ ] **Step 5: Commit** `feat(vita49): packet framing decode/encode`

### Task 4: VITA 49 context packets (CIF0)

**Files:**
- Create: `formats/vita49/context.go`
- Modify: `formats/vita49/encode.go` (encode `Context`), `spec/formats/vita49.md` (field table)
- Test: `formats/vita49/context_test.go`

**Interfaces:**
- Consumes: Task 3 `Packet`.
- Produces:
  ```go
  type Context struct {
      ChangeIndicator bool
      Fields map[string]any      // body keys below; only present fields
      Present []string           // names of CIF0 bits set but not decoded
      HasCIFExtensions bool      // CIF1/2/3/7 enable bits set
  }
  func DecodeContext(p Packet) (Context, error) // error if !p.Header.IsContext() or payload short
  func EncodeContextPayload(c Context) ([]byte, error) // fixed fields only; used by sim and tests
  ```
- CIF0 bits decoded, in payload order (descending bit), with body key and conversion:

  | bit | words | key | conversion |
  |---|---|---|---|
  | 31 | 0 | → `ChangeIndicator` | |
  | 30 | 1 | `reference_point_id` | uint32 |
  | 29 | 2 | `bandwidth_hz` | uint64 / 2^20 (float64) |
  | 28 | 2 | `if_reference_frequency_hz` | int64 / 2^20 |
  | 27 | 2 | `rf_reference_frequency_hz` | int64 / 2^20 |
  | 26 | 2 | `rf_reference_frequency_offset_hz` | int64 / 2^20 |
  | 25 | 2 | `if_band_offset_hz` | int64 / 2^20 |
  | 24 | 1 | `reference_level_dbm` | int16(low 16) / 2^7 |
  | 23 | 1 | `gain_stage1_db`, `gain_stage2_db` | int16(low)/2^7, int16(high)/2^7 |
  | 22 | 1 | `over_range_count` | uint32 |
  | 21 | 2 | `sample_rate_hz` | uint64 / 2^20 |
  | 20 | 2 | `timestamp_adjustment_ps` | int64 |
  | 19 | 1 | `timestamp_calibration_time` | uint32 |
  | 18 | 1 | `temperature_c` | int16(low) / 2^6 |
  | 17 | 2 | `device_oui`, `device_code` | low 24 of w1, low 16 of w2 |
  | 16 | 1 | `state_event_indicators` | uint32 raw |
  | 15 | 2 | `data_payload_format` | uint64 raw |
  | 14,13,12,11,10 | 11,11,13,13,1 | skipped by length; names `formatted_gps`, `formatted_ins`, `ecef_ephemeris`, `relative_ephemeris`, `ephemeris_reference_id` in `Present` |
  | 9, 8 | variable | not decoded: names `gps_ascii`, `context_association_lists` added to `Present`; decoding stops |

  CIF1/2/3/7 enable bits (1,2,3,7): their CIF words follow CIF0 and are skipped before field decoding; `HasCIFExtensions=true`; fields beyond CIF0's are not decoded.

- [ ] **Step 1: Write failing tests:** `TestDecodeContextHand` (hand-written hex, one commented line per word: CIF0 with bits 31,29,27,24,21 set; bandwidth 20 MHz, RF reference 2.4 GHz, reference level −10 dBm, sample rate 25 MHz, each 64-bit value = Hz × 2^20 split into two words, ref level = −10×128 in the low 16 bits) → assert values exactly; `TestContextRoundTrip` (all fixed fields); `TestContextSkipsGPS` (bits 14 + 21 set → `sample_rate_hz` still correct, `Present` contains `formatted_gps`); `TestContextVariableStops` (bit 9 set with 21 → decoded `sample_rate_hz`, `Present` has `gps_ascii`); `TestContextCIF1Skipped`; `TestContextShortPayload` → error.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement; fill the body field table in `spec/formats/vita49.md`.
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat(vita49): CIF0 context decoding`

### Task 5: SigMF parser (`formats/sigmf`)

**Files:**
- Create: `formats/sigmf/meta.go`, `formats/sigmf/datatype.go`
- Test: `formats/sigmf/meta_test.go`, `formats/sigmf/testdata/*.sigmf-meta`

**Interfaces:**
- Produces:
  ```go
  type Meta struct {
      Global      map[string]any
      Captures    []map[string]any
      Annotations []map[string]any
      Raw         struct{ Global json.RawMessage; Captures, Annotations []json.RawMessage } // for hashing
  }
  func Parse(r io.Reader) (*Meta, error) // numbers decoded with UseNumber then normalized: integers → int64, else float64
  func (m *Meta) Version() string
  func (m *Meta) SampleRate() (float64, bool)
  func (m *Meta) DataPath(metaPath string) string // core:dataset if set (same dir), else <base>.sigmf-data
  func (m *Meta) TimeAt(sample int64) (time.Time, bool) // last capture with sample_start ≤ sample that has core:datetime, + (sample-start)/rate
  func (m *Meta) CaptureCount(i int, totalSamples int64) (int64, bool) // next.start - start, or totalSamples - start for the last; false if unknown
  type Datatype struct { Complex bool; BytesPerComponent int }
  func ParseDatatype(s string) (Datatype, error) // "cf32_le", "ri8", "cu16_be"...
  func (d Datatype) BytesPerSample(channels int) int
  ```

- [ ] **Step 1: Write failing tests:** `TestParseMinimal` (`{"global":{"core:datatype":"cf32_le","core:version":"1.2.0"},"captures":[],"annotations":[]}`); `TestParseUnknownNamespacesKept` (`my:thing` in global survives); `TestIntegersAreInt64` (`core:sample_start` type is int64); `TestTimeAt` (two captures, second with datetime → sample in second resolves; sample in first without datetime → false); `TestCaptureCount`; `TestDatatype` table (`cf32_le`→complex,4,8 bytes/sample for 1 ch; `ri8`→1; `cu16_be`→4; `xx` → error); `TestDataPathDataset`; `TestParseTruncated` → error.
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement. **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat(sigmf): metadata parser`

### Task 6: VITA 49 event mapper + golden vectors

**Files:**
- Create: `receiver/vita49receiver/mapper.go`, `receiver/vita49receiver/artifact.go`, `testdata/vectors/vita49/<case>/{input.bin,meta.json,expected.json}`
- Test: `receiver/vita49receiver/mapper_test.go`, `receiver/vita49receiver/vectors_test.go`

**Interfaces:**
- Consumes: Tasks 1, 2, 3, 4; Task 5 `sigmf.Parse`, `Meta.SampleRate`, `Meta.DataPath` for the SigMF artifact.
- Produces:
  ```go
  type mapperConfig struct {
      SummaryInterval, StreamTimeout time.Duration // defaults 1s, 60s
      DecodeErrorLimit int                          // per summary interval, default 10
      Artifact ArtifactConfig
  }
  type ArtifactConfig struct {
      ID        string `mapstructure:"id"`         // template; "{stream_id}" → "0x0000002a"
      SigMFMeta string `mapstructure:"sigmf_meta"` // template; if set, ID defaults to the .sigmf-data beside it
  }
  type mapper struct{ ... }
  func newMapper(cfg mapperConfig) *mapper
  func (m *mapper) Datagram(b []byte, from string, now time.Time) []contract.Event
  func (m *mapper) Tick(now time.Time) []contract.Event // summaries due + eviction
  ```
- Rules:
  - `rf.source.id` = stream ID as `fmt.Sprintf("0x%08x")`, or `"unidentified"` for types 0/2. Body always includes `stream_id`, `sender` (= `from`), `packet_type`, `integer_timestamp`, `fractional_timestamp`, `tsi`, `tsf`.
  - Packet-count state per (stream ID, data|context). Gap = `(count - (last+1)) mod 16`.
  - `context_change` when the decoded `Fields` differ from the previous ones for that stream (first one always), or `ChangeIndicator` is set. Body adds `fields` (map), `changed` (sorted []string), `present`, `cif_extensions`.
  - `stream_summary` per stream with traffic since the last summary, every `SummaryInterval`: body `packets`, `bytes`, `gaps`, `context_packets`, `data_packets`, `first_timestamp_unix_nano`, `last_timestamp_unix_nano`. SourceTime = last packet time.
  - `decode_error`: body `error`, `sender`, `datagram_bytes`; at most `DecodeErrorLimit` per interval, then one with `suppressed: N` at the next Tick.
  - Streams idle > `StreamTimeout` are deleted at Tick.
  - Locator: with `SigMFMeta`, parse it (cache by mtime) and if the first capture has `core:datetime` and global `core:sample_rate`: `sample_range`, `sample_start = round((t - datetime) * rate)`, summaries add `sample_count`; skip the locator if t precedes datetime. Otherwise, with only `ID`: `time_range` with `start_unix_nano` (and `end_unix_nano` for summaries). With no source time: no locator.

- [ ] **Step 1: Write failing tests** (`mapper_test.go`, fixed `now`):
  - `TestFirstContextEmitsChange`; `TestRepeatedContextNoEvent`; `TestChangedFieldsListed` (retune RF → `changed == ["rf_reference_frequency_hz"]`); `TestChangeIndicatorForcesEvent`.
  - `TestGapAcrossWrap`: counts 14,15,1 → `gaps == 1`; 3 packets in one datagram.
  - `TestSummaryOnlyAfterInterval`; `TestDataPayloadNeverInBody` (assert no `[]byte` anywhere in body).
  - `TestDecodeErrorRateLimit`: 25 bad datagrams, limit 10 → 10 events, then Tick → 1 event with `suppressed == 15`.
  - `TestIdleStreamEvicted`: 10 000 streams, Tick after timeout → internal map empty.
  - `TestSigMFLocator`: temp meta with datetime `2026-01-01T00:00:00Z`, rate 1e6; context at +2.5 s → `sample_start == 2_500_000`, `rf.artifact.id` ends `.sigmf-data`.
  - `TestTimeRangeLocator`; `TestNoSourceTimeNoLocator`.
- [ ] **Step 2: Golden vectors** — `vectors_test.go` calls `vectortest.Run(t, "../../testdata/vectors/vita49", gen)`; gen reads `input.bin` as length-prefixed datagrams (uint32 BE length + bytes), and `meta.json` `{"start_unix_nano":…, "step_ns":…, "ticks_after":[…]}` for synthetic `now` values; runs mapper; `NewLogs("vita49receiver","test","github.com/beaglabs/carnyx/receiver/vita49receiver", events)`. Cases: `context-retune`, `data-gap-wrap`, `malformed`, `no-stream-id`. Write a `//go:build ignore` `testdata/vectors/vita49/gen.go` that builds the `input.bin` files with `vita49.Encode`, plus `context-retune` inputs including the hand vector from Task 3.
- [ ] **Step 3:** Run `go test ./receiver/vita49receiver/` → FAIL.
- [ ] **Step 4:** Implement; generate vectors with `go run testdata/vectors/vita49/gen.go` then `go test ./receiver/vita49receiver/ -update`; **read every `expected.json` by eye** against the rules above before committing.
- [ ] **Step 5:** Run tests → PASS.
- [ ] **Step 6: Commit** `feat(vita49receiver): event mapper and golden vectors`

### Task 7: SigMF event mapper + golden vectors

**Files:**
- Create: `receiver/sigmfreceiver/mapper.go`, `testdata/vectors/sigmf/<case>/{input.sigmf-meta,expected.json}`
- Modify: `spec/formats/sigmf.md`
- Test: `receiver/sigmfreceiver/mapper_test.go`, `receiver/sigmfreceiver/vectors_test.go`

**Interfaces:**
- Consumes: Tasks 1, 2, 5.
- Produces:
  ```go
  type seenSet map[string]struct{} // keys: kind|index|sha256(raw) hex
  func mapMeta(metaPath string, m *sigmf.Meta, dataSize int64, seen seenSet, now time.Time) (events []contract.Event, next seenSet)
  ```
  `dataSize` < 0 means the data file is absent.
- Rules: `rf.source.id` = metaPath (absolute); `rf.artifact.id` = `m.DataPath(metaPath)`. `sigmf.recording`: body = global; emitted when global hash is new; no locator. `sigmf.capture`: body = capture map; locator `sample_range` with `sample_start` and `sample_count` when `CaptureCount` known (total = dataSize / BytesPerSample(`core:num_channels` default 1)); Timestamp from `core:datetime`. `sigmf.annotation`: body = annotation; locator from `core:sample_start`/`core:sample_count`; Timestamp from `TimeAt`. Events ordered recording → captures → annotations by index. `next` contains only keys present in this meta (removed elements drop out; an edited element has a new hash, so it emits again).

- [ ] **Step 1: Write failing tests:** `TestFirstPassEmitsAll`; `TestSecondPassEmitsNothing`; `TestAppendedAnnotationOnly` (add one → exactly one `sigmf.annotation`); `TestAnnotationEdited` (change label → one event); `TestCaptureCountFromDataSize`; `TestNoDatetimeNoTimestamp`.
- [ ] **Step 2: Golden vectors** via `vectortest.Run(t, "../../testdata/vectors/sigmf", gen)` with fixed `now` and `dataSize` read from an optional `data_size` file. Cases: `minimal`, `multi-capture`, `annotations`, `no-datetime`, `unknown-namespace`. Hand-write each `input.sigmf-meta`.
- [ ] **Step 3:** Run → FAIL. **Step 4:** Implement; `-update`; read each `expected.json` by eye. Fill `spec/formats/sigmf.md`.
- [ ] **Step 5:** Run → PASS. **Step 6: Commit** `feat(sigmfreceiver): event mapper and golden vectors`

### Task 8: SigMF Collector receiver (polling watcher + storage)

**Files:**
- Create: `receiver/sigmfreceiver/{config.go,factory.go,receiver.go,state.go}`
- Test: `receiver/sigmfreceiver/{config_test.go,receiver_test.go}`

**Interfaces:**
- Consumes: Task 7 `mapMeta`; Task 1 `NewLogs`.
- Produces:
  ```go
  type Config struct {
      Include      []string      `mapstructure:"include"`       // globs, required, matched files must end .sigmf-meta
      PollInterval time.Duration `mapstructure:"poll_interval"` // default 1s, min 100ms
      StartAt      string        `mapstructure:"start_at"`      // "beginning" (default) | "end": end seeds seen sets on first poll without emitting
      Storage      *component.ID `mapstructure:"storage"`       // optional storage extension
  }
  func (c *Config) Validate() error
  func NewFactory() receiver.Factory // type "sigmf", logs, StabilityLevelAlpha
  ```
- Watch approach: polling (chosen over fsnotify — works on network mounts and Docker volumes). Each poll: expand globs; for files whose (mtime, size) changed, read and `sigmf.Parse`; on parse error keep the old state and retry next poll (no event); stat the data file for `dataSize`; `mapMeta`; `consumer.ConsumeLogs`. Only after the consumer succeeds is the new seen set committed (and persisted under key = metaPath as JSON when `Storage` is set). Files that disappear drop their state.

- [ ] **Step 1: Write failing tests:** `TestConfigValidate` (empty include, bad start_at, interval < 100ms); `TestEmitsOnNewFile` (temp dir, `consumertest.LogsSink`, poll 100ms, write meta → `assert.Eventually` 1 recording + N events); `TestAppendEmitsOnlyNew`; `TestPartialMetaRetried` (write half the JSON, wait 2 polls → 0 events; complete it → events once); `TestStartAtEnd`; `TestConsumerErrorRetries` (sink returns error once → same events delivered next poll, not lost); `TestStatePersisted` (in-memory fake `storage.Extension` in host; restart receiver → no re-emission); `TestShutdownStopsPolling`.
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement. **Step 4:** Run with `-race` → PASS.
- [ ] **Step 5: Commit** `feat(sigmfreceiver): polling Collector receiver with optional storage`

### Task 9: VITA 49 Collector receiver (UDP)

**Files:**
- Create: `receiver/vita49receiver/{config.go,factory.go,receiver.go}`
- Test: `receiver/vita49receiver/{config_test.go,receiver_test.go}`

**Interfaces:**
- Consumes: Task 6 `newMapper`, `ArtifactConfig`.
- Produces:
  ```go
  type Config struct {
      Endpoint         string         `mapstructure:"endpoint"`          // default "0.0.0.0:4991"
      MulticastGroup   string         `mapstructure:"multicast_group"`   // optional IPv4/6 group
      MulticastIface   string         `mapstructure:"multicast_interface"`
      ReadBufferBytes  int            `mapstructure:"read_buffer_bytes"` // SO_RCVBUF, default 4 MiB
      SummaryInterval  time.Duration  `mapstructure:"summary_interval"`  // default 1s
      StreamTimeout    time.Duration  `mapstructure:"stream_timeout"`    // default 60s
      DecodeErrorLimit int            `mapstructure:"decode_error_limit"`
      Artifact         ArtifactConfig `mapstructure:"artifact"`
  }
  func NewFactory() receiver.Factory // type "vita49", logs, StabilityLevelAlpha
  ```
- One read goroutine (64 KiB buffer, copies datagram) feeds `mapper.Datagram`; a ticker calls `Tick`; mapper access is serialized by one goroutine owning it (channel from reader). Events are sent per datagram batch with `NewLogs`. A consumer error is logged with the count of dropped events and counted in a `dropped_events` field of the next `stream_summary`. No retries: the downstream batch/retry processors own that.

- [ ] **Step 1: Write failing tests:** `TestConfigValidate` (bad endpoint, bad multicast addr, zero intervals); `TestReceivesContextChange` (start on `127.0.0.1:0`, send an encoded context packet over UDP, `assert.Eventually` sink has `vita49.context_change` with `rf.source.id=="0x0000002a"`); `TestSummaryEmitted`; `TestShutdownClosesSocket` (port re-bindable after Shutdown); `TestConsumerErrorCountedAsDropped`.
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement. **Step 4:** Run with `-race` → PASS.
- [ ] **Step 5: Commit** `feat(vita49receiver): UDP Collector receiver`

### Task 10: Simulator (`cmd/vita49sim`)

**Files:**
- Create: `cmd/vita49sim/main.go` (flag parsing only), `internal/sim/sim.go`, `internal/sim/sigmfwriter.go`
- Test: `internal/sim/sim_test.go`

**Interfaces:**
- Consumes: Task 3/4 `Encode`, `EncodeContextPayload`; Task 5 `ParseDatatype`, `Parse` (tests).
- Produces: `package sim`: `type Options struct{ Target string; StreamID uint32; SampleRate float64; SamplesPerPacket int; ContextEvery, RetuneEvery, Duration time.Duration; Freqs []float64; RecordDir string; PacketsPerSecond int }`, `type Stats struct{ DataPackets, ContextPackets, ContextChanges, SendErrors int64 }`, `func Run(ctx context.Context, o Options) (Stats, error)`. CLI:
  ```
  vita49sim -target 127.0.0.1:4991 -stream 0x2a -rate 1e6 -samples-per-packet 1000
            -context-every 100ms -retune-every 5s -freqs 2.40e9,2.45e9,2.48e9
            -record DIR -duration 0 -pps 0
  ```
  Data packets: type 1, TSI=UTC, TSF=RealTime, payload `ci16_le` samples (I/Q int16 tone). Context packets: type 4, same stream ID, CIF0 bits 29,27,21,24 (+31 on the packet right after a retune). With `-record DIR`: writes `DIR/<stream_id>.sigmf-data` (the same samples, appended) and atomically rewrites (`tmp` + rename) `DIR/<stream_id>.sigmf-meta` with global `core:datatype "ci16_le"`, `core:sample_rate`, `core:version "1.2.0"`, `core:recorder "vita49sim"`, and one capture per tune with `core:sample_start`, `core:frequency`, `core:datetime` (RFC3339Nano UTC, the same instant as the context packet's timestamp). `-pps` overrides `-rate` pacing for benchmarks: context packets carry `-retune-every` changes and data packets are sent at that packet rate.

- [ ] **Step 1: Write failing tests:** `TestSimEmitsDecodablePackets` (run sim against a local UDP socket for 300 ms; every datagram `vita49.Split`/`Decode`s; ≥1 context packet with `rf_reference_frequency_hz` in `-freqs`); `TestRecordingConsistent` (after a retune, `sigmf.Parse` the meta: capture count == tunes; data file size == samples sent × 4; capture `core:datetime` equals the context packet `Time()`).
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement. **Step 4:** Run → PASS.
- [ ] **Step 5: Commit** `feat(vita49sim): simulator with SigMF recording`

### Task 11: Collector distribution and demo

**Files:**
- Create: `distribution/builder-config.yaml`, `distribution/config.yaml`, `distribution/Dockerfile`, `demo/docker-compose.yaml`, `demo/collector.yaml`, `demo/README.md`, `Makefile`, `scripts/smoke.sh`, `README.md`, `.github/workflows/ci.yaml`

**Interfaces:**
- Consumes: Tasks 8, 9 `NewFactory`; Task 10 binary.
- `builder-config.yaml`: `dist: {name: carnyx-otelcol, description: "Carnyx OpenTelemetry Collector", output_path: ./dist}`; receivers: `github.com/beaglabs/carnyx v0.0.0` with `import: github.com/beaglabs/carnyx/receiver/vita49receiver` and `.../sigmfreceiver`, `otlpreceiver`, contrib `syslogreceiver`; processors `batchprocessor`; exporters `debugexporter`, `otlpexporter`, `otlphttpexporter`; extensions contrib `filestorage`; all collector modules at v0.166.0 / contrib v0.166.0; `replaces: [github.com/beaglabs/carnyx => ../]`.
- `Makefile` targets: `test` (`go test -race ./...`), `dist` (`go run go.opentelemetry.io/collector/cmd/builder@v0.166.0 --config distribution/builder-config.yaml`), `sim`, `demo` (`docker compose -f demo/docker-compose.yaml up --build`), `smoke`, `bench`. All set `GOTOOLCHAIN ?= go1.26.0`.
- Demo compose: `lgtm` (`grafana/otel-lgtm`, ports 3000, 4317, 4318), `collector` (built from `distribution/Dockerfile`, config `demo/collector.yaml`: vita49 on `:4991/udp` with `artifact.sigmf_meta: /recordings/{stream_id}.sigmf-meta`, sigmf watching `/recordings/*.sigmf-meta`, batch → otlp to `lgtm:4317` + debug), `sim` (same image stage, `-target collector:4991 -record /recordings`), shared volume `recordings`.
- `demo/README.md`: `make demo`, open Grafana → Explore → Loki, query `{service_name="carnyx-demo"} | rf_source_format="vita49"`, find a `vita49.context_change`, read `rf.locator.sample_start`, then extract that range with a 6-line Python snippet using `numpy.fromfile(..., dtype=np.int16, offset=sample_start*4)`.
- Root `README.md`: what Carnyx is, the contract in one table, quickstart (`make dist && ./dist/carnyx-otelcol --config distribution/config.yaml`), receiver config reference for both receivers, link to `spec/`, a placeholder benchmark section filled in by Task 12, an "Implementing the contract in another language" section pointing to `testdata/vectors` and the canonical JSON format.
- CI: Go 1.26, `make test`, `go vet`, `make dist`, `make smoke`.

- [ ] **Step 1: Write the smoke test first:** `scripts/smoke.sh` builds dist + sim, starts `dist/carnyx-otelcol --config distribution/config.yaml` (debug exporter, `verbosity: detailed`, vita49 + sigmf on a temp dir), runs sim with `-record` for 6 s with `-retune-every 2s`, then greps collector output for `vita49.context_change`, `rf.locator.kind: Str(sample_range)`, `sigmf.capture`; exit non-zero if any is missing.
- [ ] **Step 2:** Run `make smoke` → FAIL (nothing built).
- [ ] **Step 3:** Write the builder config, configs, Dockerfile, Makefile.
- [ ] **Step 4:** Run `make dist && make smoke` → PASS.
- [ ] **Step 5:** Run `make demo`; confirm in Grafana that the query in `demo/README.md` returns context-change events, and that the snippet reads back samples for one of them. Record what was checked in the commit message.
- [ ] **Step 6:** Write READMEs and CI.
- [ ] **Step 7: Commit** `feat: Collector distribution, demo and docs`

### Task 12: Benchmark

**Files:**
- Create: `bench/cmd/rfbench/main.go`, `bench/sink.go`, `bench/collector.yaml`, `bench/run.sh`
- Test: `bench/sink_test.go`
- Modify: `README.md` (benchmark section)

**Interfaces:**
- Consumes: Task 10 `sim.Run`, `sim.Stats.ContextChanges`; Task 11 dist.
- Produces: `rfbench -collector-udp 127.0.0.1:4991 -sink :4320 -pps 1000,10000,50000 -duration 30s -out bench/results/<date>.md`. The sink is an OTLP/HTTP server on `/v1/logs` decoding with `plogotlp.NewExportRequest().UnmarshalProto`; for each `vita49.context_change` latency = receive time − record `Timestamp`. Each step retunes every 50 ms. Reports per rate: sent context changes, received, dropped (= sent − received after a 5 s drain), p50/p95/p99 latency, data packets sent, sim send errors.
- `bench/collector.yaml`: vita49 receiver → batch (`timeout: 200ms`) → otlphttp to `http://127.0.0.1:4320` (no compression).

- [ ] **Step 1: Write failing tests:** `TestSinkLatency` (POST a request with two context_change records whose Timestamp is now−10ms and now−20ms → sink percentiles within [10ms, 30ms]; one non-context record ignored); `TestPercentiles` (1..100 → p50=50, p95=95, p99=99).
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement `sink.go`, `rfbench`, `run.sh` (builds dist, starts collector with `bench/collector.yaml`, runs rfbench, stops the collector).
- [ ] **Step 4:** Run tests → PASS. Run `bench/run.sh` → results file written; put the table, machine description and command in the README benchmark section. Make no "real-time" claim beyond these numbers.
- [ ] **Step 5: Commit** `feat(bench): source-to-backend latency and drop benchmark`
