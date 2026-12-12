#!/usr/bin/env bash
# Закрепляет базовые образы Dockerfile по дайджесту (индекс мультиплатформенного образа).
#   scripts/pin-base-images.sh          — узнать дайджесты под текущими тегами и записать в Dockerfile
#   scripts/pin-base-images.sh --check  — проверить, что закреплённые дайджесты ещё совпадают с тегами
# Нужен docker с buildx и доступом к реестру (Docker Hub). Теги в строках ARG остаются на виду:
# «ARG GO_IMAGE=golang:1.27-alpine3.25@sha256:…». Чтобы обновить базовый образ, уберите
# «@sha256:…» (или поменяйте тег) и запустите скрипт снова.
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
file="${DOCKERFILE:-$here/Dockerfile}"
mode=pin
[ "${1:-}" = "--check" ] && mode=check

digest_of() { # digest_of <образ с тегом>
    docker buildx imagetools inspect "$1" | awk '/^Digest:/ {print $2; exit}'
}

rc=0
out=""
for var in GO_IMAGE ALPINE_IMAGE; do
    line=$(grep -E "^ARG $var=" "$file" || true)
    [ -n "$line" ] || { echo "в $file нет строки ARG $var=" >&2; exit 2; }
    ref=${line#ARG $var=}
    tag=${ref%%@*}
    pinned=""
    case "$ref" in *@sha256:*) pinned=${ref#*@} ;; esac
    now=$(digest_of "$tag")
    case "$now" in sha256:????????????????????????????????????????????????????????????????) ;; *) echo "не удалось узнать дайджест $tag" >&2; exit 2 ;; esac
    if [ "$mode" = check ]; then
        if [ -z "$pinned" ]; then echo "не закреплён: $var ($tag), сейчас $now"; rc=1
        elif [ "$pinned" != "$now" ]; then echo "изменился: $var ($tag): закреплён $pinned, сейчас $now"; rc=1
        else echo "ok   $var $tag@$now"; fi
        continue
    fi
    out="$out$var $tag@$now
"
done
[ "$mode" = check ] && exit $rc
# файл меняется только когда дайджесты узнаны для обоих образов
printf '%s' "$out" | while read -r var ref; do
    sed -i "s|^ARG $var=.*|ARG $var=$ref|" "$file"
    echo "$var -> $ref"
done
