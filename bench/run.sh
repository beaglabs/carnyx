#!/usr/bin/env bash
# Source-to-backend latency and loss benchmark for vita49.context_change.
#   ./bench/run.sh                         # 1k, 10k, 50k packets/s for 30 s each
#   PPS=1000,100000 DURATION=10s ./bench/run.sh
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
[ -x dist/carnyx-otelcol ] || make dist

out="bench/results/$(date -u +%Y%m%dT%H%M%SZ).md"
mkdir -p bench/results
dist/carnyx-otelcol --config bench/collector.yaml >bench/results/collector.log 2>&1 &
col_pid=$!
trap 'kill "$col_pid" 2>/dev/null || true' EXIT
sleep 3

go run ./bench/cmd/rfbench -pps "${PPS:-1000,10000,50000}" -duration "${DURATION:-30s}" -out "$out"
echo "bench: results written to $out"
