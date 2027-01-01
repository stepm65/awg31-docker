#!/usr/bin/env python3
"""Имитатор языка сценариев RouterOS и роутера — ровно в том объёме, который нужен routeros/*.rsc.

Настоящего RouterOS в CI нет. Имитатор исполняет сами скрипты: разбирает их, ведёт переменные с
правилами видимости RouterOS (функция не видит чужих локальных переменных, глобальную надо объявить),
хранит таблицы роутера и отвечает на вопросы меню. Необъявленная переменная, неизвестное меню или
незнакомое свойство — ошибка. Он не доказывает, что RouterOS примет команду, но ловит ошибки логики.
"""
import functools
import hashlib
import json
import ipaddress
import re

import router_setup_sum


class RscError(Exception):
    """Ошибка, которую ловит on-error."""


class SimBug(Exception):
    """Ошибка в самом скрипте (опечатка, незнакомая команда): on-error её не прячет."""


class Reboot(Exception):
    pass


class Return(Exception):
    def __init__(self, v):
        self.v = v


# ------------------------------------------------------------------ разбор

class P:
    def __init__(self, s):
        self.s, self.i = s, 0

    def line(self):
        return self.s.count("\n", 0, self.i) + 1

    def bad(self, msg):
        raise SimBug(f"строка {self.line()}: {msg}: {self.s[self.i:self.i + 60]!r}")

    def peek(self, n=1):
        return self.s[self.i:self.i + n]

    def ws(self, nl=False):
        while self.i < len(self.s):
            c = self.s[self.i]
            if c in " \t\r" or (nl and c == "\n"):
                self.i += 1
            elif c == "\\" and re.match(r"\\\r?\n", self.s[self.i:]):
                self.i = self.s.index("\n", self.i) + 1
            else:
                return

    def block(self, end=None):
        out = []
        while True:
            while True:
                self.ws(True)
                if self.peek() == ";":
                    self.i += 1
                elif self.peek() == "#":
                    j = self.s.find("\n", self.i)
                    self.i = len(self.s) if j < 0 else j
                else:
                    break
            if self.i >= len(self.s):
                if end:
                    self.bad("блок не закрыт")
                return out
            if end and self.peek() == end:
                self.i += 1
                return out
            ln, start = self.line(), self.i
            c = self.command()
            out.append((ln, c, self.s[start:self.i]))

    def command(self):
        """(имя, позиционные, именованные, условия where, снимаемые свойства)"""
        self.ws()
        c = self.peek()
        if c == "{":
            self.i += 1
            return ("block", self.block("}"))
        if c == "$":
            fn = self.primary()
            return ("call", fn, self.args()[0])
        m = re.compile(r":[a-z]+|/[a-z0-9/-]+|[a-z][a-z0-9-]*").match(self.s, self.i)
        if not m:
            self.bad("ожидалась команда")
        self.i = m.end()
        name = m.group(0)
        if name in (":local", ":global"):
            self.ws()
            m = re.compile(r"[A-Za-z_]\w*").match(self.s, self.i) or self.bad("имя переменной")
            self.i = m.end()
            pos, kw, _, _ = self.args()
            return (name[1:], m.group(0), kw.get("do") or (pos[0] if pos else None))
        if name == ":set":
            self.ws()
            if self.peek() == "(":
                self.i += 1
                tgt = self.expr()
                self.ws()
                self.peek() == ")" or self.bad("скобка")
                self.i += 1
            else:
                m = re.compile(r"[A-Za-z_]\w*").match(self.s, self.i) or self.bad("имя переменной")
                self.i, tgt = m.end(), ("var", m.group(0))
            pos, kw, _, _ = self.args()
            return ("set", tgt, kw.get("do") or (pos[0] if pos else None))
        if name == ":do":
            self.ws()
            if self.peek() != "{":
                self.bad("ожидался блок")
            self.i += 1
            body = self.block("}")
            return ("cmd", name, [("fn", body)]) + self.args()[1:]
        if name in (":foreach", ":for"):
            self.ws()
            m = re.compile(r"([A-Za-z_]\w*)(?:,([A-Za-z_]\w*))?").match(self.s, self.i) or self.bad("имя переменной")
            self.i = m.end()
            _, kw, _, _ = self.args()
            return (name[1:], m.group(1), m.group(2), kw)
        got = self.args(name.split("/")[-1] in ("find", "print"))
        if got[3] and name.startswith("/interface/veth/"):
            raise RscError(f"syntax error: !{got[3][0]}")  # настоящий RouterOS 7.25 не разбирает весь блок
        return ("cmd", name) + got

    def args(self, where=False):
        pos, kw, cond, unset = [], {}, [], []
        while True:
            self.ws()
            c = self.peek()
            if c in ("", ";", "\n", "}", "]"):
                return pos, kw, cond, unset
            m = re.compile(r"(!?)([a-z][a-z0-9.-]*)(!=|>=|<=|=|~|<|>)?").match(self.s, self.i)
            if m and m.group(2) in ("where", "and", "or") and not m.group(3):
                self.i = m.end()
                if m.group(2) != "where":
                    cond.append(m.group(2))
                continue
            if m and m.group(3) and (m.group(3) == "=" or where):
                self.i = m.end()
                k = m.group(2)
                if k in ("do", "else", "on-error") and self.peek() == "{":
                    self.i += 1
                    kw[k] = ("fn", self.block("}"))
                    continue
                v = self.value()
                if where:
                    if k == "disabled":
                        # настоящий RouterOS 7.25 по disabled=yes/no не находит ничего, только «disabled» и «!disabled»
                        raise SimBug("find по disabled=…: пишите disabled или !disabled")
                    cond.append((k, m.group(3), v))
                else:
                    kw[k] = v
                continue
            if m and m.group(1) and not m.group(3):
                self.i = m.end()
                if where:
                    cond.append((m.group(2), "=", ("lit", False)))
                else:
                    unset.append(m.group(2))
                continue
            v = self.value()
            if where and v[0] == "lit" and v[1] not in ("as-value",):
                cond.append((v[1], "=", ("lit", True)))
            else:
                pos.append(v)

    def value(self):
        c = self.peek()
        if c == "{":
            return self.array()
        if c in '"$([':
            return self.primary()
        if c == "!":
            self.i += 1
            return ("not_", self.value())
        m = re.compile(r"[^\s;{}\[\]()\"$=]+").match(self.s, self.i)
        if not m:
            self.bad("ожидалось значение")
        self.i = m.end()
        return ("lit", literal(m.group(0)))

    def array(self):
        self.i += 1
        items = []
        while True:
            self.ws(True)
            if self.peek() == "}":
                self.i += 1
                return ("array", items)
            if self.peek() == ";":
                self.i += 1
                continue
            v = self.expr(arr=True)
            self.ws(True)
            if self.peek() == "=":
                self.i += 1
                items.append((v, self.expr(arr=True)))
            else:
                items.append((None, v))

    OPS = [["||"], ["&&"], ["!=", ">=", "<=", "=", "~", "<", ">"], [".", ","], ["|", "&"], ["<<", ">>"], ["+", "-"], ["*", "/"]]

    def expr(self, lvl=0, arr=False):
        if arr and lvl < 3:
            lvl = 3
        if lvl == len(self.OPS):
            return self.unary()
        left = self.expr(lvl + 1)
        while True:
            self.ws(True)
            for op in self.OPS[lvl]:
                if self.s.startswith(op, self.i):
                    nxt = self.peek(2)
                    if (op in "|&" and nxt in ("||", "&&")) or (op in "<>" and nxt in ("<<", ">>")) or nxt == "->":
                        continue
                    self.i += len(op)
                    left = ("op", op, left, self.expr(lvl + 1))
                    break
            else:
                return left

    def unary(self):
        self.ws(True)
        if self.peek() == "!":
            self.i += 1
            return ("not", self.unary())
        if self.peek() == "{":
            return self.array()
        if self.peek() in '"$([':
            return self.primary()
        m = re.compile(r"\d+(?:\.\d+){3}|[\w-]+").match(self.s, self.i)
        if not m:
            self.bad("ожидалось выражение")
        self.i = m.end()
        return ("lit", literal(m.group(0)))

    def primary(self):
        c = self.peek()
        if c == '"':
            v = ("lit", self.string())
        elif c == "$":
            self.i += 1
            m = re.compile(r"[A-Za-z_]\w*|\d").match(self.s, self.i) or self.bad("имя переменной")
            self.i = m.end()
            v = ("var", m.group(0))
        elif c == "(":
            self.i += 1
            v = ("paren", self.expr())
            self.ws(True)
            if self.peek() != ")":
                self.bad("ожидалась )")
            self.i += 1
        else:
            self.i += 1
            v = ("sub", self.command())
            self.ws()
            if self.peek() != "]":
                self.bad("ожидалась ]")
            self.i += 1
        while self.peek(2) == "->":
            self.i += 2
            v = ("get", v, self.primary())
        return v

    def string(self):
        self.i += 1
        out = []
        while True:
            c = self.peek()
            if c == "":
                self.bad("строка не закрыта")
            self.i += 1
            if c == '"':
                return "".join(out)
            if c == "$":
                self.bad("неэкранированный $ в строке")
            if c == "\\":
                e = self.peek()
                self.i += 1
                if e not in {'"': 1, "\\": 1, "n": 1, "r": 1, "t": 1, "$": 1, "?": 1}:
                    self.bad(f"неизвестная последовательность \\{e}")
                out.append({"n": "\n", "r": "\r", "t": "\t"}.get(e, e))
            else:
                out.append(c)


