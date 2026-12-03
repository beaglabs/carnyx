#!/usr/bin/env bash
# Every sensing domain end to end, no containers: carnyxsim feeds GNSS, AIS,
# ADS-B, radar, network-sensor and hydrophone data to the Carnyx Collector,
# which marks and signs each record and writes it to demo/out/domains.jsonl.
# With PAPYRUS_ENDPOINT and PAPYRUS_API_KEY set it also sends it to Papyrus.
#   DEMO_SECONDS=60 ./scripts/demo-domains.sh
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
export CARNYX_DEMO_DIR="$root/demo/out"
seconds=${DEMO_SECONDS:-45}

rm -rf "$CARNYX_DEMO_DIR/domains" "$CARNYX_DEMO_DIR/domains.jsonl" "$CARNYX_DEMO_DIR/custody.pem"
mkdir -p "$CARNYX_DEMO_DIR/domains"
[ -x dist/carnyx-otelcol ] || make dist
go build -o "$CARNYX_DEMO_DIR/carnyxsim" ./cmd/carnyxsim
go run ./cmd/carnyx-custody keygen -out "$CARNYX_DEMO_DIR/custody.pem" | tee "$CARNYX_DEMO_DIR/custody.pub"

configs=(--config demo/domains.yaml)
if [ -n "${PAPYRUS_ENDPOINT:-}" ]; then
  configs+=(--config demo/papyrus.yaml)
  echo "demo: also sending to $PAPYRUS_ENDPOINT"
fi

# The simulators listen first, so the collector's TCP feeds connect at once.
"$CARNYX_DEMO_DIR/carnyxsim" all -dir "$CARNYX_DEMO_DIR/domains" -duration "$((seconds + 8))s" &
sim_pid=$!
sleep 1
echo "demo: starting the Carnyx Collector (log: demo/out/domains-collector.log)"
dist/carnyx-otelcol "${configs[@]}" >"$CARNYX_DEMO_DIR/domains-collector.log" 2>&1 &
col_pid=$!
trap 'kill "$col_pid" "$sim_pid" 2>/dev/null || true' EXIT
echo "demo: simulating every domain for ${seconds}s"
sleep "$seconds"
kill "$col_pid"
wait "$col_pid" 2>/dev/null || true
trap - EXIT
kill "$sim_pid" 2>/dev/null || true
wait "$sim_pid" 2>/dev/null || true

echo
python3 - "$CARNYX_DEMO_DIR/domains.jsonl" <<'PY'
import collections, json, sys
counts, signed = collections.Counter(), 0
for line in open(sys.argv[1]):
    for rl in json.loads(line).get("resourceLogs", []):
        for sl in rl.get("scopeLogs", []):
            for lr in sl.get("logRecords", []):
                attrs = {a["key"]: a["value"] for a in lr.get("attributes", [])}
                domain = next((k.split(".")[0] for k in attrs if k.endswith(".contract.version")), "?")
                counts[(domain, lr.get("eventName", "?"))] += 1
                signed += "custody.signature" in attrs
for (domain, name), n in sorted(counts.items()):
    print(f"  {domain:9} {name:28} {n}")
print(f"demo: {sum(counts.values())} events, {signed} signed into the custody chain")
PY
echo "demo: events are in demo/out/domains.jsonl; the custody public key is in demo/out/custody.pub"
