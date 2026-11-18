#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
GO_BIN="${GO_BIN:-go}"
BUILD_DIR="$ROOT_DIR/build"
BUNDLE_DIR="$BUILD_DIR/board_fault_tolerance"
GOCACHE_DIR="${GOCACHE:-/tmp/go-build}"
mkdir -p "$BUILD_DIR" "$GOCACHE_DIR"
GOROOT_DIR=$("$GO_BIN" env GOROOT)
OVERLAY_PATH=$(python3 "$ROOT_DIR/scripts/sylixos_overlay/generate.py" \
  --goroot "$GOROOT_DIR" --output "$BUILD_DIR/board_overlay")

# Compile all programs before replacing the current deployable files.
STAGING_DIR=$(mktemp -d "$BUILD_DIR/.board-build.XXXXXX")
cleanup() { rm -rf "$STAGING_DIR"; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cd "$ROOT_DIR"
TAB=$(printf '\t')
while IFS="$TAB" read -r program package guide; do
  case "$program" in ''|\#*) continue ;; esac
  echo "[build] $program ($package)"
  GOCACHE="$GOCACHE_DIR" CGO_ENABLED=0 GOOS=sylixos GOARCH=arm64 GOARM64=v8.0 \
    "$GO_BIN" build -overlay "$OVERLAY_PATH" -trimpath -ldflags="-s -w" \
    -o "$STAGING_DIR/$program" "$package"
done < "$ROOT_DIR/scripts/board_programs.tsv"

mkdir -p \
  "$STAGING_DIR/fault-diagnosis/configs" \
  "$STAGING_DIR/fault-recovery/configs" \
  "$STAGING_DIR/docs" \
  "$STAGING_DIR/scripts" \
  "$STAGING_DIR/logs" \
  "$STAGING_DIR/repair-test"
cp "$ROOT_DIR/fault-diagnosis/configs/fault_trees_multi_template.json" "$STAGING_DIR/fault-diagnosis/configs/"
cp "$ROOT_DIR/fault-recovery/configs/recovery_plan_mapping_template.json" "$STAGING_DIR/fault-recovery/configs/"
cp "$ROOT_DIR/health-monitor/pkg/config/thresholds.json" "$STAGING_DIR/thresholds.json"
cp "$ROOT_DIR/docs/采样.md" "$STAGING_DIR/docs/sampling.md"
cp "$ROOT_DIR/scripts/run_board_fault_scenario.sh" "$STAGING_DIR/scripts/"
cp "$ROOT_DIR/scripts/board_programs.tsv" "$STAGING_DIR/programs.tsv"
for document in BOARD_EXECUTABLES BOARD_FAULT_TEST BOARD_PLAN_ONLY REPAIR_MICROSERVICE_TEST EXECUTABLE_CLEANUP; do
  cp "$ROOT_DIR/docs/$document.md" "$STAGING_DIR/"
done
cp "$BUILD_DIR/board_overlay/adaptation.json" "$STAGING_DIR/board-adaptation.json"

# A separate configuration allows the three repair test programs to run directly
# on the board without ECSM. It never points at production control services.
python3 - "$ROOT_DIR" "$STAGING_DIR" <<'PY'
import hashlib
import json
from pathlib import Path
import sys

repo, stage = map(Path, sys.argv[1:])
template = repo / 'fault-recovery/test_container/fault_repair_microservice/rootfs/etc/repair-services.json'
cfg = json.loads(template.read_text())
cfg['listen'] = '127.0.0.1:4552'
cfg['journal_path'] = './repair-test/dispatch.jsonl'
for service in cfg['services'].values():
    service.update(enabled=True, address='127.0.0.1:4553', method='SET',
                   connect_timeout_ms=500, request_timeout_ms=500)
(stage / 'repair-test/repair-services.json').write_text(json.dumps(cfg, indent=2) + '\n')
checksums = []
for line in (stage / 'programs.tsv').read_text().splitlines():
    if not line or line.startswith('#'):
        continue
    name = line.split('\t')[0]
    checksums.append(f'{hashlib.sha256((stage / name).read_bytes()).hexdigest()}  {name}\n')
(stage / 'SHA256SUMS').write_text(''.join(checksums))
PY
chmod +x "$STAGING_DIR/scripts/run_board_fault_scenario.sh"
mkdir -p "$BUNDLE_DIR"
cp -R "$STAGING_DIR/." "$BUNDLE_DIR/"
echo "[done] 12 SylixOS/ARM64 programs: $BUNDLE_DIR"
echo "[guide] $BUNDLE_DIR/BOARD_EXECUTABLES.md"
echo "[hint] copy the directory to /apps/fault_tolerance; configuration templates are refreshed on rebuild"
