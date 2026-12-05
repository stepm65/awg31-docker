#!/usr/bin/env bash
# Сверяет размеры dist/awg31-<версия>-<платформа>.tar с бюджетом scripts/size-budget.txt.
#   usage: scripts/check-size-budget.sh [каталог-с-tar] [файл-бюджета]
# Код выхода 1, если какой-то архив больше бюджета или архива для платформы из бюджета нет.
# В CI таблица дополнительно пишется в сводку задания ($GITHUB_STEP_SUMMARY).
set -euo pipefail
cd "$(dirname "$0")/.."
dist="${1:-dist}"
budget="${2:-scripts/size-budget.txt}"
VERSION="$(tr -d ' \n' < VERSION)"

[ -f "$budget" ] || { echo "нет файла бюджета: $budget" >&2; exit 1; }

fail=0
rows=""
while read -r plat max rest; do
    case "$plat" in ''|'#'*) continue ;; esac
    if ! [[ "$max" =~ ^[0-9]+$ ]] || [ -n "${rest:-}" ]; then
        echo "бюджет: неверная строка «$plat $max ${rest:-}»" >&2; exit 1
    fi
    f="$dist/awg31-${VERSION}-${plat}.tar"
    if [ ! -f "$f" ]; then
        echo "нет архива $f для платформы из бюджета" >&2
        rows+="| $plat | нет архива | $max | ОШИБКА |"$'\n'
        fail=1; continue
    fi
    size="$(stat -c %s "$f")"
    left=$(( max - size ))
    if [ "$size" -gt "$max" ]; then
        status="ПРЕВЫШЕН на $(( size - max )) Б"; fail=1
    else
        status="ок, запас $left Б"
    fi
    printf '%-14s %10d из %10d  %s\n' "$plat" "$size" "$max" "$status"
    rows+="| $plat | $size | $max | $status |"$'\n'
done < "$budget"

if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
    {
        echo "### Размер архивов для MikroTik (${VERSION})"
        echo
        echo "| Платформа | Размер, Б | Бюджет, Б | Итог |"
        echo "|---|---|---|---|"
        printf '%s' "$rows"
    } >> "$GITHUB_STEP_SUMMARY"
fi

if [ "$fail" -ne 0 ]; then
    echo "Размер вышел за бюджет. Если рост намеренный, поднимите значение в $budget отдельным коммитом." >&2
    exit 1
fi
