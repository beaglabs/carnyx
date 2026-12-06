# Carnyx secure sync: zero-trust edge-to-Papyrus transport — design

Status: draft 2026-12-06; not yet approved
Repos: `~/carnyx` (edge exporter, relay/aggregator), `~/papyrus` (unseal service)

## Why

Carnyx will run on edge compute nodes that are often offline, behind NAT, or in places nobody trusts. Today events
leave the Collector through plain OTLP exporters (`otlphttp` to Papyrus, `file`, `debug`). That assumes the network
path and every hop on it are trusted. We want events to be sealed at the edge, carried across untrusted relays, and
opened only inside Papyrus, with the custody signatures proving nothing changed on the way.

## Goals

- Events are encrypted on the edge node to Papyrus's key. Relays and aggregators carry ciphertext and can't read it.
- Sealing is post-quantum (hybrid ML-KEM-768 + X25519) because captured ciphertext can be decrypted later.
- Integrity holds end to end: Papyrus verifies the `custody.*` signature added by `custodyprocessor`, so a relay
  can drop or delay data but not alter it undetected.
- Every node has a cryptographic identity. Peers talk only to nodes holding a current credential from the
  enrollment authority. No shared secrets, no long-lived network trust.
- Edge nodes keep working offline: batches queue durably and drain when a path exists.
- Papyrus still receives ordinary OTLP at `/v1/logs`, from a small unseal service in front of it.

## Non-goals

- Hiding that a node exists or when it sends. Relays see node IDs, timing and batch sizes. Mitigation is
  self-hosted relays, not traffic analysis resistance.
- A general-purpose sync or CRDT layer. The data is append-only, signed, single-writer per node.
- Many-reader group encryption with member rotation (MLS). Revisit if more than a few readers are needed.
- Messaging or tasking from Papyrus to nodes. What flows down is sync state only: credential renewals, signed revocation lists and missing log records.
- Replacing the Collector. Receivers, processors and the other exporters stay; the edge build just drops the ones it
  doesn't need.

## Anti-goals

- A trusted plaintext gateway between the edge and Papyrus.
- Unencrypted control messages that reveal group membership. There is no group state: membership is a signed
  credential check.
- Depending on an unstable Go or Rust API at a crypto boundary without a wrapper we can swap.

## Design

```
edge node (one Go process, the Collector)
  receivers -> custodyprocessor (sign) -> batch -> syncexporter
      syncexporter: persistent queue -> age seal (to Papyrus key) -> signed batch record
                    -> libp2p host (node key + credential)
                                |
                    go-libp2p: direct path (DCUtR), else circuit relay v2
                                |
relay / aggregator (carnyx-relay)       stores and forwards ciphertext only
                                |
Papyrus side: carnyx-unseal (Go)
      fetch batch -> check node credential -> age unseal -> verify custody signatures
      -> POST OTLP to Papyrus /v1/logs
```

### Components

1. **`exporter/syncexporter`** (new, Collector exporter). Takes OTLP logs, marshals the batch, seals it, appends it
   to a per-node signed log, and serves or pushes it over libp2p. Uses the exporter helper's persistent queue
   (`file_storage`) so batches survive restarts and outages.
2. **`internal/seal`** (new). Wraps `filippo.io/age` with the hybrid `mlkem768x25519` recipient. Every envelope
   carries an algorithm ID so the scheme can change without a flag day.
3. **`internal/transport`** (new). The only package that imports `go-libp2p`. Everything else uses a small
   interface (`Dial`, `Accept`, `Announce`, `Fetch`), so the transport stays swappable.
4. **`cmd/carnyx-relay`** (new). A libp2p host running circuit relay v2 (with explicit data and duration limits)
   plus a store-and-forward store of sealed batches. Holds ciphertext only. Can run on any host, including edge
   nodes acting as hubs.
5. **`cmd/carnyx-unseal`** (new, deployed beside Papyrus). Holds the age identity, checks credentials, unseals,
   verifies custody, and forwards plain OTLP to Papyrus. This is the only component that sees plaintext.
6. **`cmd/carnyx-enroll`** (new). The enrollment authority; see below.

### Transport

go-libp2p (`github.com/libp2p/go-libp2p`) provides hosts identified by Ed25519 keys (peer IDs), QUIC transport with
built-in encryption and authentication, NAT traversal, and pub/sub. We use:

- the QUIC transport (TLS 1.3, peer ID bound to the node key) for all connections;
- AutoNAT, circuit relay v2 and DCUtR hole punching so nodes behind NAT can be reached, directly if possible and
  through a self-hosted relay otherwise;
