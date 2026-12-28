#!/usr/bin/env python3
"""Собирает routeros/syntax.rsc: проверку, понимает ли RouterOS каждую команду наших скриптов.

RouterOS останавливается на первой незнакомой записи, а узнать об этом можно только на роутере. Здесь
каждая строка скриптов отдаётся :parse отдельно, завёрнутая в :if (false). На выходе
номера непонятых команд и число проверенных.
    scripts/gen-ros-syntax.py [папка]    — записать (по умолчанию dist/)
    scripts/gen-ros-syntax.py --show N   — какая команда под номером N
"""
import os
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
FILES = ("install", "install-container", "router-setup", "uninstall", "check")
# варианты записи, про которые нужно узнать, принимает ли их RouterOS
PROBES = [
    # первые две — калибровка: заведомо верная и заведомо неверная
    ':put "x"',
    ":put (1 + ",
    '/interface/veth/set [find name="x"] gateway6=""',
    '/interface/veth/set [find name="x"] gateway6=::',
    '/interface/veth/set [find name="x"] !gateway6',
    '/interface/veth/unset [find name="x"] gateway6',
    '/no/such/menu/print',
    '/interface/veth/set [find name="x"] no-such-field=1',
    '/ip/firewall/mangle/set [find comment="x"] !in-interface-list',
    '/ip/firewall/mangle/set [find comment="x"] in-interface-list=""',
    '/ip/firewall/mangle/unset [find comment="x"] in-interface-list',
    '/import x.rsc verbose=yes dry-run',
    # кавычки внутри строки: аргументом функции и в :put
    ':local f do={}; $f 1 "a=\\"x\\" b"',
    ':local f do={}; $f "a=\\"x\\" b"',
    ':local f do={}; $f 1 "a x b"',
    ':local f do={}; $f 1 "a \\"x\\" b"',
    ':local f do={}; $f 1 ("a=\\"x\\" b")',
    ':local f do={}; $f 1 "a=x b"',
    ':local f do={}; :put [$f 1 "a=\\"x\\" b"]',
    ':put "[find name=\\"x\\"] b"',
]

STR = r'"(?:[^"\\]|\\.)*"'
PART = STR.join(("(?:", r"|\$\w+|\(\$\w+->\"\w+\"\))")).replace('\\"', '"')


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
            # скрипты в строках (on-event, up-script, :parse): их RouterOS разберёт только при запуске
            for m in re.finditer(rf"{STR}(?:\s*\.\s*{PART})*", s):
                q = "".join(re.sub(r"\\(.)", r"\1", re.sub(r"\\[rn]", " ", x[1:-1])) if x[0] == '"' else "x" for x in re.findall(PART, m[0])).strip()
                if re.match(r"(/(ip|ipv6|tool|interface|system|container|routing|file|log)/|:(local|global|if|do|put|delay|foreach|return) )[^ ]", q) and q not in seen:
                    st, extra = balance(q)
                    if not st and not extra:
                        seen.add(q)
                        out.append((f"{name}.rsc:{no} (строка)", q))
    return [("проба", p) for p in PROBES] + out


def arguments():
    """Команды с их параметрами: {"interface,veth,set": {"address", ...}}. Неверное имя параметра
    RouterOS при разборе не замечает, оно всплывает только при выполнении."""
    out = {}
    for _, s in snippets()[len(PROBES):]:
        for m in re.finditer(r"/([a-z0-9]+(?:[/-][a-z0-9-]+)*)(?= )", s):
            if m.start() and s[m.start() - 1] not in " [{(;\t":
                continue
            args, depth, q, i, word = set(), 0, False, m.end(), ""
            while i < len(s):
                c = s[i]
                if c == "\\":
                    i += 2
                    continue
                if c == '"':
                    q = not q
                elif not q:
                    if c in "[({":
                        depth += 1
                    elif c in "])}":
                        depth -= 1
                        if depth < 0:
                            break
                    elif c == ";" and not depth:
                        break
                    elif not depth and c == "=" and re.fullmatch(r"[a-z][a-z0-9.-]*", word):
                        args.add(word)
                    if not depth:
                        if word == "where" and c == " ":
                            break
                        word = "" if c == " " else word + c
                i += 1
            if args and not m[1].endswith("/find"):
                out.setdefault(m[1].replace("/", ","), set()).update(args)
    return out


