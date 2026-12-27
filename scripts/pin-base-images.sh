#!/usr/bin/env bash
# Закрепляет базовые образы Dockerfile и Dockerfile.armv5 по дайджесту (индекс мультиплатформенного образа).
#   scripts/pin-base-images.sh          — узнать дайджесты под текущими тегами и записать в оба файла
#   scripts/pin-base-images.sh --check  — проверить, что закреплённые дайджесты ещё совпадают с тегами
# Нужен docker с buildx и доступом к реестру (Docker Hub). Теги в строках ARG остаются на виду:
# «ARG GO_IMAGE=golang:1.27.5-alpine3.25@sha256:…». Чтобы обновить базовый образ, поменяйте тег, если
# нужно, и запустите скрипт снова. Берутся все строки «ARG …_IMAGE=».
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
files="${DOCKERFILE:-$here/Dockerfile $here/Dockerfile.armv5}"
mode=pin
[ "${1:-}" = "--check" ] && mode=check

digest_of() { # digest_of <образ с тегом>
    docker buildx imagetools inspect "$1" | awk '/^Digest:/ {print $2; exit}'
}

rc=0
out=""
for file in $files; do
    vars=$(sed -n 's/^ARG \([A-Z_]*_IMAGE\)=.*/\1/p' "$file")
    [ -n "$vars" ] || { echo "в $file нет строк ARG …_IMAGE=" >&2; exit 2; }
    for var in $vars; do
        ref=$(sed -n "s/^ARG $var=//p" "$file")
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
        out="$out$file $var $tag@$now
"
    done
done
[ "$mode" = check ] && exit $rc
# файлы меняются, только когда узнаны все дайджесты
printf '%s' "$out" | while read -r file var ref; do
    sed -i "s|^ARG $var=.*|ARG $var=$ref|" "$file"
    echo "$(basename "$file"): $var -> $ref"
done
