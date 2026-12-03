#!/usr/bin/env bash
# Local end-to-end demo, no containers: run the Carnyx Collector and the VITA 49
# simulator, then follow each retune event back to its samples in the SigMF
# recording.
#   DEMO_SECONDS=20 ./scripts/demo.sh
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
export CARNYX_DEMO_DIR="$root/demo/out"
seconds=${DEMO_SECONDS:-16}

rm -rf "$CARNYX_DEMO_DIR"
mkdir -p "$CARNYX_DEMO_DIR/recordings"

[ -x dist/carnyx-otelcol ] || make dist
go build -o "$CARNYX_DEMO_DIR/vita49sim" ./cmd/vita49sim

echo "demo: starting the Carnyx Collector (log: demo/out/collector.log)"
dist/carnyx-otelcol --config demo/collector.yaml >"$CARNYX_DEMO_DIR/collector.log" 2>&1 &
col_pid=$!
trap 'kill "$col_pid" 2>/dev/null || true' EXIT
sleep 3

echo "demo: simulated radio streaming for ${seconds}s, retuning every 5s"
"$CARNYX_DEMO_DIR/vita49sim" -target 127.0.0.1:4991 -rate 1e6 -retune-every 5s \
  -duration "${seconds}s" -record "$CARNYX_DEMO_DIR/recordings"
sleep 3
kill "$col_pid"
wait "$col_pid" 2>/dev/null || true
trap - EXIT

echo
python3 demo/open_event.py "$CARNYX_DEMO_DIR/events.jsonl"
echo
echo "demo: OTLP logs are in demo/out/events.jsonl; the recording is in demo/out/recordings/"