def literal(w):
    if re.fullmatch(r"\d+", w):
        return int(w)
    if w in ("true", "false"):
        return w == "true"
    if re.fullmatch(r"\d+(\.\d+){3}", w):
        return ipaddress.IPv4Address(w)
    return w


def text(v):
    if v is None:
        return ""
    if isinstance(v, bool):
        return "true" if v else "false"
    if isinstance(v, list):
        return ";".join(text(x) for x in v)
    return str(v)


def norm(v):
    return {"true": "yes", "false": "no"}.get(text(v), text(v))


def truth(v):
    if not isinstance(v, bool):
        raise SimBug(f"в условии не логическое значение: {v!r}")
    return v


# ------------------------------------------------------------------ роутер

PROPS = {
    "/ip/address": "address interface disabled",
    "/ipv6/address": "address interface advertise dynamic",
    "/interface/veth": "name address gateway gateway6",
    "/interface/list": "name",
    "/interface/list/member": "list interface comment disabled",
    "/interface": "name",
    "/routing/table": "name fib",
    "/routing/rule": "action table interface comment disabled",
    "/routing/bgp/instance": "name as router-id routing-table",
    "/routing/bgp/connection": "name instance remote.address remote.as local.role input.filter",
    "/routing/filter/rule": "chain rule",
    "/ip/dhcp-server/network": "address gateway dns-server",
    "/ip/route": "dst-address gateway routing-table comment distance blackhole active immediate-gw disabled",
    "/ipv6/route": "dst-address gateway routing-table comment distance blackhole",
    "/ip/firewall/address-list": "list address comment dynamic",
    "/ipv6/firewall/address-list": "list address comment dynamic",
    "/interface/ethernet/switch": "name type",
    "/tool/netwatch": "type host port interval startup-delay disabled comment up-script down-script",
    "/container/envs": "list key value",
    "/container/mounts": "list src dst",
    "/container": "name file remote-image interface root-dir envlists mountlists hostname dns start-on-boot logging privileged tag",
    "/disk": "type tmpfs-max-size slot free",
    "/file": "name size contents",
    "/system/script": "name source comment",
    "/system/script/environment": "name value",
    "/system/scheduler": "name start-time interval on-event comment",
    "/system/package": "name available",
    "/log": "message",
    "/ip/service": "name disabled certificate address",
    "/ip/dns/static": "name type forward-to comment disabled",
    "/ip/firewall/connection": "connection-mark",
    "/ip/firewall/raw": "action in-interface-list out-interface-list",
    "/user": "name group",
    "/user/group": "name policy",
    "/certificate": "name",
}
FW = "chain action src-address dst-address src-address-list in-interface in-interface-list out-interface-list connection-mark connection-state " \
     "dst-address-type dst-address-list new-connection-mark new-routing-mark passthrough comment protocol dst-port to-addresses " \
     "to-ports connection-nat-state disabled packets dynamic"
