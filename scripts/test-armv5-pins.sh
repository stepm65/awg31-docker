#!/usr/bin/env bash
# Dockerfile.armv5 собирает те же версии Go и amneziawg, что и Dockerfile.
set -euo pipefail
cd "$(dirname "$0")/.."
pins() { grep -E '^ARG (GO_IMAGE|AWG_[A-Z_]+)=' "$1" | sort; }
diff <(pins Dockerfile) <(pins Dockerfile.armv5) || { echo "FAIL версии разошлись: обновите Dockerfile.armv5" >&2; exit 1; }
echo "OK   версии совпадают"
