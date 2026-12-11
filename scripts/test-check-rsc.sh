#!/usr/bin/env bash
# Самопроверка scripts/check-rsc.py: на настоящих скриптах он молчит, а на испорченных копиях — нет.
set -u
cd "$(dirname "$0")/.."
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
fail=0
ok()  { echo "OK   $1"; }
bad() { echo "FAIL $1"; fail=1; }

python3 scripts/check-rsc.py >/dev/null && ok "настоящие скрипты проходят" || bad "настоящие скрипты не проходят"

mutate() { # имя файл-источник шаблон замена
    local name=$1 src=$2 from=$3 to=$4 out="$t/$(basename "$2")"
    python3 - "$src" "$out" "$from" "$to" <<'PY'
import sys
src, out, a, b = sys.argv[1:5]
s = open(src, encoding="utf-8").read()
assert a in s, "в файле нет " + a
open(out, "w", encoding="utf-8").write(s.replace(a, b, 1))
PY
    if python3 scripts/check-rsc.py "$out" >/dev/null 2>&1; then bad "$name: порча не замечена"; else ok "$name: порча замечена"; fi
}

I=routeros/install-container.rsc
mutate "лишняя закрывающая скобка"   $I ':put "==="' '}:put "==="'
mutate "не закрыта открывающая"      $I ':local disk "auto"' ':local disk ("auto"'
mutate "строка не закрыта"           $I ':local source "registry"' ':local source "registry'
mutate "опечатка в имени переменной" $I '[$fetchFile $relurl $tarpath]' '[$fetchFile $relUrl $tarpath]'
mutate "кириллица в сообщении"       $I ':put "==="' ':put "=== готово"'
mutate "версия образа не та"         $I 'awg31-docker:0.9.9' 'awg31-docker:0.9.8'
mutate "версия в :local ver"         $I ':local ver "0.9.9"' ':local ver "0.9.8"'
mutate "версия в адресе скрипта"     $I 'awg31-docker/v0.9.9/routeros' 'awg31-docker/v0.9.8/routeros'
mutate "чужая скобка"                routeros/router-setup.rsc ':if ([:len $ip6] > 0) do={ :set v6txt $ip6 }' ':if ([:len $ip6] > 0) do={ :set v6txt $ip6 )'

[ "$fail" = 0 ] && echo "все проверки пройдены" || { echo "есть ошибки"; exit 1; }
