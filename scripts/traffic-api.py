#!/usr/bin/env python3
"""Действия в консоли контейнера из сетевого пространства клиента (scripts/test-traffic-on-chr.sh)."""
import http.cookiejar
import json
import ssl
import sys
import time
import urllib.request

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
        raw = op.open(req, timeout=60).read()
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
    api("PUT", "/api/profiles/vps", {"content": open(a[0]).read()})
    api("POST", "/api/profiles/vps/up")
elif cmd == "router":
    pin = api("POST", "/api/router/pin", {"url": "https://192.168.253.1"})["pin"]
    api("PUT", "/api/router", {"mode": "address_list", "url": "https://192.168.253.1", "user": "awg31", "pass": a[0], "pin_sha256": pin, "address_list": "awg31",
                               "static_limit": 20000, "dynamic_minutes": 60, "domain_limit": 1000, "bgp_local_as": 65031, "bgp_remote_as": 65030})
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
