#!/usr/bin/env python3
"""Статическая проверка скриптов RouterOS (routeros/*.rsc).

Быстрая проверка без роутера; настоящий RouterOS разбирает скрипты в scripts/test-on-chr.sh:
  * баланс {} [] () и закрытые строки (без этого RouterOS отвечает «syntax error» на весь файл);
  * переменные: каждая $имя должна где-то объявляться (:local, :global, :foreach, параметр
    функции $1/$2) — опечатка в имени иначе молча даёт пустое значение;
  * кириллицы нет в строках, которые попадают на экран или в комментарии объектов роутера
    (терминалы RouterOS часто её не показывают); комментарии скрипта (# ...) могут быть русскими;
  * версия в install-container.rsc совпадает с файлом VERSION;
  * нет записей, которых RouterOS не разбирает (проверено на 7.25.3): «!свойство» у veth и
    кавычки \\" внутри строки-аргумента своей функции ($f "a \\"b\\""); нет поиска по
    disabled=yes/no: он всегда пуст;
  * предпроверки install-container.rsc стоят до первого изменения на роутере.

usage: scripts/check-rsc.py [файл.rsc ...]   (без аргументов — все routeros/*.rsc)
"""
import glob
import os
import re
import sys

root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def code_lines(text):
    """Строки без комментариев-на-всю-строку; пустые остаются, чтобы номера строк совпадали."""
    out = []
    for line in text.split("\n"):
        out.append("" if line.lstrip().startswith("#") else line)
    return out


def scan(text, name):
    """Возвращает (ошибки, список строковых литералов с номерами строк)."""
    errs = []
    strings = []
    stack = []
    pairs = {"}": "{", "]": "[", ")": "("}
    lines = code_lines(text)
    in_str = False
    str_start = (0, 0)
    buf = []
    for ln, line in enumerate(lines, 1):
        i = 0
        while i < len(line):
            c = line[i]
            if in_str:
                if c == "\\":
                    buf.append(line[i : i + 2])
                    i += 2
                    continue
                if c == '"':
                    in_str = False
                    strings.append((str_start[0], "".join(buf)))
                    buf = []
                else:
                    buf.append(c)
            else:
                if c == '"':
                    in_str = True
                    str_start = (ln, i)
                elif c in "{[(":
                    stack.append((c, ln))
                elif c in "}])":
                    if not stack or stack[-1][0] != pairs[c]:
                        errs.append(f"{name}:{ln}: лишняя или не та закрывающая скобка '{c}'")
                    else:
                        stack.pop()
            i += 1
        if in_str:
            buf.append("\n")  # строка продолжается на следующей строке (допустимо в RouterOS)
    if in_str:
        errs.append(f"{name}:{str_start[0]}: строка не закрыта")
    for c, ln in stack:
        errs.append(f"{name}:{ln}: скобка '{c}' не закрыта")
    return errs, strings


def variables(text, name):
    errs = []
    code = "\n".join(code_lines(text))
    declared = set(re.findall(r":(?:local|global)\s+([A-Za-z_]\w*)", code))
    declared |= set(re.findall(r":foreach\s+([A-Za-z_]\w*)\s+in", code))
    for pair in re.findall(r":foreach\s+([A-Za-z_]\w*),([A-Za-z_]\w*)\s+in", code):
        declared |= set(pair)
    declared |= set(re.findall(r":for\s+([A-Za-z_]\w*)\s+from", code))
    for ln, line in enumerate(code.split("\n"), 1):
        for m in re.finditer(r"\$([A-Za-z_]\w*|\d)", line):
            v = m.group(1)
            if v.isdigit() or v in declared:
                continue
            errs.append(f"{name}:{ln}: переменная ${v} нигде не объявлена")
    return errs


