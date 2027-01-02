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
# дата пакетов объявлена перед их установкой и передаётся каждой сборке, которая берёт слои из кэша
for f in Dockerfile Dockerfile.armv5; do
  awk '/^FROM .* AS rootfs/{r=1} r&&/^ARG PACKAGES_DATE=/{d=NR} r&&/(--initdb|openresolv tini)/{exit !(d&&d<NR)}' "$f" || { echo "FAIL $f: нет PACKAGES_DATE перед установкой пакетов" >&2; exit 1; }
done
ci=.github/workflows/ci.yml
[ "$(grep -c 'PACKAGES_DATE=\(\${{\|"\$PACKAGES_DATE"\)' "$ci")" = "$(grep -c 'cache-from' "$ci")" ] || { echo "FAIL $ci: не каждой сборке с кэшем передана PACKAGES_DATE" >&2; exit 1; }
echo "OK   пакеты образа не берутся из старого кэша"
