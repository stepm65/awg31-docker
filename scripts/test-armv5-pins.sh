#!/usr/bin/env bash
# Dockerfile.armv5 собирает те же версии Go и amneziawg, что и Dockerfile.
set -euo pipefail
cd "$(dirname "$0")/.."
pins() { grep -E '^ARG (GO_IMAGE|AWG_[A-Z_]+)=' "$1" | sort; }
diff <(pins Dockerfile) <(pins Dockerfile.armv5) || { echo "FAIL версии разошлись: обновите Dockerfile.armv5" >&2; exit 1; }
echo "OK   версии совпадают"
# базовые образы закреплены, у Go записана полная версия: по ней govulncheck в CI знает, что проверять
for f in Dockerfile Dockerfile.armv5; do
  if grep -E '^ARG [A-Z_]+_IMAGE=' "$f" | grep -vE '@sha256:[0-9a-f]{64}$'; then echo "FAIL $f: образ не закреплён (scripts/pin-base-images.sh)" >&2; exit 1; fi
done
grep -qE '^ARG GO_IMAGE=golang:[0-9]+\.[0-9]+\.[0-9]+-' Dockerfile || { echo "FAIL в GO_IMAGE нужна полная версия Go" >&2; exit 1; }
echo "OK   базовые образы закреплены"
