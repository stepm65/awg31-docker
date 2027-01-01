#!/usr/bin/env python3
"""Сценарии установки на имитаторе роутера (scripts/rsc_sim.py)."""
import os
import sys
import traceback

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from rsc_sim import RscError, Router, norm, text  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
VER = open(os.path.join(ROOT, "VERSION"), encoding="utf-8").read().strip()
RUN = {n: open(os.path.join(ROOT, "routeros", n + ".rsc"), encoding="utf-8").read() for n in ("install", "install-container", "uninstall", "check", "router-setup", "plan")}
FW = [f"/{f}/firewall/{t}" for f in ("ip", "ipv6") for t in ("mangle", "nat", "filter")] + ["/ip/route", "/ipv6/route"]


def router(**kw):
    return Router(ROOT, VER, **kw)


def env(r):
    return {e["key"]: text(e["value"]) for e in r.t["/container/envs"]}


def comments(r, menus=FW):
    return [text(x.get("comment")) for m in menus for x in r.t[m] if text(x.get("comment")) not in ("", "mine", "defconf: fasttrack")]


def eq(a, b, what=""):
    if a != b:
        raise AssertionError(f"{what}: {a!r} вместо {b!r}")


def fails(r, src, word, answers=()):
    try:
        r.run(src, answers)
    except RscError as e:
        if word not in str(e):
            raise AssertionError(f"не та ошибка: {e}")
        return
    raise AssertionError("ошибки нет: " + word)


def test_enter_enter():
    """Одни Enter: встроенная память, без USB."""
    r = router()
    out = r.run(RUN["install"], ["", "", ])
    c = r.t["/container"][0]
    eq((c["name"], c["state"], c["root-dir"]), ("awg31", "running", "awg31/root"))
    eq(text(c["dns"]), "127.0.0.1")
    e = env(r)
    eq((e["CACHE_DIR"], e["AWG_ENABLE_IPV6"], e["TZ"], e["TZ_OFFSET"], e["UI_LISTEN"], e["GOMEMLIMIT"]), ("/cache", "on", "Asia/Novosibirsk", "25200", ":8443", "64MiB"))
    eq(sorted((m["src"], m["dst"]) for m in r.t["/container/mounts"]), [("awg31/data", "/data"), ("awg31ram/cache", "/cache")])
    eq([x["comment"] for x in r.t["/ip/firewall/mangle"]], ["awg31_accept_veth", "awg31_accept_container", "awg31_mark_conn", "awg31_mark_dev", "awg31_mark_all", "awg31_back", "awg31_hold", "awg31_direct", "awg31_route", "mine"])
    for k, iface in (("dev", None), ("all", "LAN")):  # источники: устройства и вся сеть
        m = r.rows("/ip/firewall/mangle", comment="awg31_mark_" + k)[0]
        eq((m["src-address-list"], m["dst-address-list"], m.get("in-interface-list"), m["new-connection-mark"]), ("awg31-" + k, "!awg31-local", iface, "awg31"))
    eq(len(r.rows("/ipv6/firewall/mangle")), 4)
    assert "0123456789abcdef" in out and "https://192.168.253.2:8443" in out
    eq(r.g, {}, "переменные")


def test_armv5_image():
    """EN7562CT получает свой образ, остальные роутеры arm — общий."""
    for sw, own, want in ((None, "", ""), ("Atheros8327", "", ""), ("EN7562CT", "", "-armv5"), ("EN7562CT", ":global AWG31ARMV5 false\n", ""), (None, ":global AWG31ARMV5 true\n", "-armv5")):
        r = router(arch="arm")
        if sw:
            r.add("/interface/ethernet/switch", {"name": "switch1", "type": sw})
        r.run(own + RUN["install"], ["", ""])
        eq(text(r.t["/container"][0]["remote-image"]), "ghcr.io/stepm65/awg31-docker:" + VER + want, str((sw, own)))
    r = router(arch="arm")
    r.add("/interface/ethernet/switch", {"name": "switch1", "type": "EN7562CT"})
    r.run(':global AWG31IMAGE "my.reg/awg:1"\n:global AWG31NOSETUP true\n' + RUN["install-container"])
    eq(text(r.t["/container"][0]["remote-image"]), "my.reg/awg:1", "свой образ важнее")


def test_ipv6_disabled():
    """IPv6 выключен на роутере: в /ipv6 не появляется ничего."""
    r = router(v6=False)
    r.run(RUN["install"], ["3", "", ""])
    for m in ("/ipv6/address", "/ipv6/route", "/ipv6/firewall/mangle", "/ipv6/firewall/nat", "/ipv6/firewall/filter"):
        eq(r.t[m], [], m)
    eq(env(r)["AWG_ENABLE_IPV6"], "off")
    eq(r.t["/interface/veth"][0]["address"], "192.168.253.2/30")


def old_install(**kw):
    """Как после 0.9.19: без сохранённых настроек, с IPv6-мусором, на диске pcie1, свой список."""
    r = router(v6=True, **kw)
    r.add("/disk", {"slot": "pcie1", "type": "hardware", "free": 5 << 30})
    r.g["AWG31LIST"], r.g["AWG31DISK"] = "my-vpn", "pcie1"
    r.run(RUN["install-container"])
    r.single["/ipv6/settings"]["disable-ipv6"] = True
    r.g = {}
    r.t["/system/script/environment"] = []
    r.t["/container/envs"] = [e for e in r.t["/container/envs"] if e["key"] != "UI_LISTEN"] + [{"list": "awg31", "key": "UI_LISTEN", "value": ":8443", ".id": "*z"}]
    return r


def test_update_old():
    """Обновление без меню в прошлом: место, данные и список сохраняются, IPv6 убирается."""
    r = old_install()
    assert r.t["/ipv6/route"]
    r.add("/disk", {"slot": "a-usb", "type": "hardware", "free": 9 << 30})
    r.run(RUN["install"], ["1", ""])
    c = r.t["/container"][0]
    eq((c["root-dir"], c["state"]), ("pcie1/awg31/root", "running"))
    eq([(m["src"], m["dst"]) for m in r.t["/container/mounts"]], [("pcie1/awg31/data", "/data")])
    eq(r.rows("/ip/firewall/mangle", comment="awg31_mark_conn")[0]["dst-address-list"], "my-vpn")
    for m in ("/ipv6/address", "/ipv6/route", "/ipv6/firewall/mangle", "/ipv6/firewall/nat", "/ipv6/firewall/filter"):
        eq(r.t[m], [], m)
    eq(r.rows("/tool/netwatch", comment="awg31_dns"), [], "обновление не меняет DNS дома без спроса")


