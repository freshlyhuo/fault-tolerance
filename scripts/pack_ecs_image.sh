#!/bin/sh
set -eu

if [ "$#" -ne 3 ]; then
  echo "usage: $0 BUNDLE IMAGE_NAME:TAG OUTPUT.tar" >&2
  exit 2
fi
ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
ECSC_BIN="${ECSC_BIN:-ecsc}"
if ! command -v "$ECSC_BIN" >/dev/null 2>&1; then
  echo "ECSC is required; install it with: npm install -g ecsc" >&2
  exit 1
fi
BUNDLE_DIR=$(CDPATH= cd -- "$1" && pwd)
IMAGE_TAG="$2"
OUTPUT_FILE="$3"
case "$OUTPUT_FILE" in
  *.tar) ;;
  *) echo "ECSC image output must end in .tar" >&2; exit 2 ;;
esac
mkdir -p "$(dirname -- "$OUTPUT_FILE")"
OUTPUT_DIR=$(CDPATH= cd -- "$(dirname -- "$OUTPUT_FILE")" && pwd)
OUTPUT_NAME=$(basename -- "$OUTPUT_FILE")

# Match the standard rootfs skeleton from ecsc create, including mount points.
for directory in apps bin boot dev etc home lib proc qt root sbin tmp usr var; do
  mkdir -p "$BUNDLE_DIR/rootfs/$directory"
done
if [ -f "$BUNDLE_DIR/board-adaptation.json" ]; then
  cp "$BUNDLE_DIR/board-adaptation.json" "$BUNDLE_DIR/rootfs/etc/board-adaptation.json"
fi

# ecsc 0.2.4 accepts a filename rather than an absolute output path and can
# report packing errors with status 0. Pack in a fresh directory and verify
# the image before replacing the output, so stale output cannot mask failure.
PACK_DIR=$(mktemp -d "$OUTPUT_DIR/.ecsc-pack.XXXXXX")
cd "$PACK_DIR"
"$ECSC_BIN" pack "$BUNDLE_DIR" -t "$IMAGE_TAG" "$OUTPUT_NAME"
python3 "$ROOT_DIR/scripts/verify_ecs_image.py" "$PACK_DIR/$OUTPUT_NAME" \
  --bundle "$BUNDLE_DIR" --tag "$IMAGE_TAG"
mv "$PACK_DIR/$OUTPUT_NAME" "$OUTPUT_DIR/$OUTPUT_NAME"
cd "$OUTPUT_DIR"
rmdir "$PACK_DIR"
echo "[image] $OUTPUT_DIR/$OUTPUT_NAME"
