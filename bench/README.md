# Benchmark

`./bench/run.sh` (or `make bench`) starts the Carnyx Collector with
[`collector.yaml`](collector.yaml) and runs `rfbench`. For each data packet
rate, `rfbench` streams simulated VITA 49 for 30 s, retuning every 50 ms, and
receives the Collector's OTLP/HTTP output. It reports:

- **Tunes sent**: every one should produce a `vita49.context_change`.
- **Events received / Lost**: counted after a 5 s drain.
- **p50/p95/p99/max latency**: sink receive time − event source timestamp.

Results are written to `bench/results/<timestamp>.md` (git-ignored).
Environment variables: `PPS` (comma-separated rates, default
`1000,10000,50000`) and `DURATION` (default `30s`).