def test_update_old_by_command():
    """Прежний способ: AWG31UPGRADE и install-container.rsc, рядом появился другой диск."""
    r = old_install()
    r.t["/disk"].insert(0, {"slot": "a-usb", "type": "hardware", "free": 9 << 30, ".id": "*y"})
    r.g["AWG31LIST"] = "my-vpn"
    r.g["AWG31UPGRADE"] = True
    r.run(RUN["install-container"])
    eq(r.t["/container"][0]["root-dir"], "pcie1/awg31/root")
    eq(r.t["/container/mounts"][0]["src"], "pcie1/awg31/data")
    eq(r.t["/ipv6/route"], [])


CUSTOM = ["2", "192.168.88.0/30", "2", "8.8.8.0/30", "2", "10.99.0.5/29", "4", "9.9.9.9", "5", "53", "5", "9443", "6", "2", "7", "!WAN",
          "9", "too-long-name", "9", "vpn", "10", "vpn-sites", "11", "main", "11", "tunnel", "12", "AWG: ", "13", "20", "13", "128", "14", "15", "16", "99", "p"]


def test_custom_and_remove():
    """Все строки меню, неверные ответы, затем удаление без следа."""
    r = router()
    before = {m: [dict(x) for x in r.t[m]] for m in r.t}
    r.add("/ip/firewall/address-list", {"list": "vpn-sites", "address": "example.com"})
    out = r.run(RUN["install"], CUSTOM + ["", ""])
    assert "Busy: 192.168.88.1/24 on bridge. Free: 192.168.253.0/30" in out and "14 entries" not in out and "1 entries: they will be used" in out
    c = r.t["/container"][0]
    eq((c["name"], c["interface"], norm(c["start-on-boot"]), text(c["dns"]), c.get("privileged")), ("vpn", "veth-vpn", "no", "9.9.9.9", None))
    eq(r.t["/interface/veth"][0]["address"], "10.99.0.2/29,fd00:10:99:0::2/64")
    eq(r.rows("/ip/address", interface="veth-vpn")[0]["address"], "10.99.0.1/29")
    e = env(r)
    eq((e["UI_LISTEN"], e["GOMEMLIMIT"], e["TZ"], e["TZ_OFFSET"]), (":9443", "128MiB", "UTC", "0"))
    bad = [x for x in comments(r) if not x.startswith("AWG: ")]
    eq(bad, [], "чужое начало комментария")
    eq(r.rows("/ip/firewall/mangle", comment="AWG: route")[0]["new-routing-mark"], "tunnel")
    mk = r.rows("/ip/firewall/mangle", comment="AWG: mark_conn")[0]
    eq((mk["dst-address-list"], mk["in-interface-list"]), ("!awg31-local", "!WAN"))
    ma = r.rows("/ip/firewall/mangle", comment="AWG: mark_all")[0]
    eq((ma["src-address-list"], ma["in-interface-list"]), ("vpn-sites-all", "!WAN"))
    r.add("/ip/firewall/address-list", {"list": "vpn-sites-dev", "address": "192.168.88.20", "comment": "awg31 device"})
    assert "https://10.99.0.2:9443" in out
    # повторный запуск помнит имена; удаление находит всё
    r.run(RUN["install"], ["3", "y", "1"])
    for m in FW + ["/container", "/container/envs", "/container/mounts", "/interface/veth", "/routing/table", "/tool/netwatch", "/system/scheduler", "/system/script", "/disk"]:
        eq([{k: v for k, v in x.items() if k != "connection-mark"} for x in r.t[m]], before[m], m)
    eq(len(r.rows("/ip/firewall/address-list", list="vpn-sites")), 1, "свои записи списка")
    eq(r.g, {}, "переменные")


def test_change_names():
    """Смена имён у установленного: старое убрано, данные на месте, профили не тронуты."""
    r = router()
    r.run(RUN["install"], ["", ""])
    r.run(RUN["install"], ["2", "12", "vpn_", "11", "t2", "2", "10.50.0.0/30", "", ""])
    eq([x for x in comments(r) if not x.startswith("vpn_")], [])
    eq([x["name"] for x in r.t["/routing/table"]], ["t2"])
    eq(len(r.t["/container"]), 1)
    eq(r.t["/container"][0]["state"], "running")
    eq(sorted(m["src"] for m in r.t["/container/mounts"]), ["awg31/data", "awg31ram/cache"])
    eq(r.rows("/ip/route", comment="vpn_default")[0]["gateway"], "10.50.0.2")
    r.run(RUN["install"], ["1", ""])  # обновление с сохранёнными именами
    eq([x for x in comments(r) if not x.startswith("vpn_")], [])
    n = len(comments(r))
    eq(n, len(set((m, text(x.get("comment"))) for m in FW for x in r.t[m] if text(x.get("comment")).startswith("vpn_"))), "дубли")


def test_change_net_in_place():
    """Подсеть, IPv6 и порт меняются без переустановки правил."""
    r = router()
    r.run(RUN["install"], ["", ""])
    r.run(RUN["install"], ["2", "2", "10.50.0.0/30", "3", "5", "9000", "", ""])
    eq(r.t["/interface/veth"][0]["address"], "10.50.0.2/30")
    assert "gateway6" not in r.t["/interface/veth"][0]
    eq([a["address"] for a in r.rows("/ip/address", interface="veth-awg31")], ["10.50.0.1/30"])
    eq((r.t["/ipv6/address"], r.t["/ipv6/route"], r.t["/ipv6/firewall/mangle"]), ([], [], []))
    eq(r.rows("/ip/firewall/nat", comment="awg31_nat")[0]["src-address"], "10.50.0.2")


