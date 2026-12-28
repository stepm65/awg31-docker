#!/usr/bin/env python3
"""Собирает routeros/syntax.rsc: проверку, понимает ли RouterOS каждую команду наших скриптов.

RouterOS останавливается на первой незнакомой записи, а узнать об этом можно только на роутере. Здесь
каждая строка скриптов отдаётся :parse отдельно: он разбирает текст и НЕ выполняет его. На выходе
номера непонятых команд и число проверенных.
    scripts/gen-ros-syntax.py [папка]    — записать (по умолчанию dist/)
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
    # кавычки внутри строки: аргументом функции и в :put
    ':local f do={}; $f 1 "a=\\"x\\" b"',
    ':local f do={}; $f "a=\\"x\\" b"',
    ':local f do={}; $f 1 "a x b"',
    ':put "[find name=\\"x\\"] b"',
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


LOADER = """# Only parses the commands of our scripts, line by line, and runs none of them
{
:local bad 0
:local num 0
:put ("syntax test, RouterOS " . [/system/resource/get version])
:for part from=1 to=@PARTS@ do={
  :local res [/tool/fetch url=("@BASE@/ros-syntax-" . $part . ".txt") output=user as-value]
  :local txt ($res->"data")
  :local pos [:find $txt "\\n"]
  :while ([:typeof $pos] = "num") do={
    :local cmd [:pick $txt 0 $pos]
    :set txt [:pick $txt ($pos + 1) [:len $txt]]
    :set num ($num + 1)
    :do { :local parsed [:parse $cmd] } on-error={ :set bad ($bad + 1); :put ("BAD " . $num) }
    :set pos [:find $txt "\\n"]
  }
  :put ("part " . $part . " of @PARTS@")
}
:put ("tested " . $num . " of @TOTAL@, bad " . $bad)
}
"""
BASE = "https://raw.githubusercontent.com/stepm65/awg31-docker/ros-syntax-test"


def main():
    items = snippets()
    if len(sys.argv) > 2 and sys.argv[1] == "--show":
        for n in map(int, sys.argv[2:]):
            print(n, *items[n - 1])
        return
    # части до 30 КБ: ответ /tool/fetch в переменную ограничен 64 КБ
    parts = [""]
    for _, s in items:
        names = sorted(set(re.findall(r"\$([A-Za-z][A-Za-z0-9]*)", s)) | set(re.findall(r":set ([A-Za-z][A-Za-z0-9]*)", s)))
        line = "".join(f":local {x}; " for x in names if not re.search(rf":(local|global) {x}\b", s)) + s + "\n"
        if len((parts[-1] + line).encode()) > 30000:
            parts.append("")
        parts[-1] += line
    out = Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT / "dist"
    out.mkdir(exist_ok=True)
    for n, p in enumerate(parts, 1):
        (out / f"ros-syntax-{n}.txt").write_text(p, encoding="utf-8")
    text = LOADER.replace("@PARTS@", str(len(parts))).replace("@BASE@", BASE).replace("@TOTAL@", str(len(items)))
    (out / "ros-syntax.rsc").write_text(text, encoding="utf-8")
    print(out, len(items), "команд,", len(parts), "частей")


main()
