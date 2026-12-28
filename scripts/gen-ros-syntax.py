#!/usr/bin/env python3
"""Собирает routeros/syntax.rsc: проверку, понимает ли RouterOS каждую команду наших скриптов.

RouterOS останавливается на первой незнакомой записи, а узнать об этом можно только на роутере. Здесь
каждая строка скриптов отдаётся :parse отдельно: он разбирает текст и НЕ выполняет его. На выходе
номера непонятых команд и число проверенных.
    scripts/gen-ros-syntax.py [файл]     — записать (по умолчанию dist/ros-syntax.rsc)
    scripts/gen-ros-syntax.py --show N   — какая команда под номером N
"""
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
FILES = ("install", "install-container", "router-setup", "uninstall", "check")
# варианты записи, про которые нужно узнать, принимает ли их RouterOS
PROBES = [
    '/interface/veth/set [find name="x"] gateway6=""',
    '/interface/veth/set [find name="x"] gateway6=::',
    '/interface/veth/set [find name="x"] !gateway6',
    '/interface/veth/unset [find name="x"] gateway6',
    '/interface/veth/set [find name="x"] no-such-field=1',
]


def balance(s):
    """Стек незакрытых скобок строки и сколько закрывающих лишние (кавычки учитываются)."""
    st, extra, q, i = [], 0, False, 0
    while i < len(s):
        c = s[i]
        if c == "\\":
            i += 2
            continue
        if c == '"':
            q = not q
        elif not q and c in "{[(":
            st.append(c)
        elif not q and c in "}])":
            if st:
                st.pop()
            else:
                extra += 1
        i += 1
    return st, extra


def snippets():
    seen, out = set(), []
    for name in FILES:
        text = (ROOT / "routeros" / f"{name}.rsc").read_text(encoding="utf-8")
        text = re.sub(r"\\\n\s*", "", text)
        for no, raw in enumerate(text.split("\n"), 1):
            s = raw.strip()
            if not s or s.startswith("#"):
                continue
            m = re.match(r"^\}+\s*(else=|on-error=|do=|;)?", s)
            if m:  # продолжение предыдущей команды: дописываем ей начало
                rest = s[m.end() - len(m.group(1) or "") :].strip()
                head = {"else=": ":if (true) do={} ", "on-error=": ":do {} ", "do=": ":foreach zz in={1} "}.get(m.group(1), "")
                s = head + rest if m.group(1) in ("else=", "on-error=", "do=") else ""
            st, extra = balance(s)
            if not s or extra:
                continue
            s += "".join({"{": "}", "[": "]", "(": ")"}[c] for c in reversed(st))
            if s in ("{}", "") or s in seen:
                continue
            seen.add(s)
            out.append((f"{name}.rsc:{no}", s))
    return [("проба", p) for p in PROBES] + out


def quote(s):
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"').replace("$", "\\$").replace("?", "\\?") + '"'


def main():
    items = snippets()
    if len(sys.argv) > 2 and sys.argv[1] == "--show":
        for n in map(int, sys.argv[2:]):
            print(n, *items[n - 1])
        return
    out = [
        "# Собрано scripts/gen-ros-syntax.py. Только разбирает команды (:parse) и ничего не выполняет.",
        ":global awgBad 0",
        ':global awgT do={ :global awgBad; :do { :local f [:parse $2] } on-error={ :set awgBad ($awgBad + 1); :put ("BAD " . $1) } }',
        ':put ("syntax test, RouterOS " . [/system/resource/get version])',
    ]
    for n, (_, s) in enumerate(items, 1):
        if n % 50 == 1:  # блоками: переменные, объявленные раньше, в новой команде импорта не видны
            out += ["}"] * (n > 1) + ["{", ":global awgT"]
        names = sorted(set(re.findall(r"\$([A-Za-z][A-Za-z0-9]*)", s)) | set(re.findall(r":set ([A-Za-z][A-Za-z0-9]*)", s)))
        names = [x for x in names if not re.search(rf":(local|global) {x}\b", s)]
        out.append(f"$awgT {n} {quote(''.join(f':local {x}; ' for x in names) + s)}")
    out += ["}", "{", ":global awgBad", f':put ("tested {len(items)}, bad " . $awgBad)', "}", '/system/script/environment/remove [find where name="awgBad" or name="awgT"]', ""]
    path = Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT / "dist" / "ros-syntax.rsc"
    path.parent.mkdir(exist_ok=True)
    path.write_text("\n".join(out), encoding="utf-8")
    print(path, len(items), "команд,", path.stat().st_size, "байт")


main()