def test_veth_gateway6():
    """IPv6 выключен: шлюз прежней установки снимается любым из двух способов, а «!gateway6» — ошибка разбора."""
    for keeps in (False, True):
        r = router()
        r.run(RUN["install"], ["", ""])
        assert text(r.t["/interface/veth"][0]["gateway6"])
        r.veth_keeps_gw6 = keeps
        r.run(RUN["install"], ["2", "3", "", ""])
        assert "gateway6" not in r.t["/interface/veth"][0]
        assert "WARNING: IPv6 gateway" not in "\n".join(r.out)
    fails(router(), ':put "a"; /interface/veth/set [find name="x"] !gateway6', "syntax error")


def test_image_is_checked_before_upgrade():
    """Нового образа в реестре нет: старый контейнер остаётся работать."""
    r = router()
    r.run(RUN["install"], ["", ""])
    old = dict(r.t["/container"][0])
    for bad in ("missing", "down"):
        r.missing_tags, r.registry_down = ({VER}, False) if bad == "missing" else (set(), True)
        fails(r, ":global AWG31UPGRADE true\n" + RUN["install-container"], "Nothing was changed")
        eq(dict(r.t["/container"][0]), old, bad)
    r.run(":global AWG31NOCHECK true\n:global AWG31UPGRADE true\n" + RUN["install-container"])
    r.registry_down = False
    r.out.clear()
    assert "is in the registry" in r.run(":global AWG31NOCHECK false\n:global AWG31UPGRADE true\n" + RUN["install-container"])


def test_router_setup_is_verified():
    """Скрипт от контейнера выполняется, только если сошлась контрольная сумма."""
    r = router()
    r.served = ':put "PWNED"\n'
    out = r.run(RUN["install"], ["", ""])
    assert "was NOT applied" in out and "PWNED" not in out, out
    eq((comments(r), r.file("awg31-router-setup.rsc")), ([], None))
    r = router()
    assert "checksum is correct" in r.run(RUN["install"], ["", ""]) and comments(r)
    # RouterOS без sha512 в :convert: без явного согласия скрипт не выполняется
    r = router()
    r.can_hash = False
    out = r.run(RUN["install"], ["", ""])
    assert "cannot check the checksum" in out and "AWG31NOSUM" in out, out
    eq((comments(r), r.file("awg31-router-setup.rsc")), ([], None))
    assert "without the checksum" in r.run(":global AWG31NOSUM true\n" + RUN["install"], ["1", ""]) and comments(r)


def test_privileged_is_told_as_it_is():
    """AWG31PRIVILEGED false не снимает права с готового контейнера: об этом сказано."""
    r = router()
    r.run(RUN["install"], ["", ""])
    priv = lambda: norm(r.t["/container"][0].get("privileged", False))
    eq(priv(), "yes")
    out = r.run(":global AWG31PRIVILEGED false\n" + RUN["install-container"])
    assert "still has privileged=yes" in out and priv() == "yes", out
    r.t["/container"][0]["privileged"] = False
    r.out.clear()
    out = r.run(":global AWG31PRIVILEGED false\n" + RUN["install-container"])
    assert "still has" not in out and "privileged mode is off" in out, out


def state(r):
    """Все таблицы роутера без служебных номеров и журнала."""
    return {m: sorted(repr(sorted((k, text(v)) for k, v in row.items() if k != ".id" and text(v) not in ("", "false", "none"))) for row in rows)
            for m, rows in r.t.items() if m not in ("/log", "/system/script/environment")}


def console(r):
    """То, что добавляют команды со страницы «RouterOS» и сама консоль."""
    r.run('/user/group/add name=awg31 policy=read,write,api,rest-api; /user/add name=awg31 group=awg31; /certificate/add name=awg31-www; '
          '/ip/service/set [find name=www-ssl] certificate=awg31-www address=192.168.253.2/32 disabled=no; '
          '/ip/dns/static/add name=youtube.com type=FWD forward-to=192.168.253.2 comment="awg31 dns"; '
          '/ip/firewall/address-list/add list=awg31 address=8.8.8.8; /ip/firewall/address-list/add list=awg31-dev address=192.168.88.10 comment="awg31 device"')


def test_remove_leaves_no_traces():
    """Полное удаление: роутер такой же, как до установки."""
    r = router()
    r.put_file("check.rsc", "# my own script")
    r.t["/interface/list"].clear()  # WAN и LAN создаст установка
    before = state(r)
    r.run(RUN["install"], ["", ""])
    console(r)
    r.put_file("uninstall.rsc", RUN["uninstall"])
    fails(r, RUN["install"], "Nothing was changed", ["3", "y", "2", "delete"])
    assert comments(r)
    out = r.run(RUN["install"], ["3", "y", "2", "DELETE"])
    assert "removed completely" in out and "check.rsc is not ours" in out, out
    after = state(r)
    eq({k: v for k, v in after.items() if v != before[k]}, {k: v for k, v in before.items() if v != after[k]}, "следы")
    eq([v["name"] for v in r.t["/system/script/environment"] if v["name"].startswith("AWG31")], [])


def test_remove_other_list():
    """В консоли вписан другой список: записи контейнера уходят и оттуда, чужие остаются."""
    for how in ("1", "2"):
        r = router()
        r.run(RUN["install"], ["", ""])
        r.run('/ip/firewall/address-list/add list=other address=8.8.8.8 comment="awg31 rule"; /ip/firewall/address-list/add list=other-dev address=192.168.88.10 comment="awg31 device"; '
              '/ip/firewall/address-list/add list=other address=9.9.9.9 comment="mine"')
        r.run(RUN["install"], ["3", "y", how] + (["DELETE"] if how == "2" else []))
        eq([(x["list"], text(x["address"])) for x in r.t["/ip/firewall/address-list"]], [("other", "9.9.9.9")], how)


