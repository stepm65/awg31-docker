#!/usr/bin/env python3
"""Действия в консоли контейнера из сетевого пространства клиента (scripts/test-traffic-on-chr.sh)."""
import datetime
import http.cookiejar
import json
import os
import ssl
import sys
import time
import urllib.request

WAIT = int(os.environ.get("AWG31_WAIT", "60"))
BASE, JAR = "https://192.168.253.2:8443", "/tmp/chr-cookies.txt"
ctx = ssl.create_default_context()
ctx.check_hostname, ctx.verify_mode = False, ssl.CERT_NONE
jar = http.cookiejar.MozillaCookieJar(JAR)
try:
    jar.load(ignore_discard=True)
except OSError:
    pass
op = urllib.request.build_opener(urllib.request.HTTPSHandler(context=ctx), urllib.request.HTTPCookieProcessor(jar))


def api(method, path, body=None):
    req = urllib.request.Request(BASE + path, method=method, data=None if body is None else json.dumps(body).encode(), headers={"Content-Type": "application/json"} if body is not None else {})
    try:
        raw = op.open(req, timeout=WAIT).read()
    except urllib.error.HTTPError as e:
        sys.exit(f"{method} {path}: {e.code} {e.read().decode()[:400]}")
    jar.save(ignore_discard=True)
    return json.loads(raw or b"{}")


cmd, a = sys.argv[1], sys.argv[2:]
if cmd == "setup":
    api("POST", "/api/auth/setup", {"setup_token": a[0], "user": "admin", "password": "chr-test-only-1"})
elif cmd == "login":
    api("POST", "/api/auth/login", {"user": "admin", "password": "chr-test-only-1"})
elif cmd == "rules":
    p = api("GET", "/api/policy")["settings"]
    p["rules"] = a[0] + "\n" + p["rules"] if a[0] else "\n".join(x for x in p["rules"].split("\n") if "11.22.33" not in x)
    api("PUT", "/api/policy", p)
elif cmd == "profile":
    api("PUT", "/api/profiles/" + a[0], {"content": open(a[1]).read()})
    api("POST", f"/api/profiles/{a[0]}/up")
elif cmd == "profiles":  # что сохранено и поднято
    v = api("GET", "/api/status")
    print(sorted((p["name"], p["up"], p.get("primary", False)) for p in v["profiles"]), v["network"].get("error", ""))
elif cmd == "try":  # проверка конфига до сохранения: файл [force]
    v = api("POST", "/api/config/check", {"content": open(a[0]).read(), "force": len(a) > 1})
    print(v["state"], v.get("net", "-"), "ip" if v.get("ip") else "-", v.get("tunnel", "-"), v.get("took_ms", "-"), "мс")
elif cmd == "wait":  # консоль ответила
    end = time.time() + 3 * WAIT
    while True:
        try:
            op.open(BASE + "/", timeout=5).read()
            break
        except OSError:
            if time.time() > end:
                sys.exit("консоль не ответила")
            time.sleep(1)
elif cmd == "schedule":  # строка с ближайшей минуты (не раньше чем через 25 с) на a[1] минут
    now = api("PUT", "/api/schedule", {"schedule": []})
    if a[0] != "off":
        t = datetime.datetime.fromisoformat(now["clock"])
        t0 = (t + datetime.timedelta(seconds=25)).replace(second=0, microsecond=0) + datetime.timedelta(minutes=1)
        t1 = t0 + datetime.timedelta(minutes=int(a[1]))
        api("PUT", "/api/schedule", {"schedule": [{"days": "all", "from": t0.strftime("%H:%M"), "to": t1.strftime("%H:%M"), "what": a[0]}]})
        print(f"     часы {t:%H:%M:%S}, пояс {now['zone']}, строка {t0:%H:%M}–{t1:%H:%M}")
elif cmd == "undo":
    api("PUT", "/api/router/undo", {"on": a[0] == "on"})
elif cmd == "rdown":  # пока VPN не работает: block | direct и устройства-исключения; ждём, пока узнает роутер
    api("PUT", "/api/router/down", {"direct": a[0] == "direct", "except": a[1:]})
    api("POST", "/api/router/sync")
