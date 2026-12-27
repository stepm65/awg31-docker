#!/usr/bin/env python3
"""Собирает static/topics.js: перечень категорий Loyalsoldier и runetfreedom, разложенный по темам.

  curl -LO https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat …
  python3 -I scripts/gen-geo-topics.py loyalsoldier/geosite.dat loyalsoldier/geoip.dat runetfreedom/geosite.dat runetfreedom/geoip.dat

В самих базах тем нет, это сплошной список. Тема сервиса определяется по сборным категориям той же
базы: всё, что целиком входит в category-games, — «Игры». Перечень нужен окну выбора, пока база не
скачана; после скачивания показывается то, что в ней есть на самом деле.
"""
import json
import pathlib
import sys

OUT = pathlib.Path(__file__).resolve().parent.parent / "internal/web/static/topics.js"

# тема, русское и английское название, значок, сборные категории (первая — «Вся тема»)
TOPICS = [
    ("russia", "Россия", "Russia", "globe", []),
    ("ai", "Нейросети", "AI", "tp_ai", ["category-ai-!cn", "category-ai-ru"]),
    ("video", "Видео и музыка", "Video and music", "tp_video", ["category-entertainment", "category-entertainment-ru", "category-emby", "category-acg"]),
    ("socials", "Соцсети", "Social networks", "tp_socials", ["category-social-media-!cn", "category-forums", "category-forums-ru"]),
    ("messengers", "Мессенджеры", "Messengers", "tp_messengers", ["category-communication", "category-voip"]),
    ("games", "Игры", "Games", "tp_games", ["category-games", "category-game-platforms-download"]),
    ("news", "Новости", "News", "tp_news", ["category-media", "category-media-ru", "category-tech-media", "category-tech-media-ru"]),
    ("shop", "Покупки", "Shopping", "tp_shop", ["category-ecommerce", "category-ecommerce-ru", "category-retail-ru", "category-travel-ru"]),
    ("finance", "Финансы", "Finance", "tp_finance", ["category-finance", "category-cryptocurrency", "category-bank-ru"]),
    ("education", "Учёба", "Education", "tp_education", ["category-scholar-!cn", "category-education-ru", "category-web-archive"]),
    ("tools", "Разработка", "Development", "tp_tools", ["category-dev", "category-container", "category-browser-!cn"]),
    ("hosting", "Облака и CDN", "Clouds and CDN", "tp_hosting", ["category-cdn-!cn", "category-netdisk-!cn", "category-ddns", "category-cas"]),
    ("sec", "Защита и VPN", "Security and VPN", "shield", ["category-vpnservices", "category-anticensorship", "category-antivirus", "category-password-management", "category-proxy-tunnels", "category-doh", "category-remote-control"]),
    ("ads", "Реклама и трекеры", "Ads and trackers", "tag", []),
    ("corp", "Компании", "Companies", "layers", ["category-companies", "category-orgs"]),
    ("china", "Китай", "China", "globe", []),
    ("porn", "Для взрослых", "Adult", "porn", ["category-porn"]),
    ("countries", "Страны (по IP)", "Countries (by IP)", "globe", []),
    ("cats", "Готовые подборки", "Ready-made sets", "tag", []),
    ("other", "Остальные", "Everything else", "more", []),
]
# Темы, у которых первая сборная категория не описывает тему целиком («Вся тема» была бы неправдой).
NO_WHOLE = {"hosting", "sec", "corp"}
# Порядок определения темы: от узкой к широкой.
PRIORITY = ["ai", "messengers", "socials", "games", "video", "news", "tools", "hosting", "sec", "finance", "shop", "education", "porn", "corp"]

# Понятные названия: тег → русское, английское, пояснение. Порядок — как в окне.
RUSSIA = [
    ("ru-blocked", "Заблокировано в России", "Blocked in Russia", "Самое нужное для обхода", "What you need most to get around blocking"),
    ("ru-available-only-inside", "Открывается только из России", "Opens only from Russia", "Для правила «Напрямую»", "For a \"Direct\" rule"),
    ("category-ru", "Все российские сайты", "All Russian sites", "", ""),
    ("category-gov-ru", "Госуслуги и госсайты", "Government sites", "", ""),
    ("category-bank-ru", "Банки", "Banks", "", ""),
    ("category-media-ru", "СМИ", "Media", "", ""),
    ("category-media-ru-blocked", "СМИ, заблокированные", "Media, blocked", "", ""),
    ("category-ecommerce-ru", "Магазины", "Online shops", "", ""),
    ("category-retail-ru", "Торговые сети", "Retail chains", "", ""),
    ("category-entertainment-ru", "Кино и развлечения", "Films and entertainment", "", ""),
    ("category-medicine-ru", "Медицина", "Healthcare", "", ""),
    ("category-travel-ru", "Поездки", "Travel", "", ""),
    ("category-education-ru", "Учёба", "Education", "", ""),
    ("category-tech-media-ru", "Сайты о технике", "Tech media", "", ""),
    ("category-forums-ru", "Форумы", "Forums", "", ""),
    ("category-ai-ru", "Российские нейросети", "Russian AI", "", ""),
    ("category-betting-ru", "Ставки", "Betting", "", ""),
    ("antifilter-download", "Список «Антифильтр»", "Antifilter list", "", ""),
    ("antifilter-download-community", "«Антифильтр», от сообщества", "Antifilter, community", "", ""),
    ("refilter", "Список Re:filter", "Re:filter list", "", ""),
    ("re-filter", "Адреса Re:filter", "Re:filter addresses", "", ""),
    ("ru-blocked-community", "Заблокированные адреса, от сообщества", "Blocked addresses, community", "", ""),
    ("whitelist", "Сайты из белого списка", "Allowlisted sites", "", ""),
    ("ru-whitelist", "Адреса из белого списка", "Allowlisted addresses", "", ""),
]
ADS = [
    ("category-ads-all", "Вся реклама", "All ads", "", ""),
    ("category-ads", "Реклама, короткий список", "Ads, the short list", "", ""),
    ("category-ads-and-telemetry", "Реклама и телеметрия", "Ads and telemetry", "", ""),
    ("category-telemetry", "Телеметрия", "Telemetry", "", ""),
    ("win-spy", "Телеметрия Windows", "Windows telemetry", "", ""),
]
# Больше, чем контейнер берёт в память (maxEntry в internal/geo/stream.go): в окне выбора не показываются.
MAX_ENTRY = 32 << 20