def test_remove_keeps_what_others_use():
    """Чужая маркировка и чужое правило со списком: fasttrack и наша запись в списке остаются, об этом сказано."""
    r = router()
    r.run(RUN["install"], ["", ""])
    r.run('/ip/firewall/mangle/add chain=forward action=mark-connection new-connection-mark=x comment="mine"; '
          '/interface/list/member/remove [find list="WAN"]; /interface/list/member/add list="WAN" interface="ether1" comment="awg31: default route interface"; '
          '/ip/firewall/nat/add chain=srcnat action=masquerade out-interface-list="WAN" comment="mine"')
    out = r.run(":global AWG31PURGE true\n" + RUN["uninstall"])
    assert "fasttrack rule" in out and "interface list WAN" in out, out
    assert r.rows("/interface/list/member", list="WAN")
    # без AWG31PURGE записи FWD всё равно уходят: контейнера, на который они ведут, больше нет
    r = router()
    r.run(RUN["install"], ["", ""])
    console(r)
    r.run(RUN["install"], ["3", "y", "1"])
    eq((r.t["/ip/dns/static"], len(r.t["/user"])), ([], 1))


def test_ram():
    """Образ в оперативной памяти: после перезагрузки возвращается сам, данные на флеше."""
    r = router(hdd=20, flash=True)
    out = r.run(RUN["install"], ["1", "1", "1", "2", "", ""])
    assert "Not enough space there" in out
    c = r.t["/container"][0]
    eq((c["root-dir"], norm(c["start-on-boot"])), ("awg31ram/awg31/root", "no"))
    eq(sorted(m["src"] for m in r.t["/container/mounts"]), ["awg31ram/cache", "flash/awg31/data"])
    assert r.file("flash/awg31-install.rsc")
    r.reboot()
    c = r.t["/container"][0]
    eq((c["state"], c["lost"], c["root-dir"]), ("running", False, "awg31ram/awg31/root"))
    eq(sorted(m["src"] for m in r.t["/container/mounts"]), ["awg31ram/cache", "flash/awg31/data"])
    eq(len(comments(r)), len(set((x) for x in enumerate(comments(r)))))
    r.run(RUN["install"], ["3", "y", "2", "DELETE"])
    eq(r.t["/system/scheduler"], [])


def test_ram_too_small():
    r = router(hdd=20, ram=120)
    out = r.run(RUN["install"], ["1", "2", "1", "", "q"])
    assert "Not enough space there" in out and not r.t["/container"]


def test_prepare_router():
    """Нет ни пакета, ни режима: человек нажимает кнопку один раз, дальше всё само."""
    r = router(pkg=False, mode=False)
    r.run(RUN["install"], ["12", "vpn_", "", ""])
    eq(r.reboots, 2)
    eq(r.t["/container"][0]["state"], "running")
    eq([x for x in comments(r) if not x.startswith("vpn_")], [])
    eq(r.t["/system/scheduler"], [])


def test_package_only():
    r = router(pkg=False)
    r.run(RUN["install"], ["", "", "y"])
    eq((r.reboots, r.t["/container"][0]["state"]), (1, "running"))


def test_package_never_installs():
    """Пакет не ставится: роутер не перезагружается по кругу."""
    r = router(pkg=False)
    r.pkg_ready = "broken"
    r.run(RUN["install"], ["", "", "y"])
    eq(r.reboots, 1)
    eq(r.t["/system/scheduler"], [])
    assert any("did not install" in x["message"] for x in r.t["/log"])


def test_button_not_pressed():
    r = router(mode=False)
    r.confirm = False
    out = r.run(RUN["install"], ["", ""])
    assert "Not confirmed" in out and not r.t["/container"] and r.t["/system/scheduler"]


DOH = "https://cloudflare-dns.com/dns-query"


def dns_rules(r):
    return [(text(x["comment"]), norm(x.get("disabled", False))) for x in r.t["/ip/firewall/nat"] if "dns_" in text(x["comment"])]


def test_home_dns():
    """Клиенты спрашивают роутер: их запросы идут в контейнер только при живом VPN, /ip/dns не меняется."""
    r = router()
    d = r.single["/ip/dns"]
    d["use-doh-server"] = DOH
    r.add("/ip/dhcp-server/network", {"address": "192.168.88.0/24", "gateway": "192.168.88.1", "dns-server": ["192.168.88.1"]})
    r.add("/ip/firewall/nat", {"chain": "dstnat", "action": "redirect", "protocol": "udp", "dst-port": "53", "comment": "mine"})
    r.add("/interface/list/member", {"list": "WAN", "interface": "ether1"})
    same = lambda: eq((text(d["servers"]), d["use-doh-server"]), ("8.8.8.8;77.88.8.8", DOH), "/ip/dns")
    out = r.run(RUN["install"], ["8", "2", "", ""])
    assert "see 8" in out and "2 fits" in out
    eq(dns_rules(r), [("awg31_dns_tcp", "yes"), ("awg31_dns_udp", "yes")], "до подключения VPN")
    n = r.t["/ip/firewall/nat"][0]
    eq((n["dst-address-type"], n["in-interface-list"], text(n["to-addresses"]), text(n["src-address"])), ("local", "!WAN", "192.168.253.2", "!192.168.253.2"))
    eq(len([x for x in r.t["/ip/firewall/filter"] if "dns_in_" in text(x["comment"])]), 2)
    r.vpn(True)
    eq({x[1] for x in dns_rules(r)}, {"no"}, "VPN работает")
    same()
    r.run(RUN["install"], ["1", ""])
    eq((len(dns_rules(r)), len(r.rows("/tool/netwatch", comment="awg31_homedns"))), (2, 1), "обновление не дублирует")
    r.vpn(False)
    eq({x[1] for x in dns_rules(r)}, {"yes"}, "VPN упал")
    same()
    r.run(RUN["install"], ["2", "8", "1", "", ""])
    eq((dns_rules(r), r.rows("/tool/netwatch", comment="awg31_homedns"), [x for x in r.t["/ip/firewall/filter"] if "dns_" in text(x["comment"])]), ([], [], []), "выключили в меню")
    r.run(RUN["install"], ["2", "8", "2", "", ""])
    r.run(RUN["install"], ["3", "y", "1"])
    eq((comments(r), r.rows("/tool/netwatch")), ([], []), "после удаления")
    same()


