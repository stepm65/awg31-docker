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
    rm -f "$out"
    python3 - "$src" "$out" "$from" "$to" <<'PY' || { bad "$name: портить нечего, проверка устарела"; return; }
import sys
src, out, a, b = sys.argv[1:5]
s = open(src, encoding="utf-8").read()
assert a in s, "в файле нет " + a
open(out, "w", encoding="utf-8").write(s.replace(a, b, 1))
PY
    if python3 scripts/check-rsc.py "$out" >/dev/null 2>&1; then bad "$name: порча не замечена"; else ok "$name: порча замечена"; fi
}

I=routeros/install-container.rsc
V=$(tr -d ' \n' < VERSION)
mutate "лишняя закрывающая скобка"   $I ':put "==="' '}:put "==="'
mutate "не закрыта открывающая"      $I ':local disk "auto"' ':local disk ("auto"'
mutate "строка не закрыта"           $I ':set dns "127.0.0.1"' ':set dns "127.0.0.1'
mutate "опечатка в имени переменной" $I '($rw < 10)' '($rv < 10)'
mutate "кириллица в сообщении"       $I ':put "==="' ':put "=== готово"'
mutate "версия образа не та"         $I "awg31-docker:$V" 'awg31-docker:0.9.16'
mutate "версия в :local ver"         $I ":local ver \"$V\"" ':local ver "0.9.16"'
mutate "версия в адресе скрипта"     $I "awg31-docker/v$V/routeros" 'awg31-docker/v0.9.16/routeros'
mutate "порог версии RouterOS"        $I '($rmin < 20)' '($rmim < 20)'
mutate "маска подсети veth"          $I '($aip & $amask)' '($aip & $amsk)'
mutate "место на диске"              $I ':if ($dfree < 36700160)' ':if ($dfre < 36700160)'
mutate "!свойство у veth"             $I 'address=$vaddr gateway=$rip gateway6=$rip6' 'address=$vaddr !gateway6'
mutate "кавычки в аргументе функции"  $I ':local tries 0' ':local tries [$cstate "a=\"b\""]'
mutate "поиск по disabled=no"         $I 'find where !disabled' 'find where disabled=no'
mutate "предпроверка пропала"        $I 'see /disk/print). Nothing was changed' 'see /disk/print)'
mutate "предпроверка опоздала"       $I '# --- 0. Проверки ---' '/ip/address/add address=192.0.2.1/32 interface=lo'
mutate "команда контейнера вне :parse" routeros/install.rsc ':local mode false' '/container/print'
mutate "чужая скобка"                routeros/router-setup.rsc ':if ([:len $ip6] > 0) do={ :set v6txt $ip6 }' ':if ([:len $ip6] > 0) do={ :set v6txt $ip6 )'
mutate "проверка меняет роутер"       routeros/check.rsc ':local fail 0' '/ip/route/add dst-address=192.0.2.0/24'
mutate "версия в проверке"           routeros/check.rsc ":local ver \"$V\"" ':local ver "0.9.16"'

[ "$fail" = 0 ] && echo "все проверки пройдены" || { echo "есть ошибки"; exit 1; }