# Каждая команда завёрнута в :if (false), поэтому не выполнится при любом исходе. Два способа узнать об
# ошибке: A — чем :parse ответил, B — чем кончился запуск разобранного. Годность способа решают первые
# две команды списка: верную он должен принять, неверную отвергнуть.
LOADER = """# Parses the commands of our scripts one by one; every command sits inside :if (false) and never runs
{
:local bad 0
:local num 0
:local useA true
:local useB true
:put ("syntax test 3, RouterOS " . [/system/resource/get version])
:for part from=1 to=@PARTS@ do={
  :local res [/tool/fetch url=("@BASE@/ros-syntax-" . $part . ".txt") output=user as-value]
  :local txt ($res->"data")
  :local pos [:find $txt "\\n"]
  :while ([:typeof $pos] = "num") do={
    :local cmd (":if (false) do={ " . [:pick $txt 0 $pos] . " }")
    :set txt [:pick $txt ($pos + 1) [:len $txt]]
    :set num ($num + 1)
    :local kind "error"
    :local note ""
    :local badA true
    :local badB true
    :do {
      :local parsed [:parse $cmd]
      :set kind [:typeof $parsed]
      :if ($kind = "code") do={ :set badA false }
      :do { :set note [:pick [:tostr $parsed] 0 60] } on-error={}
      :foreach sign in={"syntax error"; "expected "; "bad command"} do={ :if ([:typeof [:find $note $sign]] = "num") do={ :set badA true } }
      $parsed
      :set badB false
    } on-error={}
    :if ($num = 1) do={ :if ($badA) do={ :set useA false }; :if ($badB) do={ :set useB false } }
    :if ($num = 2) do={ :if (!$badA) do={ :set useA false }; :if (!$badB) do={ :set useB false } }
    :if ($num <= @PROBES@) do={ :put ("probe " . $num . " A=" . $badA . " B=" . $badB . " " . $kind . " " . $note) }
    :if (($useA && $badA) || ($useB && $badB)) do={ :set bad ($bad + 1); :put ("BAD " . $num) }
    :set pos [:find $txt "\\n"]
  }
}
/tool/fetch url="@BASE@/ros-probe.rsc" dst-path=ros-probe.rsc
:local res2 [/tool/fetch url="@BASE@/ros-args.txt" output=user as-value]
:local rest ($res2->"data")
:local cut [:find $rest "\\n"]
:local nargs 0
:local miss 0
:while ([:typeof $cut] = "num") do={
  :local line [:pick $rest 0 $cut]
  :set rest [:pick $rest ($cut + 1) [:len $rest]]
  :local gap [:find $line " "]
  :local where [:pick $line 0 $gap]
  :local names ","
  :do {
    :foreach item in=[/console/inspect request=child path=[:toarray $where] as-value] do={ :set names ($names . ($item->"name") . ",") }
  } on-error={ :put ("NO INSPECT " . $where) }
  :foreach arg in=[:toarray [:pick $line ($gap + 1) [:len $line]]] do={
    :set nargs ($nargs + 1)
    :if ([:typeof [:find $names ("," . $arg . ",")]] != "num") do={ :set miss ($miss + 1); :put ("NO ARG " . $where . " " . $arg) }
  }
  :if ($where = "interface,veth,set") do={ :put ("veth: " . $names) }
  :set cut [:find $rest "\\n"]
}
:put ("arguments " . $nargs . ", missing " . $miss . " (1 is a planted one)")
:put ("tested " . $num . " of @TOTAL@, bad " . $bad . ", method A " . $useA . ", method B " . $useB)
}
"""
# адрес с хешем коммита: по имени ветки GitHub до пяти минут отдаёт старые файлы
BASE = "https://raw.githubusercontent.com/stepm65/awg31-docker/" + os.environ.get("REF", "ros-syntax-test")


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
    text = LOADER.replace("@PARTS@", str(len(parts))).replace("@BASE@", BASE).replace("@TOTAL@", str(len(items))).replace("@PROBES@", str(len(PROBES)))
    (out / "ros-syntax.rsc").write_text(text, encoding="utf-8")
    args = arguments()
    args.setdefault("interface,veth,set", set()).add("no-such-field")
    (out / "ros-args.txt").write_text("".join(f"{k} {','.join(sorted(v))}\n" for k, v in sorted(args.items())), encoding="utf-8")
    # те же пробы для штатной проверки: /import ros-probe.rsc verbose=yes dry-run
    (out / "ros-probe.rsc").write_text("".join(f":if (false) do={{ {p} }}\n" for p in PROBES), encoding="utf-8")
    print(out, len(items), "команд,", len(parts), "частей")


main()
