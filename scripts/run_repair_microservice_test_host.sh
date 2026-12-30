#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
GO_BIN="${GO_BIN:-go}"
OUTPUT_DIR="${1:-$ROOT_DIR/build/repair_microservice_test_host}"
GOCACHE_DIR="${GOCACHE:-/tmp/go-build}"
TARGET_ADDR="${TEST_TARGET_ADDR:-127.0.0.1:14553}"
REPAIR_ADDR="${TEST_REPAIR_ADDR:-127.0.0.1:14552}"
mkdir -p "$OUTPUT_DIR" "$GOCACHE_DIR"
OUTPUT_DIR=$(CDPATH= cd -- "$OUTPUT_DIR" && pwd)
cd "$ROOT_DIR"
BIN_DIR=$(mktemp -d "${TMPDIR:-/tmp}/repair-host.XXXXXX")
MOCK_PID=""
REPAIR_PID=""
cleanup() {
  if [ -n "$REPAIR_PID" ]; then kill "$REPAIR_PID" 2>/dev/null || true; wait "$REPAIR_PID" 2>/dev/null || true; fi
  if [ -n "$MOCK_PID" ]; then kill "$MOCK_PID" 2>/dev/null || true; wait "$MOCK_PID" 2>/dev/null || true; fi
  rm -rf "$BIN_DIR"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
for program in repair_target_mock repair_microservice repair_microservice_test; do
  GOCACHE="$GOCACHE_DIR" "$GO_BIN" build -o "$BIN_DIR/$program" "./cmd/$program"
done
RUN_DIR=$(mktemp -d "$OUTPUT_DIR/run.XXXXXX")
python3 - "$ROOT_DIR" "$RUN_DIR" "$REPAIR_ADDR" "$TARGET_ADDR" <<'PY'
import json
from pathlib import Path
import sys
repo, run = Path(sys.argv[1]), Path(sys.argv[2])
cfg = json.loads((repo / 'fault-recovery/test_container/fault_repair_microservice/rootfs/etc/repair-services.json').read_text())
cfg['listen'] = sys.argv[3]
cfg['journal_path'] = str(run / 'dispatch.jsonl')
for service in cfg['services'].values():
    service.update(enabled=True, address=sys.argv[4], method='SET', connect_timeout_ms=500, request_timeout_ms=500)
(run / 'repair-services.json').write_text(json.dumps(cfg, indent=2) + '\n')
PY
MOCK_VSOA_PASSWORD=repair-test-target "$BIN_DIR/repair_target_mock" -addr "$TARGET_ADDR" >"$RUN_DIR/target.log" 2>&1 &
MOCK_PID=$!
VSOA_PASSWORD=repair-test-repair POWER_VSOA_PASSWORD=repair-test-target THERMAL_VSOA_PASSWORD=repair-test-target \
  "$BIN_DIR/repair_microservice" -config "$RUN_DIR/repair-services.json" >"$RUN_DIR/repair.log" 2>&1 &
REPAIR_PID=$!
if "$BIN_DIR/repair_microservice_test" -repair-addr "$REPAIR_ADDR" -target-addr "$TARGET_ADDR" -report "$RUN_DIR/report.json"; then
  # A stale service on the same port must not conceal a new process's bind failure.
  kill -0 "$MOCK_PID"
  kill -0 "$REPAIR_PID"
else
  echo "[target log]"
  tail -n 30 "$RUN_DIR/target.log"
  echo "[repair log]"
  tail -n 30 "$RUN_DIR/repair.log"
  exit 1
fi
echo "[artifacts] $RUN_DIR"