for _f in ("ip", "ipv6"):
    for _t in ("mangle", "nat", "filter"):
        PROPS[f"/{_f}/firewall/{_t}"] = FW


@functools.lru_cache(maxsize=None)
def parse(src):
    """Разбор файла; одни и те же скрипты выполняются в тестах десятки раз."""
    return P(src).block()


class Router:
    def __init__(self, repo, version, arch="arm64", ros="7.25.2 (stable)", pkg=True, mode=True, v6=True, hdd=92, ram=610, flash=False):
        self.repo, self.version = repo, version
        self.t = {k: [] for k in PROPS}
        self.n = 0
        self.g = {}
        self.out, self.answers, self.jobs, self.asked = [], [], [], []
        self.pkg, self.pkg_ready, self.mode, self.fw_flash = pkg, True, mode, flash
        self.confirm = True
        self.registry_down, self.missing_tags = False, set()
        self.served = None  # что контейнер отдаёт вместо своего router-setup.rsc
        self.can_hash = True
        self.plan = self.before = None
        self.undo, self.undo_asked = "on", 0  # переключатель автоотмены в консоли
        self.keep = "y"  # ответ на «Keep the changes?»; функция — чтобы успело что-то случиться
        self.veth_keeps_gw6 = False  # gateway6="" отвергнут: скрипт должен справиться через unset
        self.online = True
        self.reboots = 0
        self.vpn_up = False
        self.single = {
            "/system/resource": {"version": ros, "architecture-name": arch, "board-name": "TestBoard", "free-memory": ram << 20, "free-hdd-space": hdd << 20},
            "/system/clock": {"time-zone-name": "Asia/Novosibirsk", "gmt-offset": 25200},
            "/ipv6/settings": {"disable-ipv6": not v6, "forward": True},
            "/ip/neighbor/discovery-settings": {"discover-interface-list": "static"},
            "/tool/mac-server": {"allowed-interface-list": "all"},
            "/tool/mac-server/mac-winbox": {"allowed-interface-list": "all"},
            "/ip/dns": {"servers": [ipaddress.IPv4Address("8.8.8.8"), ipaddress.IPv4Address("77.88.8.8")], "use-doh-server": "", "allow-remote-requests": True},
        }
        self.add("/ip/address", {"address": "192.168.88.1/24", "interface": "bridge", "disabled": False})
        self.add("/ip/route", {"dst-address": "0.0.0.0/0", "active": True, "routing-table": "main", "immediate-gw": "10.0.0.1%ether1"})
        for i in ("ether1", "bridge"):
            self.add("/interface", {"name": i})
        for n in ("WAN", "LAN"):
            self.add("/interface/list", {"name": n})
        self.add("/ip/firewall/filter", {"chain": "forward", "action": "fasttrack-connection", "comment": "defconf: fasttrack"})
        self.add("/ip/firewall/mangle", {"chain": "prerouting", "action": "mark-packet", "comment": "mine"})
        self.add("/ip/service", {"name": "www-ssl", "disabled": True})
        if pkg:
            self.add("/system/package", {"name": "container"})
        if flash:
            self.add("/file", {"name": "flash"})

    # --- таблицы
    def add(self, menu, props, before=None):
        self.n += 1
        row = dict(props, **{".id": f"*{self.n:X}"})
        rows = self.t[menu]
        at = next((i for i, r in enumerate(rows) if r[".id"] == before), len(rows)) if before else len(rows)
        rows.insert(at, row)
        return row[".id"]

    def rows(self, menu, **eq):
        return [r for r in self.t[menu] if all(norm(r.get(k.replace("_", "-"))) == norm(v) for k, v in eq.items())]

    def file(self, name):
        r = self.rows("/file", name=name)
        return r[0] if r else None

    def put_file(self, name, contents):
        old = self.file(name)
        if old:
            old["contents"] = contents
        else:
            self.add("/file", {"name": name, "contents": contents, "size": len(contents)})

    # --- запуск
    def run(self, src, answers=()):
        """Выполнить текст как из терминала; ответы — на вопросы меню по порядку."""
        self.answers = list(answers)
        try:
            self.script(src)
            while self.jobs:
                self.script(self.jobs.pop(0), True)
        except Reboot:
            self.reboot()
        if self.answers:
            raise SimBug(f"лишние ответы: {self.answers}")
        return "\n".join(self.out)

    def script(self, src, whole=False):
        """whole — /system/script, планировщик, Netwatch: одна область видимости на весь текст. У импорта
        и терминала каждая команда верхнего уровня — сама по себе."""
        scope = Scope()
        for _, cmd, raw in parse(src):
            code = re.sub(r'"(?:\\.|[^"\\])*"', '""', "\n".join(l for l in raw.split("\n") if not l.lstrip().startswith("#")))
            if not self.pkg and re.search(r"/container/|/interface/veth", code):
                raise RscError("syntax error: bad command name container")
            Interp(self).exec_one(cmd, scope if whole else Scope())

    def reboot(self):
        self.reboots += 1
        if self.reboots > 6:
            raise SimBug("роутер перезагружается по кругу")
        self.g, self.jobs = {}, []
        self.t["/system/script/environment"] = []
        self.t["/file"] = [f for f in self.t["/file"] if not (f["name"].startswith("awg31ram") or (self.fw_flash and not f["name"].startswith("flash")))]
        for c in self.t["/container"]:
            c["state"] = "running" if norm(c.get("start-on-boot")) == "yes" and not c["root-dir"].startswith("awg31ram") else "stopped"
            c["lost"] = c["root-dir"].startswith("awg31ram")
        try:
            for s in list(self.t["/system/scheduler"]):
                if s.get("start-time") == "startup":
                    try:
                        self.script(s["on-event"], True)
                    except RscError as e:
                        self.add("/log", {"message": f"script error: {e}"})
        except Reboot:
            self.reboot()

    def wait(self, limit="5m"):
        """Проходит время: срабатывает планировщик с этим промежутком."""
        for s in [x for x in self.t["/system/scheduler"] if text(x.get("interval")) == limit]:
            self.script(s["on-event"], True)

    def vpn(self, up):
        self.vpn_up = up
        for w in self.t["/tool/netwatch"]:
            if norm(w.get("disabled", False)) != "yes":
                self.script(w["up-script" if up else "down-script"], True)

    # --- особые команды
    def fetch(self, kw):
        url = kw["url"]
        if url.startswith("https://ghcr.io/"):
            if not self.online or self.registry_down:
                raise RscError("connection timeout")
            if kw.get("check-certificate") != "yes-without-crl" or kw.get("output") != "user":
                raise SimBug("запрос к реестру без проверки сертификата")
            if url == "https://ghcr.io/token?scope=repository:stepm65/awg31-docker:pull":
                return {"status": "finished", "data": '{"token":"T0K"}'}
            m = re.fullmatch(r"https://ghcr\.io/v2/stepm65/awg31-docker/manifests/(.+)", url)
            if not m or "Bearer T0K" not in text(kw["http-header-field"]) or m.group(1) in self.missing_tags:
                raise RscError("status 404")
            return {"status": "finished", "data": "{}"}
        dst = kw.get("dst-path")
        m = re.fullmatch(r"https://([\d.]+):(\d+)/router-setup\.rsc\?(.*)", url)
        if m:
            c = self.t["/container"]
            env = {e["key"]: text(e["value"]) for e in self.t["/container/envs"]}
            if not c or c[0]["state"] != "running" or env.get("UI_LISTEN") != ":" + m.group(2):
                raise RscError("connection refused")
            if m.group(3) != "plain=1":
                raise SimBug("скрипт запрашивается без plain=1: " + m.group(3))
            return self.put_file(dst, self.served or router_setup_sum.slim().decode())
        m = re.fullmatch(r"https://([\d.]+):(\d+)/router-undo", url)
        if m:
            c, env = self.t["/container"], {e["key"]: text(e["value"]) for e in self.t["/container/envs"]}
            have = text(self.t["/interface/veth"][0]["address"]).split("/")[0] if c else ""
            if not c or c[0]["state"] != "running" or env.get("UI_LISTEN") != ":" + m.group(2) or have != m.group(1):
                raise RscError("connection refused")
            self.undo_asked += 1
            return {"status": "finished", "data": self.undo}
        want = f"https://raw.githubusercontent.com/stepm65/awg31-docker/v{self.version}/routeros/"
        if not self.online or not url.startswith(want):
            raise RscError(f"fetch failed: {url}")
        if kw.get("check-certificate") != "yes-without-crl":
            raise SimBug("загрузка без проверки сертификата")
        self.put_file(dst, open(f"{self.repo}/routeros/{url[len(want):]}", encoding="utf-8").read())

    def special(self, path, pos, kw):
        """Возвращает (обработано, значение)."""
        if path == "/ping":
            up = [c for c in self.t["/container"] if c["state"] == "running"]
            return True, kw["count"] if up else 0
        if path == "/tool/fetch" and text(kw["url"]).endswith(":8081/healthz"):
            if not self.vpn_up:
                raise RscError("connection failed")
            return True, None
        if path == "/tool/fetch":
            return True, self.fetch(kw)
        if path == "/import":
            name = kw.get("file-name") or pos[0]
            f = self.file(name)
            if not f:
                raise RscError(f"no such file {name}")
            if name == "awg31-plan.rsc":  # запоминаем роутер таким, каким его видел план
                self.before = {m: [dict(x) for x in rows] for m, rows in self.t.items()}
            self.script(f["contents"])
            if name == "awg31-plan.rsc":
                self.plan = self.g["AWG31PLANOUT"]
            return True, None
        if path == "/system/script/run":
            found = self.rows("/system/script", name=pos[0])
            if not found:
                raise RscError("no such script")
            self.script(found[0]["source"], True)
            return True, None
        if path == "/terminal/ask":
            if "Keep the changes?" in kw["prompt"]:  # отвечаем сами, если тест не решил иначе
                a = self.keep() if callable(self.keep) else self.keep
                self.asked.append((kw["prompt"], a))
                return True, a
            if self.answers is None or not self.answers:
                raise SimBug(f"вопрос без ответа: {kw['prompt']!r}\n" + "\n".join(self.out[-12:]))
            a = self.answers.pop(0)
            self.asked.append((kw["prompt"], a))
            self.out.append(kw["prompt"] + a)
            return True, a
        if path == "/system/device-mode/get":
            return True, self.mode if pos[0] == "container" else True
        if path == "/system/device-mode/update":
            if not self.confirm:
                raise RscError("update canceled")
            self.mode = True
            raise Reboot()
        if path == "/system/package/update/check-for-updates":
            if self.pkg_ready and not self.rows("/system/package", name="container"):
                self.add("/system/package", {"name": "container", "available": True})
            return True, None
        if path == "/system/package/enable":
            if not self.rows("/system/package", name=pos[0]):
                raise RscError("no such package")
            self.rows("/system/package", name=pos[0])[0]["enable"] = True
            return True, None
        if path == "/system/package/apply-changes":
            for r in self.rows("/system/package", name="container"):
                if r.get("enable") and self.pkg_ready != "broken":
                    r["available"], self.pkg = False, True
            raise Reboot()
        if path in ("/container/start", "/container/stop"):
            ids = pos[0] if pos else []
            for r in self.t["/container"]:
                if r[".id"] in (ids if isinstance(ids, list) else [ids]):
                    if path.endswith("start"):
                        if r["state"] == "running":
                            raise RscError("already running")
                        if r.get("lost"):
                            raise RscError("root-dir is empty")
                        self.add("/log", {"message": "awgd: first start (one-time SETUP TOKEN): 0123456789abcdef"})
                    r["state"] = "running" if path.endswith("start") else "stopped"
            return True, None
        return False, None


