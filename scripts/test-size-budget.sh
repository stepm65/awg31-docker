#!/usr/bin/env bash
# Проверка scripts/check-size-budget.sh на подставных файлах: укладывается, превышение,
# нет архива, битая строка бюджета, в бюджете задана только часть платформ.
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
V=$(tr -d ' \n' < "$here/VERSION")
fail=0
expect() { # expect <ожидаемый код> <название> <команда…>
    want="$1"; name="$2"; shift 2
    set +e; "$@" >/dev/null 2>&1; got=$?; set -e
    if [ "$got" = "$want" ]; then printf 'ok   %s\n' "$name"; else printf 'FAIL %s (код %s, ожидался %s)\n' "$name" "$got" "$want"; fail=1; fi
}
t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
mk() { head -c "$2" /dev/zero > "$t/awg31-$V-$1.tar"; }
for p in linux-arm64 linux-arm-v7 linux-amd64 linux-arm-v5; do mk "$p" 7000000; done
chk() { "$here/scripts/check-size-budget.sh" "$t" "$@"; }
# пределы берутся из настоящего файла бюджета: при его изменении самопроверку править не нужно
lim() { awk -v p="$1" '$1 == p { print $2 }' "$here/scripts/size-budget.txt"; }
A64=$(lim linux-arm64); A7=$(lim linux-arm-v7)
[ -n "$A64" ] && [ -n "$A7" ] || { echo "FAIL в size-budget.txt нет arm64 или arm-v7"; exit 1; }

expect 0 "в пределах бюджета" chk
mk linux-arm64 $((A64 + 1))
expect 1 "arm64 на байт больше бюджета" chk
mk linux-arm64 "$A64"
expect 0 "ровно по бюджету" chk
mk linux-arm-v7 $((A7 + 1))
expect 1 "arm-v7 больше бюджета" chk
mk linux-arm-v7 7000000
rm "$t/awg31-$V-linux-amd64.tar"
expect 1 "нет архива для платформы из бюджета" chk
mk linux-amd64 7000000
printf 'linux-arm64 abc\n' > "$t/bad.txt"
expect 1 "нечисловой бюджет" chk "$t/bad.txt"
printf '# только arm64\nlinux-arm64 %s\n' "$A64" > "$t/part.txt"
expect 0 "бюджет только на одну платформу" chk "$t/part.txt"
expect 1 "нет файла бюджета" chk "$t/nope.txt"
# значения в самом файле бюджета не должны расходиться с проверяемым форматом
expect 0 "реальный файл бюджета разбирается" "$here/scripts/check-size-budget.sh" "$t" "$here/scripts/size-budget.txt"
[ "$fail" = 0 ]