- `go-libp2p-pubsub` (gossipsub) to announce new log heads;
- a small request/response stream protocol (`/carnyx/sync/1`) to fetch sealed batches by `{node_id, seq}`. Batches
  are small and already authenticated by the signed hash chain, so we don't need Bitswap or a block store;
- a `ConnectionGater` that rejects any peer without a valid credential (below), and the resource manager to cap
  connections, streams and memory per peer;
- static bootstrap peers from signed config. No public DHT: discovery on the open internet would reveal our nodes.

### Enrollment and credentials

- The node generates its keypair on the device (TPM-bound where available); the private key never leaves it.
- Bootstrap: TLS to `carnyx-enroll` with a one-time token or a factory-provisioned client cert. The node submits its
  public key.
- The authority returns a short-lived signed credential: node key, role (`producer`, `relay`, `reader`), expiry,
  algorithm ID.
- Renewal uses mutual TLS with the current credential.
- Peers accept a node only if its credential verifies against the authority key and hasn't expired. Revocation is
  expiry plus a signed revocation list that is gossiped.
- Data-path authentication is the libp2p handshake (node key proves the peer ID) plus the credential, which peers
  exchange in a first stream and check in the `ConnectionGater`. There is no second TLS layer.

### Papyrus Devices area (operator interface for enrollment)

Operators enroll and manage nodes in Papyrus, next to API keys and the audit log. Papyrus is the interface and the
audit record; it does not hold signing keys.

- **Device list:** node ID, name, role, credential expiry, last seen, sync status (last `seq` received, queue
  backlog, gaps), configured marking. This is also Gambit's "synchronization-status monitoring".