def test_home_dns_adguard():
    """Дома отдельный DNS: на роутере ничего не появляется, меню подсказывает вариант 1 и что вписать."""
    r = router()
    r.add("/ip/dhcp-server/network", {"address": "192.168.88.0/24", "gateway": "192.168.88.1", "dns-server": ["192.168.88.5"]})
    out = r.run(RUN["install"], ["8", "", "", ""])
    assert "your devices ask 192.168.88.5" in out and "1 fits" in out and "set its upstream to 192.168.253.2" in out
    eq((dns_rules(r), r.rows("/tool/netwatch", comment="awg31_homedns")), ([], []))


def test_home_dns_needs_wan():
    """Список WAN пуст и маршрута по умолчанию нет: правило отвечало бы интернету, поэтому не ставится."""
    r = router()
    r.t["/ip/route"].clear()
    out = r.run(RUN["install"], ["8", "2", "", ""])
    assert "home DNS is not set up" in out
    eq(dns_rules(r), [])


def test_home_dns_after_0_10_0():
    """0.10.0 переключала /ip/dns: обновление возвращает серверы и DoH, а выбранное потом руками не трогает."""
    for cur, want in (("192.168.253.2", ("9.9.9.9", DOH)), ("1.0.0.1", ("1.0.0.1", ""))):
        r = router()
        r.run(RUN["install"], ["", ""])
        d = r.single["/ip/dns"]
        s = r.t["/system/script"][0]
        s["source"] = s["source"].replace('set AWG31HOMEDNS "off"', 'set AWG31HOMEDNS "on"').replace('set AWG31DNS "127.0.0.1"', 'set AWG31DNS "1.1.1.1"')
        assert '"on"' in s["source"]
        d["servers"] = type(d["servers"])([type(d["servers"][0])(cur)])
        r.add("/tool/netwatch", {"type": "http-get", "host": "192.168.253.2", "port": 8081, "comment": "awg31_dns",
                                 "up-script": '/ip/dns/set use-doh-server="" servers=192.168.253.2', "down-script": f'/ip/dns/set servers="9.9.9.9" use-doh-server="{DOH}"'})
        r.run(RUN["install"], ["1", ""])
        eq((text(d["servers"]), d["use-doh-server"]), want)
        eq((r.rows("/tool/netwatch", comment="awg31_dns"), dns_rules(r), text(r.t["/container"][0]["dns"])), ([], [], "1.1.1.1"))


def test_firewall_api():
    """REST и BGP роутера открыты контейнеру выше правил, которые режут вход."""
    r = router()
    r.add("/ip/firewall/filter", {"chain": "input", "action": "drop", "in-interface-list": "!LAN", "comment": "mine"})
    r.run(RUN["install"], ["", ""])
    r.run(RUN["install"], ["1", ""])
    f = [text(x["comment"]) for x in r.t["/ip/firewall/filter"]]
    eq(f.count("awg31_api"), 1)
    assert f.index("awg31_api") < f.index("mine")
    r.add("/routing/rule", {"action": "lookup", "table": "awg31-bgp", "comment": "awg31_bgp"})
    r.add("/routing/bgp/connection", {"name": "awg31"})
    r.run(RUN["install"], ["3", "y", "1"])
    eq((r.t["/routing/rule"], r.t["/routing/bgp/connection"], comments(r)), ([], [], []))


def test_offline_changes_nothing():
    r = router()
    r.online = False
    before = {m: list(r.t[m]) for m in r.t if m != "/system/script/environment"}
    fails(r, RUN["install"], "Nothing was changed", ["", ""])
    eq({m: r.t[m] for m in before}, before)


def test_check():
    """check.rsc: ничего не меняет, на исправном роутере нет FAIL, поломки называет."""
    def result(r):
        before = {m: [dict(x) for x in r.t[m]] for m in r.t}
        n = len(r.out)
        r.run(RUN["check"])
        eq({m: r.t[m] for m in r.t}, before, "проверка изменила роутер")
        return "\n".join(r.out[n:])

    r = router()
    r.run(RUN["install"], ["", ""])
    out = result(r)
    assert "interface list LAN is empty" in out and "port 8081 does not answer" in out and "www-ssl is off" in out, out
    r.add("/interface/list/member", {"list": "LAN", "interface": "bridge"})
    r.rows("/ip/service")[0]["disabled"] = False
    r.vpn(True)
    r.t["/ip/firewall/mangle"].insert(0, {".id": "*dummy", "dynamic": True, "action": "passthrough", "chain": "prerouting"})
    out = result(r)
    assert "Result: 0 fail, 0 warning, 0 not checked" in out, out
    eq(r.g, {}, "переменные")
    m, saved = "/ip/firewall/mangle", {k: [dict(x) for x in r.t[k]] for k in r.t}

    def broken(word, change):
        for k in saved:
            r.t[k] = [dict(x) for x in saved[k]]
        change()
        out = result(r)
        assert "[FAIL]" in out and word in out, f"{word}:\n{out}"

    broken("mangle rules missing: mark_dev mark_all", lambda: r.t.update({m: [x for x in r.t[m] if not text(x.get("comment")).startswith(("awg31_mark_dev", "awg31_mark_all"))]}))
    broken("wrong order", lambda: r.t[m].reverse())
    broken("disabled: route", lambda: r.rows(m, comment="awg31_route")[0].update(disabled=True))
    broken("list WAN is empty", lambda: r.t.update({"/interface/list/member": []}))
    broken("must not be in the list WAN", lambda: r.add("/interface/list/member", {"list": "WAN", "interface": "veth-awg31"}))
    broken("active: 0", lambda: r.rows("/ip/route", comment="awg31_default")[0].update(active=False))
    broken("fasttrack takes", lambda: r.rows("/ip/firewall/filter", action="fasttrack-connection")[0].pop("connection-mark"))
    broken("missing or disabled: nat", lambda: r.rows("/ip/firewall/nat", comment="awg31_nat")[0].update(disabled=True))
    broken("list awg31-local is incomplete", lambda: r.t.update({"/ip/firewall/address-list": []}))
    broken("is not running", lambda: r.t["/container"][0].update(state="stopped"))
    broken("not found -> run install.rsc", lambda: r.t.update({"/container": []}))
    fails(router(pkg=False), RUN["check"], "container package is not installed")

    r = router()  # свои имена из меню
    r.run(':global AWG31NAME "vpn"\n:global AWG31TABLE "tt"\n:global AWG31PREFIX "x_"\n:global AWG31LIST "my-vpn"\n' + RUN["install"], ["", ""])
    r.add("/interface/list/member", {"list": "LAN", "interface": "bridge"})
    out = result(r)
    assert "Result: 0 fail" in out and "container vpn is running" in out and "my-vpn-dev 0" in out, out


