#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
GO_BIN="${GO_BIN:-go}"
OUTPUT_DIR="${1:-$ROOT_DIR/build/data_center}"
GOCACHE_DIR="${GOCACHE:-/tmp/go-build}"
IMAGE_TAG="${IMAGE_TAG:-data_center:startupfix}"
BUILD_ID=$(date -u +%Y%m%dT%H%M%SZ)
if ! command -v "${ECSC_BIN:-ecsc}" >/dev/null 2>&1; then
  echo "ECSC is required; install it with: npm install -g ecsc" >&2
  exit 1
fi
mkdir -p "$OUTPUT_DIR" "$GOCACHE_DIR"
OUTPUT_DIR=$(CDPATH= cd -- "$OUTPUT_DIR" && pwd)
GOROOT_DIR=$("$GO_BIN" env GOROOT)
OVERLAY_PATH=$(python3 "$ROOT_DIR/scripts/sylixos_overlay/generate.py" \
  --goroot "$GOROOT_DIR" --output "$OUTPUT_DIR/overlay")
BUNDLE_DIR="$OUTPUT_DIR/data_center"
mkdir -p "$BUNDLE_DIR/rootfs/apps" "$BUNDLE_DIR/rootfs/var/log"
cp -R "$ROOT_DIR/containers/resource_wave/." "$BUNDLE_DIR/"

cd "$ROOT_DIR"
echo "[build] bounded CPU/memory wave for SylixOS/ARM64"
GOCACHE="$GOCACHE_DIR" CGO_ENABLED=0 GOOS=sylixos GOARCH=arm64 GOARM64=v8.0 \
  "$GO_BIN" build -overlay "$OVERLAY_PATH" -trimpath -ldflags="-s -w -X main.buildID=$BUILD_ID" \
  -o "$BUNDLE_DIR/rootfs/apps/resource-wave" ./cmd/resource_wave
cp "$OUTPUT_DIR/overlay/adaptation.json" "$BUNDLE_DIR/board-adaptation.json"
sh "$ROOT_DIR/scripts/pack_ecs_image.sh" "$BUNDLE_DIR" "$IMAGE_TAG" \
  "$OUTPUT_DIR/data_center.tar"
python3 - "$OUTPUT_DIR/data_center.tar" "$IMAGE_TAG" "$BUILD_ID" <<'PY'
import hashlib
import json
from pathlib import Path
import sys

image = Path(sys.argv[1])
digest = hashlib.sha256(image.read_bytes()).hexdigest()
(image.parent / 'SHA256SUMS').write_text(f'{digest}  {image.name}\n')
(image.parent / 'image-info.json').write_text(json.dumps({
    'image_tag': sys.argv[2], 'build_id': sys.argv[3], 'sha256': digest,
    'startup_reference': 'fault_repair_microservice',
    'entrypoint': '/apps/resource-wave', 'log_file': '/var/log/data_center.log',
}, indent=2) + '\n')
PY
echo "[tag] $IMAGE_TAG [build] $BUILD_ID"
echo "[done] upload $OUTPUT_DIR/data_center.tar to ECSM (SylixOS ARM64 node)"
