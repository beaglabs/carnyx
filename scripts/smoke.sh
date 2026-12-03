#!/usr/bin/env bash
# End-to-end smoke test: run the Carnyx Collector with the sample config, stream
# simulated VITA 49 with a SigMF recording, and check the debug output for the
# events the design promises.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
work=$(mktemp -d)
trap 'kill "${col_pid:-}" 2>/dev/null || true; rm -rf "$work"' EXIT

export CARNYX_RECORDINGS="$work/recordings"
mkdir -p "$CARNYX_RECORDINGS"

[ -x dist/carnyx-otelcol ] || { echo "smoke: dist/carnyx-otelcol missing; run make dist" >&2; exit 1; }
go build -o "$work/vita49sim" ./cmd/vita49sim

dist/carnyx-otelcol --config distribution/config.yaml >"$work/collector.log" 2>&1 &
col_pid=$!
sleep 3

"$work/vita49sim" -target 127.0.0.1:4991 -rate 1e5 -retune-every 2s -duration 6s -record "$CARNYX_RECORDINGS"
sleep 3
kill "$col_pid"
wait "$col_pid" 2>/dev/null || true

fail=0
check() {
  if grep -q -- "$1" "$work/collector.log"; then
    echo "smoke: ok      $2"
  else
    echo "smoke: MISSING $2 ($1)"
    fail=1
  fi
}
check 'vita49.context_change' 'VITA 49 context change events'
check 'vita49.stream_summary' 'VITA 49 stream summaries'
check 'rf.locator.kind: Str(sample_range)' 'sample_range locators'
check 'rf.locator.sample_start: Int(200000)' 'second tune points at sample 200000 (2 s x 100 kS/s)'
check 'sigmf.capture' 'SigMF capture events'
check 'host.name: Str(' 'host.name stamped by resourcedetection'
check 'sigmf.recording' 'SigMF recording event'
if [ "$fail" -ne 0 ]; then
  echo "--- collector log (tail) ---"
  tail -60 "$work/collector.log"
  exit 1
fi
echo "smoke: passed"