class Scope:
    def __init__(self, parent=None):
        self.v, self.parent = {}, parent

    def find(self, name):
        s = self
        while s:
            if name in s.v:
                return s
            s = s.parent
        return None


GLOBAL = object()


class Interp:
    def __init__(self, r):
        self.r = r

    # --- переменные
    def get(self, sc, name):
        s = sc.find(name)
        if not s:
            if name.isdigit():
                return None
            raise SimBug(f"переменная ${name} не объявлена в этой области")
        return self.r.g.get(name) if s.v[name] is GLOBAL else s.v[name]

    def assign(self, sc, name, val):
        s = sc.find(name)
        if not s:
            raise SimBug(f":set {name}: переменная не объявлена")
        if s.v[name] is GLOBAL:
            self.setg(name, val)
        else:
            s.v[name] = val

    def setg(self, name, val):
        self.r.g[name] = val
        if val is not None and not self.r.rows("/system/script/environment", name=name):
            self.r.add("/system/script/environment", {"name": name})

    # --- выполнение
    def block(self, cmds, sc):
        inner = Scope(sc)
        for ln, c, raw in cmds:
            try:
                self.exec_one(c, inner)
            except (SimBug, RscError) as e:
                if not getattr(e, "at", None):
                    e.at = ln
                    e.args = (f"{e.args[0]} [строка {ln}: {raw.strip()[:90]}]" if isinstance(e, SimBug) else e.args[0],)
                raise

    def exec_one(self, c, sc):
        k = c[0]
        if k == "block":
            return self.block(c[1], sc)
        if k == "local":
            sc.v[c[1]] = self.ev(c[2], sc) if c[2] is not None else None
            return None
        if k == "global":
            sc.v[c[1]] = GLOBAL
            if c[2] is not None:
                self.setg(c[1], self.ev(c[2], sc))
            return None
        if k == "set":
            val = self.ev(c[2], sc) if c[2] is not None else None
            if c[1][0] == "var":
                return self.assign(sc, c[1][1], val)
            box, key = self.ev(c[1][1], sc), self.ev(c[1][2], sc)
            if not isinstance(box, dict) or key not in box:
                raise SimBug(f"в наборе нет ключа {key!r}")
            box[key] = val
            return None
        if k == "foreach":
            seq = self.ev(c[3]["in"], sc)
            it = seq.items() if isinstance(seq, dict) else enumerate(seq or [])
            for a, b in list(it):
                s = Scope(sc)
                if c[2]:
                    s.v[c[1]], s.v[c[2]] = a, b
                else:
                    s.v[c[1]] = b
                self.block(c[3]["do"][1], s)
            return None
        if k == "for":
            for i in range(self.ev(c[3]["from"], sc), self.ev(c[3]["to"], sc) + 1):
                s = Scope(sc)
                s.v[c[1]] = i
                self.block(c[3]["do"][1], s)
            return None
        if k == "call":
            return self.call(self.ev(c[1], sc), [self.ev(a, sc) for a in c[2]])
        return self.cmd(c, sc)

    def call(self, fn, args):
        if not isinstance(fn, tuple) or fn[0] != "fn":
            raise SimBug(f"вызов не функции: {fn!r}")
        s = Scope()
        for i, a in enumerate(args, 1):
            s.v[str(i)] = a
        try:
            self.block(fn[1], s)
        except Return as r:
            return r.v
        return None

    def cmd(self, c, sc, menu=None):
        _, name, pos, kw, cond, unset = c
        if name == ":if":
            if truth(self.ev(pos[0], sc)):
                self.block(kw["do"][1], sc)
            elif "else" in kw:
                self.block(kw["else"][1], sc)
            return None
        if name == ":while":
            n = 0
            while truth(self.ev(pos[0], sc)):
                self.block(kw["do"][1], sc)
                n += 1
                if n > 400:
                    raise SimBug("бесконечный цикл")
            return None
        if name == ":do":
            blk = pos[0][1]
            if "on-error" not in kw:
                return self.block(blk, sc)
            try:
                self.block(blk, sc)
            except RscError:
                self.block(kw["on-error"][1], sc)
            return None
        if not name.startswith(("/", ":")):  # [find ...] — в меню внешней команды
            if menu is None:
                raise SimBug(f"команда {name} без меню")
            name = f"{menu}/{name}"
        path, act = name.rsplit("/", 1) if name.startswith("/") else (None, name)
        self.menu = path
        p = [self.ev(a, sc, path) for a in pos]
        w = {k: self.ev(v, sc, path) for k, v in kw.items()}
        if path is None:
            return self.builtin(name, p, w)
        for k, v in list(w.items()):
            if v == "yes" or v == "no":
                w[k] = v == "yes"
        done, val = self.r.special(name, p, w)
        if done:
            return val
        if path in self.r.single and act in ("get", "set"):
            box = self.r.single[path]
            if act == "get":
                if p[0] not in box:
                    raise SimBug(f"{path}: нет свойства {p[0]}")
                return box[p[0]]
            for k, v in w.items():
                if k not in box:
                    raise SimBug(f"{path}: нет свойства {k}")
                box[k] = [ipaddress.IPv4Address(x) for x in text(v).split(",") if x] if k == "servers" else v
            return None
        if path not in self.r.t:
            raise SimBug(f"неизвестная команда {name}")
        return self.table(path, act, p, w, cond, unset, sc)

    def table(self, path, act, p, w, cond, unset, sc):
        rows, known = self.r.t[path], set(PROPS[path].split())
        ctl = {"place-before", "numbers", "destination"}
        for k in list(w) + unset:
            if k not in known | ctl:
                raise SimBug(f"{path}: неизвестное свойство {k}")
        if act in ("find", "print"):
            want = [(k, "=", ("val", v)) for k, v in w.items()] + cond
            hit = [r for r in rows if self.match(r, want, known, sc, path)]
            if act == "print":
                return [self.container_view(r) if path == "/container" else r for r in hit]
            return [r[".id"] for r in hit]
        if act == "add":
            for k in ("name", "slot"):
                if k in w and path not in ("/ip/address",) and self.r.rows(path, **{k: w[k]}):
                    raise RscError(f"{path}: {w[k]} already exists")
            before = w.pop("place-before", None)
            for q in p:
                w[q] = True
            if path == "/container":
                w.update(state="stopped", tag=w.get("remote-image", "image"), lost=False)
                if w["interface"] not in [r["name"] for r in self.r.t["/interface/veth"]]:
                    raise RscError("no such interface")
            if path == "/interface/veth":
                self.r.add("/interface", {"name": w["name"]})
            if "new-routing-mark" in w and not self.r.rows("/routing/table", name=w["new-routing-mark"]):
                raise RscError("no such routing table")
            if path == "/ip/route":
                w.setdefault("active", True)
            return self.r.add(path, w, before)
        ids = w.pop("numbers", None) if "numbers" in w else (p[0] if p else None)
        if ids is None:
            raise SimBug(f"{path}/{act}: не указаны строки")
        ids = ids if isinstance(ids, list) else [ids]
        hit = [r for r in rows if r[".id"] in ids or r.get("name") in ids]
        if act == "get":
            if len(hit) != 1:
                raise RscError("no such item")
            if p[1] not in known:
                raise SimBug(f"{path}: нет свойства {p[1]}")
            return hit[0].get(p[1])
        if act == "remove":
            if path == "/routing/table" and any(r.get("new-routing-mark") == h["name"] for h in hit for r in self.r.t["/ip/firewall/mangle"]):
                raise RscError("table is in use")
            for h in hit:
                rows.remove(h)
                if path == "/system/script/environment":
                    self.r.g.pop(h["name"], None)
                if path == "/interface/veth":
                    self.r.t["/interface"] = [i for i in self.r.t["/interface"] if i["name"] != h["name"]]
            return None
        if act in ("enable", "disable"):
            for h in hit:
                h["disabled"] = act == "disable"
            return None
        if act == "unset":
            for h in hit:
                h.pop(p[1], None)
            return None
        if act == "set":
            if path == "/interface/veth" and w.get("gateway6") == "":
                if self.r.veth_keeps_gw6:
                    raise RscError("invalid value for argument gateway6")
                w.pop("gateway6")
                unset = unset + ["gateway6"]
            for h in hit:
                h.update(w)
                for u in unset:
                    h.pop(u, None)
            return None
        if act == "move":
            dst = next(i for i, r in enumerate(rows) if r[".id"] == w["destination"])
            for h in hit:
                if rows[dst] is h:
                    continue
                anchor = rows[dst]
                rows.remove(h)
                rows.insert(rows.index(anchor), h)
                dst = rows.index(anchor)
            return None
        raise SimBug(f"неизвестная команда {path}/{act}")

    def container_view(self, r):
        v = {k: x for k, x in r.items() if k not in ("state", "lost")}
        if r["state"] == "stopped":
            v["stopped"] = True
        return v

    def match(self, r, cond, known, sc, path):
        res, op = True, "and"
        for c in cond:
            if c in ("and", "or"):
                op = c
                continue
            k, o, v = c
            if k not in known:
                raise SimBug(f"{path}/find: неизвестное свойство {k}")
            want = v[1] if v[0] == "val" else self.ev(v, sc, path)
            have = r.get(k)
            if o == "~":
                ok = have is not None and re.search(text(want), text(have)) is not None
            elif isinstance(want, bool) or want in ("yes", "no"):
                ok = norm(have if have is not None else False) == norm(want)
                ok = ok if o == "=" else not ok
            else:
                ok = have is not None and text(have) == text(want)
                ok = ok if o == "=" else not ok
            res, op = (res or ok) if op == "or" else (res and ok), "and"
        return res

    def builtin(self, name, p, w):
        a = p[0] if p else None
        if name == ":put":
            self.r.out.append(text(a))
        elif name == ":error":
            raise RscError(text(a))
        elif name == ":return":
            raise Return(a)
        elif name == ":delay":
            return None
        elif name == ":log":
            self.r.add("/log", {"message": f"{a}: {p[1]}"})
        elif name == ":execute":
            self.r.jobs.append(w["script"])
        elif name == ":parse":
            return ("fn", P(a).block())
        elif name == ":len":
            return 0 if a is None else len(a) if isinstance(a, (str, list, dict)) else len(text(a))
        elif name == ":typeof":
            return "nothing" if a is None else "bool" if isinstance(a, bool) else "num" if isinstance(a, int) else "str" if isinstance(a, str) \
                else "ip" if isinstance(a, ipaddress.IPv4Address) else "nil" if a == () else "array"
        elif name == ":tostr":
            return text(a)
        elif name == ":convert":
            if not self.r.can_hash:
                raise RscError("syntax error")
            if w != {"transform": "sha512", "to": "hex"}:
                raise SimBug(f":convert {w}")
            return hashlib.sha512(a.encode()).hexdigest()
        elif name == ":deserialize":
            return json.loads(w["value"])
        elif name == ":tonum":
            return int(text(a)) if re.fullmatch(r"\d+", text(a)) else ()
        elif name == ":toip":
            try:
                return ipaddress.IPv4Address(text(a))
            except ValueError:
                return ()
        elif name == ":toarray":
            return a if isinstance(a, list) else text(a).split(",") if text(a) else []
        elif name == ":find":
            i = text(a).find(text(p[1]), p[2] if len(p) > 2 else 0)
            return i if i >= 0 else ()
        elif name == ":pick":
            if a is None or a == ():
                return None
            s = a if isinstance(a, list) else text(a)
            if len(p) > 2:
                return s[p[1]:p[2]]
            return s[p[1]] if 0 <= p[1] < len(s) else None
        else:
            raise SimBug(f"неизвестная команда {name}")
        return None

    # --- выражения
    def ev(self, e, sc, menu=None):
        k = e[0]
        if k in ("lit", "val"):
            return e[1]
        if k == "fn":
            return e
        if k == "var":
            return self.get(sc, e[1])
        if k == "paren":
            return self.ev(e[1], sc, menu)
        if k == "not":
            return not truth(self.ev(e[1], sc, menu))
        if k == "not_":
            return "!" + text(self.ev(e[1], sc, menu))
        if k == "array":
            if e[1] and e[1][0][0] is not None:
                return {text(self.ev(a, sc, menu)): self.ev(b, sc, menu) for a, b in e[1]}
            return [self.ev(b, sc, menu) for _, b in e[1]]
        if k == "get":
            box = self.ev(e[1], sc, menu)
            if box is None or box == ():
                return None
            if not isinstance(box, dict):
                raise SimBug(f"-> у не набора: {box!r}")
            return box.get(text(self.ev(e[2], sc, menu)))
        if k == "sub":
            c = e[1]
            return self.cmd(c, sc, menu) if c[0] == "cmd" else self.exec_one(c, sc)
        op, a = e[1], self.ev(e[2], sc, menu)
        if op == "&&":
            return truth(a) and truth(self.ev(e[3], sc, menu))
        if op == "||":
            return truth(a) or truth(self.ev(e[3], sc, menu))
        b = self.ev(e[3], sc, menu)
        if op == ".":
            return text(a) + text(b)
        if op == ",":
            return (a if isinstance(a, list) else [a]) + (b if isinstance(b, list) else [b])
        if op in ("=", "!="):
            same = type(a) is type(b) and a == b
            return same if op == "=" else not same
        if op == "~":
            return re.search(text(b), text(a)) is not None
        ip = isinstance(a, ipaddress.IPv4Address)
        if a in (None, ()) or b in (None, ()):
            raise RscError(f"арифметика с пустым значением: {op}")
        x, y = int(a), int(b)
        if op in ("<", ">", "<=", ">="):
            return {"<": x < y, ">": x > y, "<=": x <= y, ">=": x >= y}[op]
        # только нужное действие: «адрес << маска» — это число на полгигабайта
        res = {"+": lambda: x + y, "-": lambda: x - y, "*": lambda: x * y, "/": lambda: x // y if y else 0,
               "&": lambda: x & y, "|": lambda: x | y, "<<": lambda: x << y, ">>": lambda: x >> y}[op]()
        return ipaddress.IPv4Address(res & 0xFFFFFFFF) if ip else res