PLANNED = FW + ["/tool/netwatch", "/routing/table", "/interface/veth", "/ip/address", "/ipv6/address", "/system/script", "/system/scheduler", "/disk", "/interface/list/member"]


def kept_promise(r, what):
    """Обещанное в плане и случившееся на роутере — одно и то же."""
    def rows(t, m):
        out = {}
        for x in t[m]:
            key = text(x.get("comment") if m in FW or m == "/tool/netwatch" else x.get("name") or x.get("slot") or x.get("interface"))
            if m == "/interface/list/member":
                key = f"{x['list']}: {x['interface']}"
            key = "fasttrack" if x.get("action") == "fasttrack-connection" else key
            if key not in ("", "mine", "bridge"):
                out[key] = {k: text(v) for k, v in x.items() if text(v) not in ("", "false") and k not in (".id", "source", "disabled", "up-script", "down-script", "tmpfs-max-size")}
        return out

    said, gone = {"+": set(), "~": set()}, {}
    for line in r.plan["all"]:
        sign, rest = line[0], line[2:].split(None, 1)
        if rest[0] in PLANNED:
            if sign == "-":
                n = [w for w in rest[1].replace(",", "").split() if w.isdigit()]
                gone[rest[0]] = gone.get(rest[0], 0) + (int(n[0]) if n else 1)
            elif sign != "=":
                said[sign].add((rest[0], rest[1].split("  ")[0].split(",")[0]))
    done, lost = {"+": set(), "~": set()}, {}
    for m in PLANNED:
        a, b = rows(r.before, m), rows(r.t, m)
        done["+"] |= {(m, k) for k in b if k not in a}
        done["~"] |= {(m, k) for k in b if k in a and a[k] != b[k]}
        if set(a) - set(b):
            lost[m] = len(set(a) - set(b))
    eq((said, gone), (done, lost), what)
    n = {k: sum(l[0] == c for l in r.plan["all"]) for k, c in (("nadd", "+"), ("nchange", "~"), ("nremove", "-"), ("nsame", "="))}
    eq({k: r.plan[k] for k in n}, n, what)


def test_plan():
    """Список изменений перед установкой совпадает с тем, что потом происходит."""
    for v6 in (True, False):
        r = router(v6=v6)
        out = r.run(RUN["install"], ["", "d", ""])
        kept_promise(r, "новая установка")
        assert "+ /ip/firewall/mangle         awg31_mark_conn" in out and r.plan["nremove"] == 0, out
        steps = [("обновление", ["1", ""]), ("ничего не поменяли", ["2", "", ""]), ("весь трафик", ["2", "6", "2", "", ""]), ("обратно", ["2", "6", "1", "", ""]),
                 ("DNS дома", ["2", "8", "2", "", ""]), ("DNS дома, другие интерфейсы", ["2", "7", "LAN", "", ""]), ("обновление с DNS", ["1", ""]),
                 ("DNS не трогать", ["2", "8", "1", "7", "any", "", ""]), ("подсеть и порт", ["2", "2", "10.50.0.0/30", "5", "9000", "", ""]), ("список", ["2", "7", "!WAN", "", ""])]
        if v6:
            steps.append(("IPv6 выключен", ["2", "3", "", ""]))
        for what, answers in steps:
            r.run(RUN["install"], answers)
            kept_promise(r, what)
            if what in ("обновление", "ничего не поменяли"):
                eq((r.plan["nadd"], r.plan["nchange"], r.plan["nremove"]), (1, 0, 1), what + ": меняется только образ")
            if what == "подсеть и порт":
                assert "UI_LISTEN: :8443 -> :9000" in "\n".join(r.plan["all"])
    # смена имён: старого не остаётся, всё новое обещано
    r.run(RUN["install"], ["2", "12", "vpn_", "11", "t2", "", ""])
    said = {tuple(l[2:].split(None, 1)) for l in r.plan["all"] if l[0] == "+"}
    eq({(m, text(x["comment"])) for m in FW + ["/tool/netwatch"] for x in r.t[m] if text(x.get("comment")).startswith("vpn_")} - said, set(), "новые имена")
    assert "with the old names" in "\n".join(r.plan["all"])
    eq((r.g, r.file("awg31-plan.rsc")), ({}, None), "за планом убрано")


def test_plan_quit():
    """Отказ после просмотра ничего не меняет, а без plan.rsc установка всё равно возможна."""
    r = router()
    r.run(RUN["install"], ["", ""])
    r.out.clear()
    before = state(r)
    out = r.run(RUN["install"], ["1", "d", "q"])
    assert "WHAT WILL CHANGE" in out and "Bye" in out
    eq(state(r), before)
    eq([k for k in r.g if "PLAN" in k], [], "переменные плана")


def off(r):
    """Выключенные правила; «direct» выключено и при работающем VPN, его включает Netwatch."""
    return [text(x["comment"]) for m in ("/ip/firewall/mangle", "/ipv6/firewall/mangle") for x in r.t[m] if norm(x.get("disabled", False)) == "yes" and not text(x["comment"]).endswith("direct")]


def undo_objects(r):
    return [x["name"] for m in ("/system/script", "/system/scheduler") for x in r.t[m] if x["name"] in ("awg31-undo", "awg31-rules-on")]


