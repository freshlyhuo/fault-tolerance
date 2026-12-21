#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
GO_BIN="${GO_BIN:-go}"
OUTPUT_DIR="${1:-$ROOT_DIR/build/repair_microservice}"
GOCACHE_DIR="${GOCACHE:-/tmp/go-build}"
if ! command -v "${ECSC_BIN:-ecsc}" >/dev/null 2>&1; then
  echo "ECSC is required; install it with: npm install -g ecsc" >&2
  exit 1
fi
mkdir -p "$OUTPUT_DIR" "$GOCACHE_DIR"
OUTPUT_DIR=$(CDPATH= cd -- "$OUTPUT_DIR" && pwd)
GOROOT_DIR=$("$GO_BIN" env GOROOT)
OVERLAY_PATH=$(python3 "$ROOT_DIR/scripts/sylixos_overlay/generate.py" \
  --goroot "$GOROOT_DIR" --output "$OUTPUT_DIR/overlay")

# Keep the checked-in serial and microservice templates untouched.
BUNDLE_DIR="$OUTPUT_DIR/fault_repair_microservice"
mkdir -p "$BUNDLE_DIR"
cp -R "$ROOT_DIR/fault-recovery/test_container/fault_repair_microservice/." "$BUNDLE_DIR/"
for document in BOARD_EXECUTABLES EXECUTABLE_CLEANUP BOARD_FAULT_TEST BOARD_PLAN_ONLY REPAIR_MICROSERVICE_TEST; do
  cp "$ROOT_DIR/docs/$document.md" "$OUTPUT_DIR/"
  cp "$ROOT_DIR/docs/$document.md" "$BUNDLE_DIR/"
done

echo "[build] SylixOS/ARM64 microservice repair (45-bit heap; baseline ARM64)"
cd "$ROOT_DIR"
GOCACHE="$GOCACHE_DIR" CGO_ENABLED=0 GOOS=sylixos GOARCH=arm64 GOARM64=v8.0 \
  "$GO_BIN" build -overlay "$OVERLAY_PATH" -trimpath -ldflags="-s -w" \
  -o "$BUNDLE_DIR/rootfs/apps/repair-microservice" ./cmd/repair_microservice

# The upstream client must understand microservice replies instead of requiring
# serial sent/bytes fields. Build the matching integration program with the same
# board adaptations; the existing serial image remains usable with this client.
GOCACHE="$GOCACHE_DIR" CGO_ENABLED=0 GOOS=sylixos GOARCH=arm64 GOARM64=v8.0 \
  "$GO_BIN" build -overlay "$OVERLAY_PATH" -trimpath -ldflags="-s -w" \
  -o "$OUTPUT_DIR/integration-health-diagnosis-pubsub-sylixos" ./cmd/integration_health_diagnosis_pubsub
GOCACHE="$GOCACHE_DIR" CGO_ENABLED=0 GOOS=sylixos GOARCH=arm64 GOARM64=v8.0 \
  "$GO_BIN" build -overlay "$OVERLAY_PATH" -trimpath -ldflags="-s -w" \
  -o "$OUTPUT_DIR/repair-container-probe-sylixos" ./cmd/repair_container_probe
cp "$OUTPUT_DIR/overlay/adaptation.json" "$BUNDLE_DIR/board-adaptation.json"
cp -f "$ROOT_DIR/internal/vsoaserver/LICENSE" "$BUNDLE_DIR/rootfs/etc/vsoa-server-LICENSE"
sh "$ROOT_DIR/scripts/pack_ecs_image.sh" "$BUNDLE_DIR" fault_repair_microservice:latest \
  "$OUTPUT_DIR/fault_repair_microservice.tar"
echo "[done] $OUTPUT_DIR/fault_repair_microservice.tar"
echo "[done] matching client and probe: $OUTPUT_DIR"
echo "[required] configure actual POWER/THERMAL addresses and RPC methods before enabling"
