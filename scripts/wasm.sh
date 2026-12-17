#!/usr/bin/env bash
# Builds the WebAssembly engine, checks that it gives exactly the same results
# as the native build, and records sizes and speeds in results/wasm.json.
#
# usage: scripts/wasm.sh [SEEDS]   (default 50)
# Measure on an idle machine: the speeds depend on load.
set -euo pipefail
cd "$(dirname "$0")/.."
seeds="${1:-50}"
out="${OUT:-results/wasm.json}"
build="${BUILD:-bin/wasm}"
mkdir -p "$build"

goroot="$(go env GOROOT)"
wasm_exec="$goroot/lib/wasm/wasm_exec.js"           # Go 1.24 and later
[ -f "$wasm_exec" ] || wasm_exec="$goroot/misc/wasm/wasm_exec.js"
cp "$wasm_exec" "$build/wasm_exec.js"

dirty=""
[ -z "$(git status --porcelain --untracked-files=normal -- . ':!results' ':!bin')" ] || dirty="-dirty"
engine="$(git rev-parse --short HEAD)$dirty"
GOOS=js GOARCH=wasm go build -trimpath -ldflags "-X raftlab/bridge.Engine=$engine" \
  -o "$build/raftlab.wasm" ./cmd/raftlab-wasm
go build -o "$build/raftlab-wasm-native" ./cmd/raftlab-wasm

raw=$(stat -c %s "$build/raftlab.wasm")
gz=$(gzip -9 -c "$build/raftlab.wasm" | wc -c)

corpus=harness/testdata/schedules
t0=$(date +%s.%N)
"$build/raftlab-wasm-native" -parity -seeds "$seeds" -corpus "$corpus" > "$build/parity-native.txt"
t1=$(date +%s.%N)
node web/test/parity.mjs "$build/wasm_exec.js" "$build/raftlab.wasm" 1 "$seeds" "$corpus" > "$build/parity-wasm.txt"
t2=$(date +%s.%N)

if ! cmp -s "$build/parity-native.txt" "$build/parity-wasm.txt"; then
  echo "native and wasm results differ:" >&2
  diff "$build/parity-native.txt" "$build/parity-wasm.txt" | head -20 >&2
  exit 1
fi
runs=$(wc -l < "$build/parity-native.txt")
echo "parity: $runs runs identical (seeds 1-$seeds plus the corpus)"
echo "wasm: $raw bytes, $gz gzip -9"

python3 - "$out" <<PY
import json, sys, platform, os
native, wasm = $t1 - $t0, $t2 - $t1
d = {
  "command": "scripts/wasm.sh $seeds",
  "engine": "$engine",
  "go": "$(go env GOVERSION)",
  "node": "$(node --version)",
  "cpus": os.cpu_count(),
  "load_avg_1m_at_end": os.getloadavg()[0],
  "wasm_bytes": $raw,
  "wasm_gzip9_bytes": $gz,
  "parity_runs": $runs,
  "parity_identical": True,
  "native_seconds": round(native, 3),
  "wasm_node_seconds": round(wasm, 3),
  "note": "Both timings cover the same runs (seeds plus corpus) and include process start-up; wasm also includes instantiation. Speeds depend on machine load (see load_avg_1m_at_end).",
}
json.dump(d, open(sys.argv[1], "w"), indent=2)
open(sys.argv[1], "a").write("\n")
PY
echo "wrote $out"
