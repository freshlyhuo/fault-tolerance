#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
GO_BIN="${GO_BIN:-go}"
OUTPUT_DIR="${1:-$ROOT_DIR/build/repair_microservice_test}"
GOCACHE_DIR="${GOCACHE:-/tmp/go-build}"
TEST_TARGET_ADDR="${TEST_TARGET_ADDR:-127.0.0.1:4553}"
mkdir -p "$OUTPUT_DIR" "$GOCACHE_DIR"
OUTPUT_DIR=$(CDPATH= cd -- "$OUTPUT_DIR" && pwd)

# Build a separate repair copy; production and serial templates are unchanged.
sh "$ROOT_DIR/scripts/build_repair_microservice.sh" "$OUTPUT_DIR/repair_build"
OVERLAY_PATH="$OUTPUT_DIR/repair_build/overlay/overlay.json"
MOCK_DIR="$OUTPUT_DIR/repair_target_mock"
REPAIR_DIR="$OUTPUT_DIR/fault_repair_microservice_test"
mkdir -p "$MOCK_DIR" "$REPAIR_DIR"
cp -R "$ROOT_DIR/fault-recovery/test_container/repair_target_mock/." "$MOCK_DIR/"
cp -R "$OUTPUT_DIR/repair_build/fault_repair_microservice/." "$REPAIR_DIR/"

cd "$ROOT_DIR"
echo "[build] all-in-one target mock and test runner"
GOCACHE="$GOCACHE_DIR" CGO_ENABLED=0 GOOS=sylixos GOARCH=arm64 GOARM64=v8.0 \
  "$GO_BIN" build -overlay "$OVERLAY_PATH" -trimpath -ldflags="-s -w" \
  -o "$MOCK_DIR/rootfs/apps/repair-target-mock" ./cmd/repair_target_mock
GOCACHE="$GOCACHE_DIR" CGO_ENABLED=0 GOOS=sylixos GOARCH=arm64 GOARM64=v8.0 \
  "$GO_BIN" build -overlay "$OVERLAY_PATH" -trimpath -ldflags="-s -w" \
  -o "$OUTPUT_DIR/repair-microservice-test-sylixos" ./cmd/repair_microservice_test
cp "$OUTPUT_DIR/repair-microservice-test-sylixos" "$REPAIR_DIR/rootfs/apps/repair-microservice-test"
cp "$OUTPUT_DIR/repair_build/overlay/adaptation.json" "$MOCK_DIR/board-adaptation.json"

python3 - "$REPAIR_DIR" "$TEST_TARGET_ADDR" <<'PY'
import json
from pathlib import Path
import sys
root = Path(sys.argv[1])
config_path = root / 'rootfs/etc/repair-services.json'
cfg = json.loads(config_path.read_text())
for service in cfg['services'].values():
    service.update(enabled=True, address=sys.argv[2], method='SET', connect_timeout_ms=500, request_timeout_ms=500)
config_path.write_text(json.dumps(cfg, indent=2) + '\n')
oci_path = root / 'config.json'
oci = json.loads(oci_path.read_text())
oci['hostname'] = 'fault_repair_microservice_test'
oci['process']['env'] = [v for v in oci['process']['env'] if not v.startswith(('VSOA_PASSWORD=', 'POWER_VSOA_PASSWORD=', 'THERMAL_VSOA_PASSWORD='))]
oci['process']['env'] += ['VSOA_PASSWORD=repair-test-repair', 'POWER_VSOA_PASSWORD=repair-test-target', 'THERMAL_VSOA_PASSWORD=repair-test-target']
oci_path.write_text(json.dumps(oci, indent=2) + '\n')
PY
for document in BOARD_EXECUTABLES EXECUTABLE_CLEANUP BOARD_FAULT_TEST BOARD_PLAN_ONLY REPAIR_MICROSERVICE_TEST; do
  cp "$ROOT_DIR/docs/$document.md" "$OUTPUT_DIR/"
done
cp "$ROOT_DIR/docs/REPAIR_MICROSERVICE_TEST.md" "$REPAIR_DIR/README.md"
sh "$ROOT_DIR/scripts/pack_ecs_image.sh" "$MOCK_DIR" repair_target_mock:latest \
  "$OUTPUT_DIR/repair_target_mock.tar"
sh "$ROOT_DIR/scripts/pack_ecs_image.sh" "$REPAIR_DIR" fault_repair_microservice_test:latest \
  "$OUTPUT_DIR/fault_repair_microservice_test.tar"
echo "[done] $OUTPUT_DIR/repair_target_mock.tar"
echo "[done] $OUTPUT_DIR/fault_repair_microservice_test.tar"
echo "[done] $OUTPUT_DIR/repair-microservice-test-sylixos"
echo "[test routing] POWER and THERMAL -> $TEST_TARGET_ADDR (SET)"