def syntax(text, name):
    """Записи, на которых RouterOS отвечает «syntax error» и не выполняет ничего из блока."""
    errs = []
    code = re.sub(r"\\\n\s*", "\x00", "\n".join(code_lines(text)))
    ln = 1
    for line in code.split("\n"):
        bare = re.sub(r'"(?:\\.|[^"\\])*"', lambda m: '"\\"' if '\\"' in m[0] else '""', line)
        if re.search(r"/interface/veth/(?:set|add)\b[^};]*\s![a-z]", bare):
            errs.append(f"{name}:{ln}: RouterOS не разбирает «!свойство» у veth")
        if re.search(r"/(?:find|print)\b[^\]]*\bdisabled=(?:yes|no|true|false)", line):
            errs.append(f"{name}:{ln}: по disabled=yes/no RouterOS ничего не находит, нужно disabled или !disabled")
        # вызов своей функции: $имя в начале команды или после [
        for m in re.finditer(r"(?:^|[;{\[])\s*\$[A-Za-z_]\w*(?=\s)([^;\]}]*)", bare):
            depth = 0
            for i, c in enumerate(m[1]):
                depth += {"(": 1, ")": -1}.get(c, 0)
                if depth == 0 and m[1].startswith('"\\"', i):
                    errs.append(f"{name}:{ln}: кавычки внутри строки-аргумента функции: возьмите строку в скобки")
                    break
        ln += 1 + line.count("\x00")
    return errs


def ascii_strings(strings, name):
    errs = []
    for ln, s in strings:
        if re.search(r"[^\x00-\x7f]", s):
            errs.append(f"{name}:{ln}: не-ASCII в строке (терминал RouterOS её может не показать): {s[:60]!r}")
    return errs


def version(text, name):
    errs = []
    want = open(os.path.join(root, "VERSION"), encoding="utf-8").read().strip()
    for ln, line in enumerate(text.split("\n"), 1):
        for m in re.finditer(r"(?<![\w.])v?(\d+\.\d+\.\d+)(?![\w.])", line):
            if m.group(1) != want:
                errs.append(f"{name}:{ln}: версия {m.group(1)}, а в VERSION {want}")
    if not re.search(r':local ver "%s"' % re.escape(want), text):
        errs.append(f'{name}: нет строки :local ver "{want}"')
    if name.endswith("install.rsc"):
        return errs
    if f"awg31-docker:{want}" not in text:
        errs.append(f"{name}: образ ghcr.io/stepm65/awg31-docker:{want} не найден")
    return errs


def prechecks(text, name):
    """Предпроверки обязаны стоять до первого изменения на роутере: они обещают «Nothing was changed»."""
    code = "\n".join(code_lines(text))
    change = re.search(r"/disk/add |/interface/veth/add |/ip/address/add |/container/(?:envs|mounts)/(?:add|remove) ", code)
    if not change:
        return [f"{name}: не найдено ни одного изменения (проверка устарела)"]
    late = [m for m in re.finditer(r"Nothing was changed", code) if m.start() > change.start()]
    errs = [f"{name}: предпроверка стоит после первого изменения" for _ in late]
    if len(re.findall(r"Nothing was changed", code)) < 7:
        errs.append(f"{name}: пропала предпроверка (версия, место на диске или подсеть)")
    return errs


def main(argv):
    files = argv or sorted(glob.glob(os.path.join(root, "routeros", "*.rsc")))
    fail = []
    for path in files:
        name = os.path.relpath(path, root) if path.startswith(root) else path
        text = open(path, encoding="utf-8").read()
        errs, strings = scan(text, name)
        errs += variables(text, name)
        errs += syntax(text, name)
        # на экран идёт всё, что в :put и в comment=; проверяем все литералы целиком: русский
        # текст в строках скриптов не нужен (комментарии # исключены выше)
        errs += ascii_strings(strings, name)
        if os.path.basename(path) in ("install.rsc", "plan.rsc"):
            if os.path.basename(path) == "install.rsc":
                errs += version(text, name)
            for ln, line in enumerate(code_lines(text), 1):
                # без пакета container этих команд нет, и RouterOS не разобрал бы весь файл
                if re.search(r"/container/|/interface/veth", re.sub(r'"(?:\\.|[^"\\])*"', '""', line)):
                    errs.append(f"{name}:{ln}: команда пакета container вне :parse")
        if os.path.basename(path) in ("check.rsc", "plan.rsc"):
            if os.path.basename(path) == "check.rsc":
                errs += version(text, name)
            code = "\n".join(code_lines(text))
            code = re.sub(r'"(?:\\.|[^"\\])*"', '""', code.replace('/system/script/environment/remove [find where name~"^AWG31"]', ""))
            errs += [f"{name}: проверка не должна ничего менять: {m}" for m in re.findall(r"/(?:add|set|remove|move|enable|disable|start|stop|update)\b[^\n]{0,40}", code)]
        if os.path.basename(path) == "install-container.rsc":
            errs += version(text, name)
            errs += prechecks(text, name)
        for e in errs:
            print("FAIL", e)
        if not errs:
            print("OK  ", name)
        fail += errs
    return 1 if fail else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