MANUAL = {"cloudfront": "hosting", "ddos-guard": "hosting", "tor": "sec", "cn-without-bgp": "china", "cn": "china", "gfw": "china", "greatfire": "china", "china-list": "china"}


HIDDEN = set()


def varint(b, i):
    n = s = 0
    while True:
        c = b[i]
        i += 1
        n |= (c & 127) << s
        s += 7
        if c < 128:
            return n, i


def fields(b):
    i = 0
    while i < len(b):
        k, i = varint(b, i)
        if k & 7 == 2:
            n, i = varint(b, i)
            yield k >> 3, b[i:i + n]
            i += n
        elif k & 7 == 0:
            v, i = varint(b, i)
            yield k >> 3, v
        else:
            raise SystemExit("неизвестный формат базы")


def load(path, sites):
    out = {}
    for _, entry in fields(pathlib.Path(path).read_bytes()):
        code, items = "", set()
        for n, v in fields(entry):
            if n == 1:
                code = v.decode().lower()
            elif n == 2 and sites:
                items |= {bytes(x) for k, x in fields(v) if k == 2}
        out[code] = items
        if len(entry) > MAX_ENTRY:
            HIDDEN.add(code)
    return out


def main():
    if len(sys.argv) != 5:
        raise SystemExit(__doc__)
    ls, li, rs, ri = (load(p, i % 2 == 0) for i, p in enumerate(sys.argv[1:]))
    doms = {**ls, **rs}
    named = {t[0]: k for k, rows in (("russia", RUSSIA), ("ads", ADS)) for t in rows}
    cats = {t[0]: t[4] for t in TOPICS}
    whole = {k: c[0] for k, c in cats.items() if c and k not in NO_WHOLE}
    topic, part = {}, {}
    cn = doms["cn"] | doms.get("geolocation-cn", set())
    for tag in sorted((set(doms) | set(li) | set(ri)) - HIDDEN):
        d = doms.get(tag, set())
        if tag in named:
            topic[tag] = named[tag]
        elif tag in whole.values():
            topic[tag] = next(k for k, v in whole.items() if v == tag)
        elif tag in MANUAL:
            topic[tag] = MANUAL[tag]
        elif tag not in doms and len(tag) == 2:
            topic[tag] = "countries"
        elif tag.endswith("-cn") and not tag.endswith("!cn"):
            topic[tag] = "china"
        elif tag.startswith(("category-", "geolocation-", "tld-")) or tag == "private":
            topic[tag] = "cats"
        else:
            t = next((k for k in PRIORITY if d and any(d <= doms.get(c, set()) for c in cats[k])), None)
            if t is None and d:
                t = "russia" if d <= doms["category-ru"] else "ads" if d <= doms["category-ads-all"] else "china" if d <= cn else None
            topic[tag] = t or "other"
            part[tag] = t in whole and d <= doms[whole[t]]
    tags = {k: [[], []] for k in cats}
    for tag, k in topic.items():
        if tag not in whole.values() and tag in doms:
            tags[k][0 if part.get(tag) else 1].append(tag)
    names = {}
    for ru in RUSSIA + ADS:
        n = len(doms.get(ru[0], ()))
        names[ru[0]] = [ru[1], ru[2], ru[3], ru[4], n if n < 1000 else round(n, -2 if n < 10000 else -3)]
    both = lambda a, b: " ".join(sorted(set(a) & set(b)))
    minus = lambda a, b: " ".join(sorted(set(a) - set(b)))
    data = {
        "topics": [[k, ru, en, ic] for k, ru, en, ic, _ in TOPICS],
        "whole": whole,
        "tags": {k: [" ".join(a), " ".join(b)] for k, (a, b) in tags.items() if a or b},
        "names": names,
        "manual": {t: k for t, k in MANUAL.items() if t not in doms},
        "hidden": sorted(HIDDEN),
        "only": {"loyalsoldier": minus(ls, rs), "runetfreedom": minus(rs, ls)},
        "ip": {"both": both(li, ri), "loyalsoldier": minus(li, ri), "runetfreedom": minus(ri, li)},
    }
    OUT.write_text('"use strict";\n// Создано scripts/gen-geo-topics.py. Не править руками.\nwindow.AWG_TOPICS = '
                   + json.dumps(data, ensure_ascii=False, separators=(",", ":")) + ";\n", encoding="utf-8")
    print({k: [len(a), len(b)] for k, (a, b) in tags.items()}, OUT.stat().st_size)


main()