elif cmd in ("check", "fix"):  # сколько ошибок и какие; fix — исправить всё предложенное
    v = api("POST", "/api/router/check")
    if cmd == "fix":
        v = api("POST", "/api/router/fix", {"items": {k["id"]: k["change"] for k in v["checks"] if k.get("change")}})
    bad = [k["id"] + " " + k["key"] for k in v["checks"] if k["state"] == "bad"]
    print("ошибок", len(bad), "исправлено", len(v.get("done") or []), v.get("error_text", ""), "|", "; ".join(bad), "| замечания:", "; ".join(k["key"] for k in v["checks"] if k["state"] == "warn"))
elif cmd == "ruse":  # байт по правилам за сегодня
    v = api("GET", "/api/usage/rules")
    print(sum(x["today"] for x in v["rules"].values()), "байт", "считается" if v["ok"] else "не считается")
elif cmd == "probe":  # что отвечает проба, по которой роутер судит о VPN
    try:
        print("проба", urllib.request.urlopen("http://192.168.253.2:8081/healthz", timeout=8).status)
    except OSError as e:
        print("проба", e)
elif cmd == "access":
    v = api("PUT", "/api/access", {"on": a[0] == "on", "addrs": []})
    print(v["me"], v["addrs"])
elif cmd == "list":
    print(api("GET", "/api/router")["settings"]["address_list"])
elif cmd == "group":
    api("PUT", "/api/groups", {"groups": [{"name": "fast", "mode": "fastest", "hold": 1, "members": [{"name": n} for n in a]}]})
    api("POST", "/api/groups/fast/primary")
elif cmd == "nogroup":
    api("POST", "/api/profiles/vps/primary")
    api("PUT", "/api/groups", {"groups": []})
    api("POST", "/api/profiles/vps2/down")
    api("DELETE", "/api/profiles/vps2")
elif cmd == "pings":
    print("    ", json.dumps(api("GET", "/api/groups"), ensure_ascii=False)[:600])
elif cmd == "router":
    pin = api("POST", "/api/router/pin", {"url": "https://192.168.253.1"})["pin"]
    api("PUT", "/api/router", {"mode": "address_list", "url": "https://192.168.253.1", "user": "awg31", "pass": a[0], "pin_sha256": pin, "address_list": api("GET", "/api/router")["settings"]["address_list"],
                               "static_limit": 20000, "dynamic_minutes": 60, "domain_limit": 1000, "bgp_local_as": 65031, "bgp_remote_as": 65030})
elif cmd == "mode":  # address_list | bgp: пароль роутера остаётся прежним
    s = api("GET", "/api/router")["settings"]
    s.pop("pass_set", None)
    s["mode"], s["pass"] = a[0], ""
    api("PUT", "/api/router", s)
    api("POST", "/api/router/sync")
elif cmd == "sync":
    api("POST", "/api/router/sync")
elif cmd == "guard":  # режим BGP: сессия, правило и копия списка
    v = api("GET", "/api/router")["status"]
    print(v["bgp"].get("state"), (v.get("marks") or {}).get("stop"), v.get("guard", 0), v.get("last_error", ""))
elif cmd == "device":
    api("PUT", "/api/devices", {"devices": [{"id": "pc", "name": "PC", "addr": "192.168.88.10", "kind": "pc", "mode": a[0] if a else ""}]})
elif cmd == "scenario":
    api("POST", "/api/policy/scenario", {"id": a[0]})
elif cmd == "pause":
    api("PUT", "/api/pause", {"minutes": 15}) if a[0] == "on" else api("DELETE", "/api/pause")
elif cmd == "down":
    api("POST", "/api/profiles/vps/down")
elif cmd == "up":
    api("POST", "/api/profiles/vps/up")
elif cmd == "status":
    print(json.dumps(api("GET", "/api/status")["network"], ensure_ascii=False))
elif cmd == "traffic":  # байт через туннели за сегодня
    t = api("GET", "/api/traffic?range=today")
    print(sum(x["down"] + x["up"] for x in t["tunnels"]), "байт")
elif cmd == "log":
    print(json.dumps(api("GET", "/api/log"), ensure_ascii=False)[-3000:])