- **Enroll:** an operator creates a one-time enrollment token for a named device; the device submits its public key;
  an operator approves or denies; approval makes `carnyx-enroll` issue the credential (or the site CA, if the
  deployment's PKI issues certificates).
- **Revoke:** adds the node to the signed revocation list, with who and why.
- **Audit:** enrollment, approval, renewal, revocation and failed attempts are events in Papyrus's audit log.
- **Keys:** `carnyx-enroll`'s signing key lives in an HSM or KMS with the root offline, so a flaw in the Papyrus web
  app cannot mint credentials. Papyrus calls the authority; it is never the signer.

### Wire records

A batch record is `{node_id, seq, prev_hash, alg, sealed_payload, signature}`. The node signs the record with its
key. `prev_hash` chains records so gaps and reordering are detectable. The payload is the age-sealed OTLP logs
request. Custody signatures stay inside the sealed payload, on the events themselves.

## Risks

| Risk | Mitigation |
|---|---|
| go-libp2p is large, and its dependency tree and defaults (public DHT, mDNS, public relays) are built for open networks | Build the host explicitly: no DHT, no mDNS, no default bootstrap peers; pin versions; confine to `internal/transport` |
| Circuit relay v2 is limited by default (data and duration caps) and relays see peer IDs and timing | Self-hosted relays with limits sized for batch traffic; prefer direct paths via DCUtR |
| Hole punching fails on some NATs (symmetric, carrier-grade) | Fall back to relay; measure success rate in milestone 2 |
| Hybrid PQ age recipient is new | Use the reference Go implementation; golden vectors; envelope carries an algorithm ID |
| Relay sees metadata (node IDs, timing, sizes) | Self-hosted relays; pad batches to size buckets if needed |
| Unseal service is a high-value target | Key in KMS/HSM/TPM; separate host; no inbound network except from relays; audit log |
| Signatures are not post-quantum | Algorithm ID in envelopes and credentials; plan ML-DSA migration |
| Offline nodes accumulate unbounded queues | Queue size and age limits with a loud drop policy and a metric |

## Milestones

1. **Seal spike.** `internal/seal` encrypts a batch and `carnyx-unseal` decrypts it with `mlkem768x25519`; golden
   vectors. No network.
2. **Transport spike.** Two nodes and a relay over go-libp2p across NAT, with the credential gater; measure
   throughput, memory and hole-punch success with `bench/`.
3. **Exporter.** `syncexporter` with persistent queue, signed batch log, end-to-end to `carnyx-unseal` and a Papyrus
   instance in `demo/`.
4. **Enrollment.** `carnyx-enroll`, credentials, renewal, revocation.
5. **Hardening.** Fuzzing of the batch record parser, failure-injection tests
   (relay down, node offline, replayed or reordered records).

## DIU GAMBIT alignment

The DIU Gambit (Resource Optimized Compute) call (responses due 2026-12-15) is the target deployment. Its page asks for
the following; this is how the design maps to it. Source: https://www.diu.mil/work-with-us/submit-solution/PROJ00667

| Gambit asks for | This design |
|---|---|
| Zero-trust storage, tokenized access, end-to-end encrypted transport, authenticated access, integrity controls, audit logging | Sealed batches, node credentials, signed hash-chained log, custody signatures; audit log in relay and unseal (to build) |
| Edge nodes queue data while disconnected, resume and reconcile on reconnect | Persistent queue; `prev_hash` chain makes gaps detectable and resumable by `seq` |
| Peer-to-peer and mesh sync so nodes share updates when enterprise links are down | libp2p mesh between edge nodes (gossipsub heads, `/carnyx/sync/1` fetch); not just edge to relay |
| Prioritize critical updates; compression; fragment and reassemble packets | **To add:** priority classes in the queue and sync protocol; compress before sealing; chunked batch transfer |
| Bidirectional sync with a designated primary cloud resource | **Covered.** The primary cloud resource is Papyrus (via `carnyx-unseal`). Sync is two-way: each node pushes its own log up and pulls what it is missing (peers' records, signed revocation lists, credential renewals) from relays, peers and the primary, resuming by `seq` and reconciling by `prev_hash`. Papyrus's authoritative state wins on conflict. No messaging or tasking |
| Integration with War Data Platform (WDP) and other named systems | WDP is a downstream consumer of Papyrus, not a second reader of the sealed data. Papyrus unseals, verifies custody, enforces marking, then exports to WDP. The Papyrus-to-WDP interface is outside this spec |
| Automated marking by configurable rulesets, policy-based sanitization, RBAC/ABAC | `marking.*` and Papyrus enforcement exist; credential roles map to RBAC. Sanitization and ABAC are not designed here |
| Air-gap-capable management, standalone operation, local audit logging | No internet dependency by construction (static bootstrap, self-hosted relay); local audit log to build |
| Cross-enclave transfer, IL2 to IL6/7 | Not needed for this deployment (one network); out of scope here |
| Active ATO/PA at IL5+ or an accelerated path | Not held by Carnyx; the submission should state the path |

The page does not specify PKI, TPM, FIPS or CNSA requirements, CPU architecture, or sync targets (RPO/RTO,
retention). The CSO procedures PDF linked from the page might say more; I have not read it.

### Crypto compliance (needs a decision before the submission claims anything)

My reading, not from the Gambit page: DoD IL5 systems normally require FIPS 140-validated cryptography, and National
Security Systems follow CNSA 2.0. `age` (ChaCha20-Poly1305, X25519) is not a FIPS-validated construction, and the age
`mlkem768x25519` recipient uses ML-KEM-768, whereas CNSA 2.0 calls for ML-KEM-1024 as I understand it. Before claiming
"quantum-ready" to DoD, confirm which applies and whether the envelope should be HPKE or CMS with AES-256-GCM,
ML-KEM-1024 and a FIPS-validated module (Go's `crypto/internal/fips140` boundary or a validated library). The
envelope already carries an algorithm ID, so this changes `internal/seal`, not the architecture.

## Open questions

- **PKI.** Carnyx's operator has a PKI but doesn't know where it must be deployed for Gambit. Make the enrollment
  authority pluggable: accept X.509 credentials from the deployment's own PKI (for example DoD PKI) as well as
  `carnyx-enroll` credentials, and bind the node's libp2p key to the certificate. Which CA issues node identities
  is a question for DIU or the Navy site, not something to decide here.
- **TPM.** Unknown, and Gambit doesn't say. Design for none: software keys with file permissions and an optional TPM
  or PKCS#11 signer interface; document the weaker guarantee.
- **Edge hardware.** Gambit names existing DoW/DoN GPU-enabled hardware at the tactical edge, with no SWaP, CPU
  architecture or sizing. Build for linux/amd64 and linux/arm64 and measure footprint in milestone 2.
- **Readers.** Papyrus only. WDP and other Gambit systems reach the data through Papyrus, so the sealed envelope has one recipient (the unseal key). The Papyrus-to-WDP export format and interface are undefined: the Gambit page names WDP but no data standard or protocol, so ask DIU or the Navy site.
- **Node-to-node sync.** Required: Gambit explicitly asks for peer-to-peer and mesh sync.
- **Conflict handling.** Logs are single-writer so there are no conflicts for events; any bidirectional state needs a
  rule (authoritative source wins, per Gambit's "authoritative source of truth").