def test_undo():
    """Нет ответа 5 минут — правила выключены, а свои правила пользователя целы; обратно — одной командой."""
    r = router()
    r.run(RUN["install"], ["", ""])
    eq((off(r), undo_objects(r)), ([], []), "ответили y")

    def silent():
        r.wait()
        assert r.t["/ip/firewall/mangle"] and all(norm(x.get("disabled", False)) == "yes" for x in r.t["/ip/firewall/mangle"] if x["comment"] != "mine")
        return "y"
    # ответ пришёл поздно: правила уже выключены, y включает их снова
    r.keep = silent
    assert "were already turned off" in r.run(RUN["install"], ["1", ""])
    eq((off(r), undo_objects(r)), ([], []), "поздний y")
    # n — выключить сразу
    r.keep = "n"
    r.add("/ip/dns/static", {"name": "a.b", "type": "FWD", "comment": "awg31 dns"})
    r.run(RUN["install"], ["1", ""])
    eq(len(off(r)), 12, "n")
    eq((norm(r.t["/ip/dns/static"][0]["disabled"]), norm(r.rows("/ip/firewall/mangle", comment="mine")[0].get("disabled", False)), r.t["/container"][0]["state"]), ("yes", "no", "running"))
    assert any("are turned off. Traffic" in x["message"] for x in r.t["/log"])
    assert "awg31-rules-on" in r.run(RUN["check"])
    # следующая установка видит это и включает правила
    r.keep = "y"
    r.run(RUN["install"], ["1", ""])
    assert "rules are turned off now" in "\n".join(r.plan["all"])
    eq((off(r), undo_objects(r)), ([], []), "после обновления")
    # руками, и полное удаление после автоотмены
    r.keep = "n"
    r.run(RUN["install"], ["1", ""])
    r.run("/system/script/run awg31-rules-on")
    eq((off(r), undo_objects(r)), ([], []), "awg31-rules-on")
    r.run(RUN["install"], ["1", ""])
    r.run(RUN["install"], ["3", "y", "2", "DELETE"])
    eq((undo_objects(r), comments(r)), ([], []), "удаление")


NAMES = ["9", "vpn", "10", "vpn-sites", "11", "tunnel", "12", "AWG: "]


def test_own_names():
    """Свои имена: контейнер их знает, автоотмена трогает свои правила, тексты называют их."""
    r = router()
    r.keep = "n"
    r.run(RUN["install"], NAMES + ["8", "2", "", ""])
    e = env(r)
    eq((e["ROUTER_CONTAINER"], e["ROUTER_LIST"], e["ROUTER_PREFIX"], e["ROUTER_TABLE"]), ("vpn", "vpn-sites", "AWG: ", "tunnel"))
    eq(len(off(r)), 12, "n")
    assert all(x.startswith("AWG: ") for x in off(r))
    out = "\n".join(r.out)
    assert 'the rules "AWG: ..." are turned off' in out and "rules of awg31" not in out, out
    assert any('"AWG: ..."' in x["message"] for x in r.t["/log"])
    assert '"AWG: ..." were turned off' in r.run(RUN["check"])
    r.keep = "y"
    r.run(RUN["install"], ["1", ""])
    eq((off(r), undo_objects(r)), ([], []))
    r.run(RUN["install"], ["1", ""])
    kept_promise(r, "обновление со своими именами")
    eq((r.plan["nadd"], r.plan["nchange"], r.plan["nremove"]), (1, 0, 1))
    # список переименовали: контейнер узнаёт новый
    r.run(RUN["install"], ["2", "10", "other", "", ""])
    eq(env(r)["ROUTER_LIST"], "other")
    r = router()
    r.run(RUN["install"], ["", ""])
    eq([env(r)["ROUTER_" + k] for k in ("CONTAINER", "LIST", "PREFIX", "TABLE")], ["awg31", "awg31", "awg31_", "awg31"])


def test_undo_switch():
    """Переключатель в консоли: выключен — ни вопроса, ни планировщика; спрашиваем по нынешнему адресу и порту."""
    r = router()
    r.run(RUN["install"], NAMES + ["2", "10.99.0.0/29", "5", "9443", "", ""])
    eq(r.undo_asked, 0, "первая установка: спрашивать некого")

    def questions(answers, pre=""):
        n = len(r.asked)
        r.out.clear()
        r.run(pre + RUN["install"], answers)
        eq(undo_objects(r), [])
        return len([a for a in r.asked[n:] if "Keep" in a[0]]), "Automatic undo is off" in "\n".join(r.out)

    r.undo = "off"
    eq(questions(["2", "2", "10.50.0.0/30", "5", "9000", "9", "vpn2", "", ""]), (0, True), "меняем адрес, порт и имя")
    eq(questions(["1", ""]), (0, True))
    eq(questions(["1", ""], ":global AWG31NOUNDO false\n"), (1, False), "переменная важнее")
    r.undo = "on"
    eq(questions(["1", ""]), (1, False))
    r.undo = "off"
    r.t["/container"][0]["state"] = "stopped"
    eq(questions(["1", ""]), (1, False), "контейнер молчит — автоотмена есть")
    r.undo = "<html>"
    eq(questions(["1", ""]), (1, False), "непонятный ответ")


def test_undo_wan_and_dns():
    """Запись в пустом списке WAN и перехват DNS тоже выключаются: на них могли сработать чужие правила."""
    r = router()
    r.keep = "n"
    r.run(RUN["install"], ["8", "2", "", ""])
    m = r.rows("/interface/list/member", list="WAN")[0]
    eq(norm(m["disabled"]), "yes")
    r.vpn(True)
    eq({x[1] for x in dns_rules(r)}, {"yes"}, "проба выключена и DNS не включает")
    r.run("/system/script/run awg31-rules-on")
    eq((norm(m["disabled"]), off(r)), ("no", []))
    r.vpn(True)
    eq({x[1] for x in dns_rules(r)}, {"no"})


