#!/usr/bin/env bash
# Проверка scripts/pin-base-images.sh с подставным docker: закрепление, повторный запуск,
# проверка при совпадении и расхождении, ответ без дайджеста.
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
mkdir "$t/bin"
cat > "$t/bin/docker" <<'DOCKER'
#!/bin/sh
# docker buildx imagetools inspect <образ>
case "$4" in
  golang:*) h=$GO_HASH ;;
  alpine:*) h=$ALPINE_HASH ;;
esac
[ -n "${h:-}" ] && printf 'Name:      %s\nMediaType: application/vnd.oci.image.index.v1+json\nDigest:    sha256:%s\n' "$4" "$h"
exit 0
DOCKER
chmod +x "$t/bin/docker"
export PATH="$t/bin:$PATH"
a=$(printf 'a%.0s' $(seq 64)); b=$(printf 'b%.0s' $(seq 64)); c=$(printf 'c%.0s' $(seq 64))
fail=0
ok() { printf 'ok   %s\n' "$1"; }
bad() { printf 'FAIL %s\n' "$1"; fail=1; }
run() { DOCKERFILE="$t/Dockerfile" "$here/scripts/pin-base-images.sh" "$@"; }
printf 'ARG GO_IMAGE=golang:1.25-alpine3.21\nARG ALPINE_IMAGE=alpine:3.21\nFROM ${GO_IMAGE}\n' > "$t/Dockerfile"

GO_HASH=$a ALPINE_HASH=$b run >/dev/null && grep -qx "ARG GO_IMAGE=golang:1.25-alpine3.21@sha256:$a" "$t/Dockerfile" \
    && grep -qx "ARG ALPINE_IMAGE=alpine:3.21@sha256:$b" "$t/Dockerfile" && ok "закрепление" || bad "закрепление"
grep -qx 'FROM ${GO_IMAGE}' "$t/Dockerfile" && ok "остальные строки не тронуты" || bad "остальные строки не тронуты"
GO_HASH=$a ALPINE_HASH=$b run >/dev/null && grep -c '@sha256:' "$t/Dockerfile" | grep -qx 2 && ok "повторный запуск не дублирует @sha256" || bad "повторный запуск"
GO_HASH=$a ALPINE_HASH=$b run --check >/dev/null && ok "check: совпадает" || bad "check: совпадает"
set +e; GO_HASH=$c ALPINE_HASH=$b run --check >/dev/null; r=$?; set -e
[ "$r" = 1 ] && ok "check: дайджест изменился" || bad "check: дайджест изменился (код $r)"
printf 'ARG GO_IMAGE=golang:1.25-alpine3.21\nARG ALPINE_IMAGE=alpine:3.21\n' > "$t/Dockerfile"
set +e; GO_HASH=$a ALPINE_HASH=$b run --check >/dev/null; r=$?; set -e
[ "$r" = 1 ] && ok "check: не закреплено" || bad "check: не закреплено (код $r)"
set +e; GO_HASH=$a ALPINE_HASH= run >/dev/null 2>&1; r=$?; set -e
[ "$r" = 2 ] && ok "ответ без дайджеста — ошибка" || bad "ответ без дайджеста (код $r)"
grep -q '@sha256' "$t/Dockerfile" && bad "при ошибке Dockerfile не меняется" || ok "при ошибке Dockerfile не меняется"
exit $fail
