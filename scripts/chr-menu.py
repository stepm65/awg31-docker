#!/usr/bin/env python3
"""Меню install.rsc в терминале настоящего RouterOS: отвечает на вопросы по порядку и печатает экран.
usage: chr-menu.py <порт SSH> <пароль admin> <ответ> ...
Ответ HANGUP — связь пропала на этом вопросе. MENU_PRE — команды перед меню."""
import os
import pty
import re
import select
import subprocess
import sys
import time

port, password, answers = sys.argv[1], sys.argv[2], list(sys.argv[3:])
# адрес скриптов, которого нет: меню возьмёт файл, уже лежащий на роутере
cmds = [':global AWG31SRC "https://127.0.0.1/none/"'] + [x for x in [os.environ.get("MENU_PRE")] if x] + ["/import install.rsc"]
ESC = re.compile(r"\x1b\[[0-9;?]*[A-Za-z]")
master, slave = pty.openpty()
p = subprocess.Popen(["sshpass", "-p", password, "ssh", "-tt", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR",
                      "-o", "PubkeyAuthentication=no", "-p", port, "admin+ct200w@127.0.0.1"], stdin=slave, stdout=slave, stderr=slave)
buf, last, start = "", time.time(), time.time()


def enter(line):
    for c in line + "\r":
        os.write(master, c.encode())
        time.sleep(0.03)


while time.time() - start < 10 * int(os.environ.get("AWG31_WAIT", "60")):
    if select.select([master], [], [], 0.5)[0]:
        try:
            buf += os.read(master, 65536).decode(errors="replace")
        except OSError:
            break
        last = time.time()
        continue
    if time.time() - last < 1.5:
        continue
    tail = ESC.sub("", buf).rstrip("\r\n")[-90:]
    if "software license?" in tail:
        os.write(master, b"n")
    elif re.search(r"\] > *$", tail):
        if not cmds:
            break
        enter(cmds.pop(0))
    elif not cmds and answers and re.search(r"(: *|\n >) *$", tail):
        a = answers.pop(0)
        if a == "HANGUP":
            break
        enter(a)
    last = time.time()
p.kill()
print("\n".join(x for x in ESC.sub("", buf).replace("\r", "\n").split("\n") if x.strip()))
if answers or cmds:
    sys.exit(f"не дошло до ответов: {cmds + answers}")