def test_direct_without_vpn():
    """Правило «напрямую» включает Netwatch, пока нет туннеля; после автоотмены оно само не остаётся включённым."""
    for own in ([], NAMES):
        r = router()
        r.run(RUN["install"], own + ["", ""])
        pfx, lst, tbl = ("AWG: ", "vpn-sites", "tunnel") if own else ("awg31_", "awg31", "awg31")
        rule = lambda: norm(r.rows("/ip/firewall/mangle", comment=pfx + "direct")[0].get("disabled", False))
        fwd = lambda: [norm(x.get("disabled", False)) for x in r.t["/ip/dns/static"]]
        conns = lambda: [x["connection-mark"] for x in r.t["/ip/firewall/connection"]]
        eq(rule(), "yes", "сразу после установки")
        r.add("/ip/dns/static", {"name": "a.b", "type": "FWD", "comment": "awg31 dns"})
        r.add("/ip/dns/static", {"name": "my.lan", "type": "FWD", "comment": "mine"})
        for k in (tbl, "other"):
            r.add("/ip/firewall/connection", {"connection-mark": k})
        r.vpn(False)
        eq((rule(), fwd(), conns()), ("no", ["no", "no"], [tbl, "other"]), "список пуст: ничего не меняется")
        r.vpn(True)
        add = lambda k, a: r.add("/ip/firewall/address-list", {"list": lst + k, "address": a, "comment": "awg31 direct"})
        add("-direct", "192.168.88.20")
        r.vpn(False)
        eq((rule(), fwd(), conns()), ("no", ["no", "no"], ["other"]), "одно устройство")
        r.vpn(True)
        eq(rule(), "yes", "VPN вернулся")
        add("-direct", "0.0.0.0/1")
        add("-direct", "128.0.0.0/1")
        r.vpn(False)
        eq(fwd(), ["yes", "no"], "напрямую все: имена узнаёт роутер")
        r.vpn(True)
        eq(fwd(), ["no", "no"])
        add("-hold", "192.168.88.30")
        r.vpn(False)
        eq(fwd(), ["no", "no"], "кого-то надо блокировать")
        r.vpn(True)
        # автоотмена и обратно: правило «напрямую» не остаётся включённым
        r.keep = "n"
        r.run(RUN["install"], ["1", ""])
        r.run("/system/script/run awg31-rules-on")
        eq((rule(), off(r)), ("yes", []), "awg31-rules-on")
        r.keep = "y"
        r.run(RUN["install"], ["1", ""])
        eq((r.plan["nadd"], r.plan["nchange"], len(r.rows("/tool/netwatch", comment=pfx + "direct"))), (1, 0, 1), "обновление")
        r.run(RUN["install"], ["3", "y", "2", "DELETE"])
        eq((r.rows("/tool/netwatch"), [x["list"] for x in r.t["/ip/firewall/address-list"] if x["list"].startswith(lst)]), ([], []), "удаление")


def test_bgp_stop():
    """Правило режима BGP: поля, свои имена, повторная установка, автоотмена и удаление."""
    for own in ([], NAMES):
        r = router()
        r.run(RUN["install"], own + ["", ""])
        pfx, lst = ("AWG: ", "vpn-sites") if own else ("awg31_", "awg31")
        rule = lambda: r.rows("/ip/firewall/filter", comment=pfx + "bgp_stop")
        x = rule()[0]
        eq([text(x[k]) for k in ("chain", "action", "src-address", "out-interface-list", "dst-address-list", "src-address-list")],
           ["forward", "drop", "!" + text(r.rows("/ip/firewall/filter", comment=pfx + "no_wan")[0]["dst-address"]), "WAN", lst + "-bgp", "!" + lst + "-direct"])
        x["dst-address-list"] = "old"
        r.add("/ip/firewall/address-list", {"list": lst + "-bgp", "address": "8.8.8.8", "comment": "awg31 static"})
        r.run(RUN["install"], ["1", ""])
        assert any("bgp_stop" in p and "dst-address-list: old" in p for p in r.plan["all"]), r.plan["all"]
        eq((len(rule()), text(rule()[0]["dst-address-list"])), (1, lst + "-bgp"), "повторная установка")
        r.keep = "n"
        r.run(RUN["install"], ["1", ""])
        eq(norm(rule()[0]["disabled"]), "yes", "автоотмена")
        r.run("/system/script/run awg31-rules-on")
        eq(norm(rule()[0]["disabled"]), "no", "awg31-rules-on")
        r.run(RUN["install"], ["3", "y", "2", "DELETE"])
        eq((rule(), [a for a in r.t["/ip/firewall/address-list"] if a["list"].startswith(lst)]), ([], []), "удаление")


def test_undo_off_and_failed():
    """AWG31NOUNDO — без вопроса; неудачная установка (образа нет) автоотмену не взводит."""
    r = router()
    r.run(":global AWG31NOUNDO true\n" + RUN["install"], ["", ""])
    eq([a for a in r.asked if "Keep" in a[0]], [])
    eq(undo_objects(r), [])
    r = router()
    r.run(RUN["install"], ["", ""])
    r.missing_tags = {VER}
    fails(r, RUN["install"], "Nothing was changed", ["1", ""])
    eq((off(r), r.t["/system/scheduler"]), ([], []))


def test_refuse():
    fails(router(arch="mipsbe"), RUN["install"], "cannot run containers")
    fails(router(ros="7.19.4 (stable)"), RUN["install"], "too old")
    r = router()
    r.run(RUN["install"], ["", "q", "q"])
    eq(r.t["/container"], [])


def test_disk_preferred():
    r = router()
    r.add("/disk", {"slot": "usb1", "type": "hardware", "free": 9 << 30})
    r.run(RUN["install"], ["1", "3", "", ""])
    eq(r.t["/container"][0]["root-dir"], "usb1/awg31/root")
    assert "CACHE_DIR" not in env(r)


def test_busy_default_net():
    r = router()
    r.add("/ip/address", {"address": "192.168.253.1/24", "interface": "vlan5", "disabled": False})
    r.run(RUN["install"], ["", ""])
    eq(r.rows("/ip/address", interface="veth-awg31")[0]["address"], "172.31.253.1/30")


def main():
    bad = 0
    for name, fn in list(globals().items()):
        if not name.startswith("test_") or (len(sys.argv) > 1 and name not in sys.argv[1:]):
            continue
        try:
            fn()
            print("OK  ", name)
        except Exception as e:  # noqa: BLE001
            bad += 1
            print("FAIL", name, "-", type(e).__name__, e)
            if len(sys.argv) > 1:
                traceback.print_exc()
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
