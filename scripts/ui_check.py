#!/usr/bin/env python3
"""Проверка веб-консоли в настоящем браузере: собирает awgd, поднимает его с подставными awg, ip и
роутером, проходит мастер первой настройки и обходит все страницы на разной ширине, на двух языках и в
двух темах. Ищет то, что глазами легко пропустить: прилипшие и перекрытые элементы, текст за краем,
слабый контраст, прокрутку вбок, ошибки JS и CSP.

  python3 scripts/ui_check.py [--shots каталог] [--only 390,1300]

Нужны Go, openssl, Google Chrome и «pip install playwright». Роутер и интернет не нужны.
"""
import argparse, base64, json, os, re, shutil, signal, socket, ssl, subprocess, sys, tempfile, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parent.parent
USER, PASSWORD = "admin", "ui-check-password-1"  # только для этого стенда

# (ширина, язык, тема)
VIEWS = [(390, "ru", "dark"), (390, "en", "light"), (820, "ru", "light"), (1300, "ru", "dark"), (1440, "en", "light"), (1920, "en", "dark"), (2560, "ru", "dark")]
PAGES = ["/", "/start", "/profiles", "/new", "/p/%s", "/p/%s/config", "/p/%s/sub", "/groups", "/failover", "/policy", "/devices", "/lists/geo", "/lists/extra", "/lists/bgp",
         "/lists/dns", "/trace", "/monitor", "/usage", "/map", "/router/state", "/router/connect", "/router/sync", "/router/setup", "/maintenance", "/backup", "/notify", "/log", "/access"]
LONG = "vps-frankfurt-1"

CONF = """[Interface]
PrivateKey = %s
Address = 10.8.0.2/32

[Peer]
PublicKey = %s
Endpoint = 203.0.113.10:51820
AllowedIPs = 0.0.0.0/0
"""

AUDIT = r"""()=>{const P=c=>{const m=c.match(/[\d.]+/g).map(Number);if(c.startsWith('color('))return[m[0]*255,m[1]*255,m[2]*255,m[3]??1];return[m[0],m[1],m[2],m[3]??1]};
const L=c=>{const f=c.slice(0,3).map(v=>{v/=255;return v<=.03928?v/12.92:((v+.055)/1.055)**2.4});return .2126*f[0]+.7152*f[1]+.0722*f[2]};
const bgOf=e=>{const st=[];for(let x=e;x;x=x.parentElement){const c=P(getComputedStyle(x).backgroundColor);if(c[3]>0){st.push(c);if(c[3]>=1)break}}let b=[255,255,255];for(const c of st.reverse())b=b.map((v,i)=>v*(1-c[3])+c[i]*c[3]);return b};
const scrolls=e=>{for(let x=e;x&&x!==document.body;x=x.parentElement)if(/auto|scroll/.test(getComputedStyle(x).overflowX))return true;return false};
const out={};const add=(k,e,x)=>{const n=k+' '+e.tagName.toLowerCase()+'.'+(e.className.baseVal??e.className)+' "'+(e.textContent||'').trim().slice(0,24)+'" '+x;out[k+(e.className.baseVal??e.className)+e.tagName]=n};
for(const e of document.querySelectorAll('body *')){if(!e.getClientRects().length||e.closest('svg,.sr-only,.tm-node.is-dim,[hidden]'))continue;const s=getComputedStyle(e);const own=[...e.childNodes].some(n=>n.nodeType==3&&n.data.trim());
 if(own&&!e.closest(':disabled')){let op=1;for(let x=e;x;x=x.parentElement)op*=+getComputedStyle(x).opacity;const b=bgOf(e),f=P(s.color);const a=f[3]*op;const fc=f.slice(0,3).map((v,i)=>v*a+b[i]*(1-a));const l1=L(fc),l2=L(b);const r=(Math.max(l1,l2)+.05)/(Math.min(l1,l2)+.05);const big=parseFloat(s.fontSize)>=24||(parseFloat(s.fontSize)>=18.6&&+s.fontWeight>=700);if(r<(big?3:4.5))add('CONTRAST',e,r.toFixed(2)+' '+s.color+' on '+b.map(Math.round))}
 const r=e.getBoundingClientRect();if(own&&r.right>innerWidth+1&&!scrolls(e))add('OUT',e,Math.round(r.right));
 if(own&&e.closest('.wz')&&s.textOverflow=='ellipsis'&&e.scrollWidth>e.clientWidth)add('CUT',e,e.scrollWidth+'>'+e.clientWidth);
 if(own&&s.overflow=='visible'&&e.scrollWidth>e.clientWidth+2&&e.clientWidth>0&&s.display!='inline')add('SPILL',e,e.scrollWidth+'>'+e.clientWidth)}
for(const g of document.querySelectorAll('.sankey-svg .node')){const nb=g.querySelector('.nb');if(!nb)continue;const b=P(getComputedStyle(nb).fill).slice(0,3);for(const x of g.querySelectorAll('text')){const f=P(getComputedStyle(x).fill).slice(0,3);const r=(Math.max(L(f),L(b))+.05)/(Math.min(L(f),L(b))+.05);if(r<4.5)add('SVG',x,r.toFixed(2))}}
for(const e of document.querySelectorAll('.tbl-form input[type=text]'))if(e.getClientRects().length&&e.value&&e.scrollWidth>e.clientWidth+1)add('INPUT-CUT',e,e.value+' '+e.scrollWidth+'>'+e.clientWidth);
const cv=document.createElement('canvas').getContext('2d');for(const e of document.querySelectorAll('.dev-table select'))if(e.getClientRects().length&&e.selectedOptions[0]){const q=getComputedStyle(e);cv.font=q.fontWeight+' '+q.fontSize+' '+q.fontFamily;const w=cv.measureText(e.selectedOptions[0].text).width+parseFloat(q.paddingLeft)+parseFloat(q.paddingRight);if(w>e.clientWidth+1)add('SELECT-CUT',e,e.selectedOptions[0].text+' '+Math.round(w)+'>'+e.clientWidth)}
return Object.values(out)}"""

GAPS = r"""()=>{
 const vis=e=>e.checkVisibility({visibilityProperty:true,opacityProperty:true})&&e.getClientRects().length&&!e.closest('.sr-only,.row-menu-list,.rt-devpop-list');
 const root=document.querySelector('dialog[open]')||document.querySelector('.main');
 const boxy=e=>{if(e.closest('svg'))return false;const s=getComputedStyle(e),t=e.tagName;if(/^(BUTTON|INPUT|SELECT|TEXTAREA|IMG)$/.test(t)||e.matches('.btn,.pill,.flash'))return true;
   const b=[s.borderTopWidth,s.borderBottomWidth,s.borderLeftWidth].every(x=>parseFloat(x)>0)&&s.borderTopStyle!='none'; return b;};
 const text=e=>[...e.childNodes].some(n=>n.nodeType==3&&n.data.trim())&&!e.closest('button,a.btn,select,.pill');
 const SKIP='.sr-only,.toast,thead,tr,.period,.tc-ch,.filter-chips,.tabs,.rail,.tc-seg,.pk-sec,.svc-tile,.ov-conn,.ov-list,.tm-board,.win-seg,.seg,.tchart-seg,.dev-kind-sel,.svc-tile,.log-list,.sidebar,.search,.sub-bar,.kpi-spark,.hero-dots';
 const all=[...root.querySelectorAll('*')].filter(e=>vis(e)&&!e.closest('option')&&(boxy(e)||text(e)));
 const R=new Map(all.map(e=>{let r=e.getBoundingClientRect();if(!boxy(e)){const g=document.createRange();g.selectNodeContents(e);r=g.getBoundingClientRect()}const c=e.closest('.pk-form,.pk-list,.pk-nav,.table-scroll,.tm-pan,.tm-side');if(c&&c!==e){const q=c.getBoundingClientRect();const T=Math.max(r.top,q.top),B=Math.min(r.bottom,q.bottom),L=Math.max(r.left,q.left),G=Math.min(r.right,q.right);r={top:T,bottom:B,left:L,right:G,width:G-L,height:B-T}}return[e,r]}));
 const res={};const nm=e=>e.tagName.toLowerCase()+(e.className&&e.className.baseVal===undefined&&e.className?'.'+[...e.classList].join('.'):'')+' "'+(e.textContent||e.placeholder||'').trim().slice(0,22)+'"';
 for(const a of all){if(!boxy(a)||a.closest(SKIP))continue;const ra=R.get(a);if(ra.width<8||ra.height<8)continue;
  for(const b of all){if(a===b||a.contains(b)||b.contains(a)||b.closest(SKIP)||(boxy(b)&&a.compareDocumentPosition(b)&2))continue;const rb=R.get(b);if(rb.width<2||rb.height<2)continue;
   const ox=Math.min(ra.right,rb.right)-Math.max(ra.left,rb.left),oy=Math.min(ra.bottom,rb.bottom)-Math.max(ra.top,rb.top);
   const gv=Math.max(ra.top,rb.top)-Math.min(ra.bottom,rb.bottom),gh=Math.max(ra.left,rb.left)-Math.min(ra.right,rb.right);
   let bad=ox>4&&oy>4?'OVERLAP':ox>4&&gv<(boxy(b)?7.5:5)?'VGAP '+gv.toFixed(1):oy>4&&gh<5.5?'HGAP '+gh.toFixed(1):0;
   if(bad&&a.closest('.save-bar')!==b.closest('.save-bar'))bad=0;
   if(bad)res[a.className+'|'+b.className+'|'+b.tagName]=bad+'  '+nm(a)+'  ~  '+nm(b);}}

 const lines=[...root.querySelectorAll('*')].filter(e=>vis(e)&&!e.closest('svg,.log-list,.tabs')&&parseFloat(getComputedStyle(e).borderTopWidth)>0&&getComputedStyle(e).borderTopStyle!='none'&&!boxy(e)).map(e=>[e,e.getBoundingClientRect()]);
 for(const [e,r] of lines)for(const b of all){if(e.contains(b)||b.contains(e)||b.closest('.pk-list,.pk-nav,.pk-form')||e.matches('footer'))continue;const q=R.get(b);if(q.width<2||q.height<2)continue;const ox=Math.min(r.right,q.right)-Math.max(r.left,q.left);const g=r.top-q.bottom;if(ox>4&&g<6&&g>-q.height+1)res['L'+e.className+b.className+b.tagName]='LINE '+g.toFixed(1)+'  '+nm(b)+'  above  '+nm(e)}
 return Object.values(res)}"""


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class Router(BaseHTTPRequestHandler):
    """Подставной RouterOS REST: пользователь awg31, списки адресов в памяти."""
    protocol_version, tables, n, password = "HTTP/1.1", {}, 0, None

    def log_message(self, *a):
        pass

    def reply(self, code, body):
        data = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def handle_rest(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or "{}")
        want = "Basic " + base64.b64encode(("awg31:%s" % Router.password).encode()).decode()
        if self.headers.get("Authorization") != want:
            return self.reply(401, {"error": 401, "message": "Unauthorized"})
        path = self.path[len("/rest"):]
        if path == "/system/identity":
            return self.reply(200, {"name": "hAP"})
        if path == "/system/resource":
            return self.reply(200, {"version": "7.21", "architecture-name": "arm64", "board-name": "hAP ax^3"})
        if path.endswith("/print"):
            q = [x.split("=", 1) for x in body.get(".query", [])]
            return self.reply(200, [r for r in list(Router.tables.get(path[:-6], {}).values()) if all(r.get(k) == v for k, v in q)])
        if path.endswith("/move"):
            t = Router.tables[path[:-5]]
            row = t.pop(body["numbers"])
            Router.tables[path[:-5]] = {k: v for i, x in t.items() for k, v in (([(row[".id"], row)] if i == body["destination"] else []) + [(i, x)])}
            return self.reply(200, [])
        if self.command == "PATCH":
            table, _, rid = path.rpartition("/")
            Router.tables[table][rid].update(body)
            return self.reply(200, {})
        if self.command == "PUT":
            body.pop("place-before", None)
            Router.n += 1
            body[".id"] = "*%X" % Router.n
            Router.tables.setdefault(path, {})[body[".id"]] = body
            return self.reply(200, body)
        table, _, rid = path.rpartition("/")
        if self.command == "DELETE":
            Router.tables.get(table, {}).pop(rid, None)
        return self.reply(200, {})

    do_GET = do_PUT = do_POST = do_DELETE = do_PATCH = handle_rest


def broken_router():
    """Правила из router-setup.rsc, с которыми что-то случилось: одно выключено, маршрута нет, чужие мешают."""
    def put(path, *rows):
        for row in rows:
            Router.n += 1
            row[".id"] = "*%X" % Router.n
            Router.tables.setdefault(path, {})[row[".id"]] = row

    def rule(name, chain, action, **kw):
        return {"comment": name, "chain": chain, "action": action, **{k.replace("_", "-"): v for k, v in kw.items()}}

    def pre(name, action, **kw):
        return rule(name, "prerouting", action, **kw)
    mark = dict(new_connection_mark="awg31", connection_mark="no-mark", connection_state="new", dst_address_type="!local", passthrough="true")
    route = dict(connection_mark="awg31", new_routing_mark="awg31", passthrough="false")
    ip, veth, local = "192.168.253.2", "veth-awg31", "!awg31-local"
    put("/ip/firewall/mangle", pre("Рабочий VPN: почта и телефония", "accept"), pre("awg31_accept_veth", "accept", in_interface=veth), pre("awg31_accept_container", "accept", src_address=ip),
        pre("awg31_mark_conn", "mark-connection", dst_address_list="awg31", disabled="true", **mark), pre("awg31_mark_dev", "mark-connection", src_address_list="awg31-dev", dst_address_list=local, **mark),
        pre("awg31_mark_all", "mark-connection", src_address_list="awg31-all", dst_address_list=local, in_interface_list="LAN", **mark), pre("awg31_back", "accept", connection_mark="awg31", in_interface_list="WAN"),
        pre("awg31_hold", "mark-routing", src_address_list="awg31-hold", **route), pre("awg31_direct", "accept", connection_mark="awg31", src_address_list="awg31-direct", disabled="true"), pre("awg31_route", "mark-routing", **route))
    put("/ip/firewall/nat", rule("awg31_nat", "srcnat", "masquerade", src_address=ip, out_interface_list="WAN"))
    put("/ip/firewall/filter", rule("awg31_no_wan", "forward", "drop", dst_address=ip, connection_state="new", in_interface_list="ISP"), rule("awg31_bgp_stop", "forward", "drop", src_address="!" + ip, out_interface_list="WAN", dst_address_list="awg31-bgp", src_address_list="!awg31-direct"), rule("awg31_icmp", "input", "accept", in_interface=veth, protocol="icmp"),
        rule("awg31_out", "forward", "accept", in_interface=veth, out_interface_list="WAN"), rule("awg31_api", "input", "accept", in_interface=veth, src_address=ip, protocol="tcp", dst_port="443,179"),
        rule("defconf: fasttrack", "forward", "fasttrack-connection"))
    put("/ip/route", {"comment": "awg31_default", "gateway": ip, "dst-address": "0.0.0.0/0", "routing-table": "awg31"})
    put("/tool/netwatch", {"comment": "awg31_direct", "status": "up", "type": "http-get", "host": ip, "port": "8081",
        "up-script": '/ip/firewall/mangle/disable [find comment="awg31_direct"]', "down-script": '/ip/firewall/mangle/enable [find comment="awg31_direct"]'})
    put("/interface/veth", {"name": "veth-awg31", "address": "192.168.253.2/30"})
    put("/interface/list/member", {"list": "WAN", "interface": "ether1"}, {"list": "LAN", "interface": "bridge"})
    put("/ip/firewall/address-list", *({"list": "awg31-local", "address": a} for a in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16", "224.0.0.0/4", "127.0.0.0/8")))


def start_router(tmp):
    crt, key = tmp / "r.crt", tmp / "r.key"
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "2", "-subj", "/CN=router", "-keyout", key, "-out", crt], check=True, capture_output=True)
    srv = ThreadingHTTPServer(("127.0.0.1", 0), Router)
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.load_cert_chain(crt, key)
    srv.socket = ctx.wrap_socket(srv.socket, server_side=True)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv.server_address[1]


FAKES = {
    "awg": """#!/bin/bash
if [ "$2" = interfaces ]; then ls @T@/up 2>/dev/null | tr '\\n' ' '; echo; exit; fi
printf 'PRIV\\tPUB\\t51820\\toff\\nAbCdEfGhIjKlMnOpQrStUvWxYz0123456789abcdefg=\\t(none)\\t203.0.113.10:51820\\t0.0.0.0/0\\t%s\\t1840000000\\t212000000\\t25\\n' $(($(date +%s)-34))
""",
    "awg-quick": """#!/bin/bash
mkdir -p @T@/up; n=$(basename "$2" .conf)
[ "$1" = up ] && touch @T@/up/$n || rm -f @T@/up/$n
""",
    "ip": """#!/bin/bash
case "$*" in
  *"route show default"*) echo "default via 192.168.253.1 dev eth0";;
  *"addr show"*) echo "2: eth0    inet 192.168.253.2/24 scope global eth0";;
esac
""",
    "iptables": "#!/bin/bash\nexit 0\n",
    "ip6tables": "#!/bin/bash\nexit 0\n",
}


class Stand:
    def __init__(self, tmp):
        self.tmp, self.port = tmp, free_port()
        fake = tmp / "bin"
        fake.mkdir()
        for name, text in FAKES.items():
            (fake / name).write_text(text.replace("@T@", str(tmp)))
            (fake / name).chmod(0o755)
        # собирается то же, что попадёт в образ: скрипты консоли без комментариев и отступов
        src = tmp / "src"
        src.mkdir()
        for name in ("cmd", "internal", "routeros"):
            shutil.copytree(ROOT / name, src / name)
        for name in ("go.mod", "VERSION"):
            shutil.copy(ROOT / name, src / name)
        subprocess.run(["sh", ROOT / "scripts/slim-static.sh", src / "internal/web/static"], check=True)
        subprocess.run(["go", "build", "-o", tmp / "awgd", "./cmd/awgd"], cwd=src, check=True)
        env = dict(os.environ, PATH=f"{fake}:{os.environ['PATH']}", DATA_DIR=str(tmp / "data"), RUN_DIR=str(tmp / "run"), UI_LISTEN=f"127.0.0.1:{self.port}", UI_TLS="off",
                   AWG_BIN=str(fake / "awg"), AWG_QUICK_BIN=str(fake / "awg-quick"), AWG_LAN_IFACE="eth0", DNS_LISTEN=f"127.0.0.1:{free_port()}", HEALTH_LISTEN=f"127.0.0.1:{free_port()}")
        env.pop("ADMIN_PASSWORD", None)
        self.log = tmp / "awgd.log"
        self.proc = subprocess.Popen([tmp / "awgd"], env=env, stdout=self.log.open("w"), stderr=subprocess.STDOUT)
        for _ in range(100):
            m = re.search(r"SETUP TOKEN\): (\S+)", self.log.read_text())
            if m:
                self.token = m.group(1)
                try:
                    socket.create_connection(("127.0.0.1", self.port), 0.2).close()
                    return
                except OSError:
                    pass
            time.sleep(0.1)
        raise SystemExit("awgd не запустился:\n" + self.log.read_text())

    def stop(self):
        self.proc.send_signal(signal.SIGTERM)
        self.proc.wait(20)


class Checker:
    def __init__(self, shots):
        self.shots, self.found, self.seen, self.errors = shots, [], set(), []

    def watch(self, page):
        page.on("pageerror", lambda e: self.errors.append("JS " + str(e)))
        # отказы сервера (4xx) браузер тоже пишет в консоль: их проверяют тесты на Go
        page.on("console", lambda m: m.type == "error" and "Failed to load resource" not in m.text and self.errors.append(m.text))

    def look(self, page, where, width):
        page.set_viewport_size({"width": width, "height": 900})
        tall = page.evaluate("document.documentElement.scrollHeight")
        page.set_viewport_size({"width": width, "height": min(max(tall, 900), 4000)})
        page.wait_for_timeout(120)
        bad = page.evaluate(AUDIT) + page.evaluate(GAPS)
        if page.evaluate("document.documentElement.scrollWidth > innerWidth"):
            bad.append("WIDE страница прокручивается вбок")
        if page.locator(".main .loading:visible").count():
            bad.append("LOADING страница не дождалась данных")
        bad += self.errors
        self.errors.clear()
        for x in bad:
            if x not in self.seen:
                self.seen.add(x)
                self.found.append((where, x))
                print(f"  {where}: {x}", flush=True)
        if self.shots:
            page.screenshot(path=str(self.shots / (re.sub(r"\W+", "_", where).strip("_") + ".png")))


def expect(ok, text):
    if not ok:
        raise SystemExit("ОШИБКА: " + text)


def until(page, js, seconds=15):
    """wait_for_function здесь не годится: CSP консоли запрещает eval на странице."""
    for _ in range(seconds * 5):
        if page.evaluate(js):
            return
        page.wait_for_timeout(200)
    raise SystemExit("ОШИБКА: не дождались: " + js)


def wizard(page, check, stand, router_port):
    """Первый вход и мастер: путь человека с пустым контейнером."""
    page.goto(f"http://127.0.0.1:{stand.port}/")
    page.fill("#au-token", stand.token)
    page.fill("#au-user", USER)
    page.fill("#au-pw", PASSWORD)
    page.fill("#au-rep", PASSWORD)
    page.click("button[type=submit]")
    page.wait_for_selector(".wz")
    expect(page.evaluate("location.hash") == "#/start", "мастер не открылся сам после первого входа")
    check.look(page, "мастер 1 подписка", 1300)
    page.click("#wz-next")
    page.wait_for_selector(".wz .flash.error")
    page.click(".picks .pick:nth-child(2)")
    key = base64.b64encode(os.urandom(32)).decode()
    page.set_input_files("#wz-file", {"name": LONG + ".conf", "mimeType": "text/plain", "buffer": (CONF % (key, key)).encode()})
    until(page, "document.querySelector('#wz-conf').value.includes('PrivateKey')")
    expect(page.input_value("#wz-name") == LONG, "имя профиля не взято из имени файла")
    page.wait_for_timeout(6000)  # фоновое обновление не должно стереть введённое
    expect("PrivateKey" in page.input_value("#wz-conf"), "введённый конфиг пропал при обновлении страницы")
    check.look(page, "мастер 1 файл", 1300)
    page.click("#wz-next")
    page.wait_for_selector(".wz-goals")
    page.click(".wz-goals .pick:nth-child(1)")
    for topic in ("youtube", "messengers"):
        page.click(f'.wz-topics [data-key="{topic}"]')
    page.wait_for_timeout(5500)
    expect(page.locator('.wz-topics [aria-pressed="true"]').count() == 2, "отмеченные темы сбросились")
    check.look(page, "мастер 2", 1300)
    page.click("#wz-next")
    page.wait_for_selector("#wz-cmd")
    cmd = page.inner_text("#wz-cmd")
    Router.password = re.search(r'password="([^"]+)"', cmd).group(1)
    expect("router-setup.rsc" in cmd and "/ip/dns" not in cmd, "команды для роутера неполные или меняют IP -> DNS")
    page.fill("#wz-host", "https://127.0.0.1:1")
    page.click("#wz-next")
    page.wait_for_selector(".wz .flash.error")
    check.look(page, "мастер 3 ошибка", 1300)
    page.fill("#wz-host", f"https://127.0.0.1:{router_port}")
    page.click("#wz-next")
    page.wait_for_selector(".wz-steps li:nth-child(4).is-cur", timeout=20000)
    until(page, "[...document.querySelectorAll('.wz-checks li.is-ok')].length >= 2", 30)
    check.look(page, "мастер 4", 1300)
    v = page.evaluate("api('GET','/api/router')")
    expect(v["settings"]["pin_sha256"].startswith("sha256//") and not v["settings"].get("insecure"), "отпечаток сертификата роутера не сохранён")
    pol = page.evaluate("api('GET','/api/policy')")["settings"]
    expect(pol["enabled"] and pol["default_action"] == "direct" and "PROXY geoip:iplist:youtube" in pol["rules"], "правила не сохранены: " + pol["rules"])
    page.click("#wz-next")
    until(page, "location.hash === '#/'")


def inbound(page, check):
    """Доступ через туннель: три переключателя, интернет через дом — только вместе с домашней сетью."""
    state = "api('GET','/api/status').then(x => x.profiles.map(p => [p.inbound, p.inbound_console, p.inbound_net]))"

    def flip(name, on):
        page.click(name)
        until(page, f"document.querySelector('{name}').checked === {on} && !document.querySelector('#pf-in').disabled")

    page.evaluate("location.hash = '/p/" + LONG + "'")
    page.wait_for_selector("#pf-in")
    expect(page.is_disabled("#pf-inet"), "интернет через дом предложен закрытому туннелю")
    flip("#pf-in", "true")
    expect(page.evaluate(state) == [[True, False, False]], "вместе с домом открылась консоль")
    flip("#pf-inet", "true")
    flip("#pf-con", "true")
    expect(page.evaluate(state) == [[True, True, True]], "доступ не открылся")
    check.look(page, "туннель доступ открыт", 1300)
    flip("#pf-in", "false")
    expect(page.evaluate(state) == [[False, True, False]], "интернет через дом остался без домашней сети")
    flip("#pf-con", "false")
    flip("#pf-in", "true")


WHY = [("dns", "ok", "dnsOk", {"ip": "203.0.113.80", "n": 2}), ("rule", "ok", "ruleProxy", {"rule": "YouTube", "by": "geosite:iplist:youtube"}),
       ("list", "bad", "listLimit", {"ip": "203.0.113.80", "list": "awg31", "dropped": 1204, "limit": 5000}), ("tunnel", "ok", "tunOk", {"name": LONG, "hs": 34, "ms": 86}),
       ("site", "ok", "siteOk", {"via": LONG, "ms": 86, "ip": "203.0.113.80", "port": 443}), ("device", "skip", "devNo", {})]


def why(page, check, where, width):
    """Разбор пути: настоящий запрос по адресу и готовый ответ, где обрыв на роутере."""
    checks = [{"id": i, "state": s, "key": k, "args": a} for i, s, k, a in WHY]
    answer = {"query": "www.youtube.com", "action": "PROXY", "matched_by": "geosite:iplist:youtube", "rule": "YouTube", "steps": [], "exit": {"kind": "tunnel", "name": LONG}, "checks": checks}
    page.route("**/api/policy/why", lambda r: r.fulfill(json=answer))
    page.fill("#tt-q", "www.youtube.com")
    page.click(".trace-form button")
    page.wait_for_selector(".why")
    expect(page.locator(".why .is-bad .btn").count() == 1, "у обрыва нет кнопки исправления")
    check.look(page, where + " обрыв", width)
    page.unroute("**/api/policy/why")
    if width == 1300:
        page.fill("#tt-q", "198.51.100.7")
        page.click(".trace-form button")
        until(page, "!!document.querySelector('.why') && !document.querySelector('.why').innerText.includes('1 204') && !document.querySelector('.trace-form button').disabled", 40)
        expect("undefined" not in page.inner_text(".why") and "{" not in page.inner_text(".why"), "в разборе пустые места: " + page.inner_text(".why"))
        expect(page.evaluate("document.querySelector('.trace-form').getBoundingClientRect().height") < 120, "форма проверки растянута")


def report(page, check, where, width):
    """Отчёт: секретов нет, адреса и сайты скрыты."""
    page.click("#rep-show")
    page.wait_for_selector("#rep-text")
    text = page.inner_text("#rep-text")
    expect("203.0.113.10" not in text and "192.168.253" not in text and LONG in text and "geosite:iplist:youtube" in text, "отчёт: " + text[:1500])
    expect(Router.password not in text and "undefined" not in text and "NaN" not in text, "лишнее в отчёте: " + text[:1500])
    check.look(page, where + " отчёт", width)
    page.click("#rep-hide")
    until(page, "document.querySelector('#rep-text').textContent.includes('203.0.113.10')")
    expect(Router.password not in page.inner_text("#rep-text"), "пароль в отчёте")
    page.click("#rep-hide")
    page.click("#rep-show")


def backup(page, check, tmp):
    """Копия скачивается зашифрованной, а без верного пароля не восстанавливается."""
    page.evaluate("location.hash = '/backup'")
    page.wait_for_selector("#bk-p1")
    page.fill("#bk-p1", "copy password 1")
    page.fill("#bk-p2", "copy password 2")
    page.fill("#bk-me", PASSWORD)
    page.click("form:has(#bk-p1) button[type=submit]")
    page.wait_for_selector(".flash.error")
    page.fill("#bk-p2", "copy password 1")
    with page.expect_download() as d:
        page.click("form:has(#bk-p1) button[type=submit]")
    d.value.save_as(tmp / "copy.json")
    raw = (tmp / "copy.json").read_text()
    expect('"encrypted"' in raw and "PrivateKey" not in raw and Router.password not in raw, "копия не зашифрована")
    page.set_input_files("#bk-file", str(tmp / "copy.json"))
    page.wait_for_selector("#bk-rp")
    page.fill("#bk-rp", "wrong password")
    check.look(page, "копия восстановление", 1300)
    page.click("form:has(#bk-rp) button[type=submit]")
    page.wait_for_selector(".flash.error")
    page.fill("#bk-rp", "copy password 1")
    # после копии появились лишний туннель и другое правило: это видно до восстановления
    page.evaluate("""conf => api('PUT', '/api/profiles/extra', { content: conf })
      .then(() => api('GET', '/api/policy')).then(x => api('PUT', '/api/policy', { ...x.settings, rules: 'DIRECT later.example' }))""", CONF % ((base64.b64encode(bytes(range(32))).decode(),) * 2))
    page.click("#bk-check")
    page.wait_for_selector("#bk-plan")
    text = page.inner_text("#bk-plan")
    expect("Удалятся туннели: 1" in text and "extra. В копии его нет." in text and "Исчезнут: later.example." in text and "undefined" not in text and "{" not in text, "план копии: " + text)
    check.look(page, "копия план", 1300)
    page.fill("#bk-rme", "wrong password")
    page.click("#bk-go")
    page.wait_for_selector(".flash.error")
    page.fill("#bk-rme", PASSWORD)
    page.click("#bk-go")
    page.wait_for_selector("#copies", timeout=40000)
    until(page, "!S.busy", 40)
    expect(page.evaluate("api('GET','/api/status').then(x => x.profiles.length)") == 1, "профиль не восстановлен")


def sessions(browser, page, check, stand):
    """Второй вход с телефона виден в списке и завершается; один остаётся для обхода страниц."""
    def enter(ua):
        cx = browser.new_context(user_agent=ua, locale="ru-RU")
        p = cx.new_page()
        p.goto(f"http://127.0.0.1:{stand.port}/")
        p.fill("#au-user", USER)
        p.fill("#au-pw", PASSWORD)
        p.click("button[type=submit]")
        p.wait_for_selector(".sidebar")
        return cx, p

    phone, on_phone = enter("Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Mobile/15E148 Safari/604.1")
    page.evaluate("location.hash = '/access'")
    until(page, "document.querySelectorAll('#ss-list li').length === 2")
    expect("Safari, iOS" in page.inner_text("#ss-list") and page.locator("#ss-list button").count() == 1, "сеансы: " + page.inner_text("#ss-list"))
    page.click("#ss-list button")
    until(page, "document.querySelectorAll('#ss-list li').length === 1 && !S.busy")
    expect(on_phone.evaluate("fetch('/api/status').then(r => r.status)") == 401, "завершённый сеанс ещё действует")
    phone.close()
    enter("Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")[0].close()


def config_check(page, check):
    """«Проверить» у конфига: настоящий ответ сервера и все остальные ответы; при правке текста ответ исчезает."""
    conf = page.evaluate("'[Interface]\\nPrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=\\nAddress = 10.8.0.5/32\\n\\n[Peer]\\nPublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=\\nAllowedIPs = 0.0.0.0/0\\nEndpoint = 203.0.113.10:51820\\n'")
    tunnels = "api('GET','/api/status').then(x => x.profiles.map(p => p.name).join())"
    had = page.evaluate(tunnels)
    page.evaluate("location.hash = '/new'")
    page.wait_for_selector("#new-conf")
    page.fill("#new-conf", conf)
    page.click("#cfg-check")
    page.wait_for_selector(".cfg-check li", timeout=40000)
    text = page.inner_text(".cfg-check")
    expect(page.evaluate("t('tyOk')") in text and page.evaluate("t('tyNoNet')") in text and clean(text), "проверка конфига: " + text)
    expect(page.evaluate(tunnels) == had, "проверка что-то сохранила")
    check.look(page, "проверка конфига новый", 1300)
    page.fill("#new-conf", conf + "#")
    expect(page.locator(".cfg-check *").count() == 0, "ответ о прежнем тексте остался")
    page.evaluate("S.dirty = false; location.hash = '/p/' + encodeURIComponent(profiles()[0].name) + '/config'")
    page.wait_for_selector("#cfg")
    page.fill("#cfg", conf)
    host = {"endpoint": "vpn-with-a-long-name.frankfurt.example.com:51820", "took_ms": 412}
    for key, v in (("tyNet", {"state": "ok", "net": "ok", "ip": "203.0.113.7", "ping_ms": 48}), ("tyPart", {"state": "ok", "net": "part", "allowed": "10.8.0.0/24, 192.168.50.0/24"}),
                   ("tySilent", {"state": "silent"}), ("tyDns", {"state": "dns"}), ("tySame", {"state": "same", "tunnel": LONG})):
        page.unroute("**/api/config/check")
        page.route("**/api/config/check", lambda q, _r, v=v: q.fulfill(json={**host, **v}))
        page.click("#cfg-check")
        until(page, "document.querySelectorAll('.cfg-check li').length && !document.querySelector('#cfg-check').disabled")
        text = page.inner_text(".cfg-check")
        expect(page.evaluate("k => t(k, {name: '%s'})" % LONG, key) in text and clean(text) and "undefined" not in text, f"{key}: {text}")
        for width in (1300, 390):
            check.look(page, f"проверка конфига {key} {width}", width)
    page.unroute("**/api/config/check")
    page.evaluate("S.dirty = false")


def idle(browser, page, check, stand):
    """Выход при бездействии: вопрос за минуту, «Остаться», выход сам и надпись на странице входа."""
    page.evaluate("location.hash = '/access'")
    page.wait_for_selector("#idle")
    page.select_option("#idle", "15")
    until(page, "!S.busy && S.idle === 15 && S.data.idle?.left > 800")
    cx = browser.new_context(viewport={"width": 1300, "height": 900}, locale="ru-RU")
    p = cx.new_page()
    check.watch(p)
    p.goto(f"http://127.0.0.1:{stand.port}/")
    p.fill("#au-user", USER)
    p.fill("#au-pw", PASSWORD)
    p.click("button[type=submit]")
    p.wait_for_selector(".sidebar")
    left = [55]

    def status(q):
        r = q.fetch()
        q.fulfill(response=r, json={**r.json(), "idle": {"min": 15, "left": left[0]}}) if r.ok else q.fulfill(response=r)
    p.route("**/api/status", status)
    p.evaluate("S.dirty = true; refresh(true)")
    p.wait_for_selector("#idle-stay")
    text = p.inner_text("dialog[open]")
    expect("14 минут" in text and p.evaluate("t('idDirty')") in text and clean(text), "бездействие: " + text)
    for width in (1300, 390):
        check.look(p, f"бездействие {width}", width)
    left[0] = 900
    p.click("#idle-stay")
    until(p, "!document.querySelector('dialog') && !idleDlg")
    left[0] = 3
    p.evaluate("refresh(true)")
    p.wait_for_selector("#au-user", timeout=15000)
    expect(p.evaluate("t('idGone')") in p.inner_text(".auth-card") and not p.query_selector("dialog"), "страница входа: " + p.inner_text(".auth-card"))
    expect(not p.evaluate(AUDIT), "страница входа: " + str(p.evaluate(AUDIT)))
    expect(p.evaluate("fetch('/api/status').then(r => r.status)") == 401, "сеанс остался после выхода")
    cx.close()
    page.select_option("#idle", "0")
    until(page, "!S.busy && S.idle === 0 && !S.data.idle")


def copies(page, check):
    """Правило удалили и вернули из копии."""
    rules = "api('GET','/api/policy').then(x => x.settings.rules)"
    was = page.evaluate(rules)
    page.evaluate("api('GET','/api/policy').then(x => api('PUT','/api/policy',{...x.settings, rules: ''}))")
    page.evaluate("location.hash = '/backup'")
    until(page, "document.querySelector('#copies li')?.innerText.includes('Перед изменением правил')")
    page.click("#copies li:first-child button")
    page.wait_for_selector("dialog[open]")
    check.look(page, "копия вопрос", 1300)
    page.click("dialog[open] button[type=submit]")
    until(page, "!document.querySelector('dialog[open]') && !S.busy && document.querySelector('#copies li')?.innerText.includes('Перед возвратом к копии')", 40)
    expect(was and page.evaluate(rules) == was, "правила не вернулись")


PLAN = {"created": "2026-12-20T03:15:00Z", "version": "0.14.1",
        "tunnels": {"gone": ["vps-warsaw-2", LONG], "changed": [{"name": "vps-frankfurt-1", "was": "198.51.100.7:51820", "now": "203.0.113.10:51820"}, {"name": "vps-oslo-1"}],
                    "added": ["vps-riga-1"], "same": [f"vps-{i}" for i in range(9)]},
        "rules_was": "#@ YouTube | youtube\nPROXY geosite:iplist:youtube\n\n#@ Работа с очень длинным названием правила\nPROXY work.example\n\nDIRECT a.example\n",
        "rules_now": "#@ YouTube | youtube\nPROXY@LV geosite:iplist:youtube\n\n#@ Spotify\nPROXY spotify.com\n", "count_was": 3, "count_now": 2,
        "default_was": "direct", "default_now": "proxy", "enabled_was": True, "enabled_now": False,
        "devices": {"was": 6, "now": 5, "gone": ["Телевизор в гостиной"], "added": [], "changed": ["Ноутбук"]}, "groups": {"was": 1, "now": 1, "gone": [], "added": [], "changed": []},
        "changed": ["router", "schedule", "failover"], "same": ["lists", "bgp", "subs", "notify", "inbound"]}


def plans(page, check, tmp, where, width):
    """Списки изменений: из файла и из копии на роутере, со всеми видами строк."""
    page.route("**/api/backup/plan", lambda x: x.fulfill(json=PLAN))
    page.route("**/api/copies/*/plan", lambda x: x.fulfill(json=PLAN))
    page.set_input_files("#bk-file", str(tmp / "copy.json"))
    page.wait_for_selector("#bk-rp")
    page.click("#bk-check")
    page.wait_for_selector("#bk-plan")
    text = page.inner_text("#bk-plan")
    expect(page.locator("#bk-plan li").count() == 8 and "undefined" not in text and "{" not in text and "NaN" not in text, "план копии: " + text)
    check.look(page, where + " план копии", width)
    page.click(".form-actions .btn-secondary")
    page.wait_for_selector("#copies li button")
    page.click("#copies li:first-child button")
    page.wait_for_selector("dialog[open] .wz-checks")
    size = page.evaluate("(d => [d.offsetWidth, d.scrollWidth - d.clientWidth])(document.querySelector('dialog[open]'))")
    expect(size[0] <= 560 and size[1] <= 0, f"окно копии: {size}")
    check.look(page, where + " вернуть копию", width)
    page.click("dialog[open] .btn-secondary")


def undo_switch(page, check):
    """Автоотмена: переключатель сохраняется сразу, роутер видит его без входа."""
    ask = "fetch('/router-undo').then(r => r.text())"
    page.evaluate("location.hash = '/router/setup'")
    page.wait_for_selector("#un-on")
    expect(page.is_checked("#un-on") and page.evaluate(ask) == "on" and "awg31_…" in page.inner_text("#ros-undo"), "автоотмена по умолчанию")
    page.click("#un-on")
    until(page, "!S.busy && document.querySelector('#ros-undo .flash.warn') && !document.querySelector('#un-on').checked")
    expect(page.evaluate(ask) == "off", "роутер не видит выключенную автоотмену")
    page.reload()
    page.wait_for_selector("#un-on")
    expect(not page.is_checked("#un-on"), "переключатель не сохранился")
    page.evaluate("location.hash = '/backup'")
    page.wait_for_selector("#copies")


def clean(text):
    return not any(x in text for x in ("undefined", "{", "NaN", "ck_", "ckH_"))


def size_of(page):
    return page.evaluate("(d => [d.offsetWidth, d.scrollWidth - d.clientWidth])(document.querySelector('dialog[open]'))")


def router_state(page, check, where, width):
    """Проверка роутера и поведение без VPN: строки, окна команды, исправления и исключения."""
    page.click("#ck-run")
    page.wait_for_selector("#ck-fix")
    text = page.inner_text("#ros-check")
    expect(clean(text) and page.locator("#ros-check li.is-bad").count() == 2 and page.locator("#ros-check li.is-warn").count() == 3, "проверка роутера: " + text)
    page.select_option("#dn-mode", "direct")
    for _ in range(2):
        page.click("#dn-add")
        page.wait_for_selector("dialog[open] #dn-dev")
        check.look(page, where + " исключение", width)
        page.click("dialog[open] .btn-primary")
    expect(page.locator("#ros-down li").count() == 2 and clean(page.inner_text("#ros-down")), "исключения: " + page.inner_text("#ros-down"))
    check.look(page, where + " проверка", width)
    for button, name in (("#ros-check li button", "команда"), ("#ck-fix", "исправить")):
        page.click(button)
        page.wait_for_selector("dialog[open]")
        text, size = page.inner_text("dialog[open]"), size_of(page)
        expect(clean(text) and size[0] <= 560 and size[1] <= 0, f"окно «{name}»: {size} {text}")
        check.look(page, where + " " + name, width)
        page.click("dialog[open] .btn-secondary")


def router_fix(page, check):
    """Исправление меняет только наши правила; поведение без VPN сохраняется и доходит до роутера."""
    page.evaluate("location.hash = '/router/state'")
    page.click("#ck-run")
    page.click("#ck-fix")
    page.click("dialog[open] .btn-primary")
    until(page, "!S.busy && S.rck && S.rck.done.length === 2 && !document.querySelector('#ck-fix')")
    by = {x["comment"]: x for x in Router.tables["/ip/firewall/mangle"].values()}
    expect(by["awg31_mark_conn"]["disabled"] == "no" and by["awg31_direct"]["disabled"] == "true" and "disabled" not in by["Рабочий VPN: почта и телефония"], f"после исправления: {by}")
    expect(any(x["comment"] == "awg31_bh" for x in Router.tables["/ip/route"].values()), "маршрут не вернулся")
    expect(any("connection-mark" not in x for x in Router.tables["/ip/firewall/filter"].values() if x["comment"] == "defconf: fasttrack"), "чужое правило изменилось")
    page.select_option("#dn-mode", "direct")
    page.click("#dn-save")
    until(page, "!S.busy && S.ros.down.direct")
    lists = lambda: sorted(x["address"] for x in Router.tables["/ip/firewall/address-list"].values() if x["list"] == "awg31-direct")
    for _ in range(150):
        if len(lists()) == 2:
            break
        time.sleep(0.2)
    expect(lists() == ["0.0.0.0/1", "128.0.0.0/1"], f"список «напрямую»: {lists()}")


def router_stops(page, check):
    """Исправление сорвалось на полпути: видно, что сделано, что нет; удаление устройства-исключения предупреждает."""
    page.evaluate("location.hash = '/router/state'")
    page.wait_for_selector("#ck-run")
    ok = [{"id": "a", "state": "bad", "key": "ruleOff", "args": {"rule": "awg31_nat", "what": "nat"}, "change": "/ip/firewall/nat, awg31_nat: disabled: yes → no"}]
    page.route("**/api/router/check", lambda q: q.fulfill(json={"at": "2027-01-01T10:00:00Z", "checks": ok}))
    page.route("**/api/router/fix", lambda q: q.fulfill(json={"at": "2027-01-01T10:00:00Z", "checks": ok, "done": ["x"], "failed": "/ip/route, awg31_bh: + distance=254", "error_text": "RouterOS: out of space", "skipped": ["/ip/firewall/mangle: route, hold → hold, route"]}))
    page.click("#ck-run")
    page.click("#ck-fix")
    page.click("dialog[open] .btn-primary")
    page.wait_for_selector(".ck-stop")
    text = page.inner_text("#ros-check")
    expect(page.locator(".ck-stop li").count() == 2 and "out of space" in text and clean(text), "сбой исправления: " + text)
    check.look(page, "сбой исправления", page.viewport_size["width"])
    page.unroute("**/api/router/check")
    page.unroute("**/api/router/fix")
    page.evaluate("""async () => { await api('PUT', '/api/router/down', { direct: false, except: [S.dev.devices[0].id] }); S.dev = null; location.hash = '/devices'; }""")
    page.wait_for_selector(".dev-table .icon-btn:not(.dev-fate)")
    page.click(".dev-table tbody tr:first-child .icon-btn:not(.dev-fate)")
    page.wait_for_selector("dialog[open]")
    text = page.inner_text("dialog[open]")
    expect(page.evaluate("t('delDown')") in text, "удаление исключения: " + text)
    page.click("dialog[open] .btn-secondary")


def device_fate(page, check):
    """«Что будет с этим устройством»: настройка дошла, не дошла, роутер молчит; защита в режиме BGP."""
    lists = Router.tables["/ip/firewall/address-list"]
    dev = page.evaluate("S.dev.devices[0]")
    row = lambda: next((k for k, x in lists.items() if x["list"] == "awg31-direct" and x["address"] == dev["addr"]), None)
    for _ in range(100):
        if row():
            break
        time.sleep(0.2)
    expect(row(), "исключение не дошло до роутера")

    def dialog(state, css):
        page.wait_for_selector("dialog[open] li." + css)
        text, size = page.inner_text("dialog[open]"), size_of(page)
        expect(page.evaluate("t('%s')" % state) in text and clean(text) and "fn" not in text and size[1] <= 0, f"устройство, {state}: {size} {text}")
        for width in (1300, 390):
            check.look(page, f"устройство {state} {width}", width)
    page.click(".dev-table tbody tr:first-child .dev-fate")
    dialog("fr_ok", "is-ok")
    gone = lists.pop(row())
    page.click("#fate-run")
    dialog("fr_wait", "is-warn")
    page.route("**/fate", lambda q: q.fulfill(json={"now": "pick", "tunnel": "", "whole": False, "router": {"state": "err", "direct": True, "except": True, "at": "2027-01-01T10:00:00Z", "error_text": "RouterOS: timeout"}}))
    page.click("#fate-run")
    dialog("fr_err", "is-bad")
    page.unroute("**/fate")
    lists[gone[".id"]] = gone
    page.click("dialog[open] .form-actions .btn-secondary")
    page.evaluate("async () => { const s = (await api('GET', '/api/router')).settings; delete s.pass_set; window._ros = s; await api('PUT', '/api/router', { ...s, mode: 'bgp', bgp_peer: '127.0.0.1' }); await api('POST', '/api/router/sync').catch(() => {}); S.ros = null; S.rosEdit = null; location.hash = '/router/state'; }")
    # с интернетом в списке тысячи адресов: прежний список убирается, новый загружается не сразу
    until(page, "api('GET', '/api/router').then(x => !!x.status && x.status.mode === 'bgp' && !!x.status.marks && !x.status.fill)", 240)
    page.evaluate("loadRouter()")
    expect(not page.evaluate("S.ros.status.last_error"), "синхронизация BGP: " + str(page.evaluate("S.ros.status.last_error")))
    page.wait_for_selector("#ros-down li.is-ok", timeout=40000)
    text = page.inner_text("#ros-down")
    expect(page.evaluate("t('dnGuard')") in text and clean(text), "защита BGP: " + text)
    for width in (1300, 390):
        check.look(page, f"защита BGP {width}", width)
    stop = next(k for k, x in Router.tables["/ip/firewall/filter"].items() if x["comment"] == "awg31_bgp_stop")
    kept = Router.tables["/ip/firewall/filter"].pop(stop)
    page.evaluate("async () => { await api('POST', '/api/router/sync').catch(() => {}); S.ros = null; await loadRouter(); renderMain(); }")
    page.wait_for_selector("#ros-down .flash.warn")
    expect("awg31_bgp_stop" in page.inner_text("#ros-down"), "нет правила BGP: " + page.inner_text("#ros-down"))
    for width in (1300, 390):
        check.look(page, f"нет защиты BGP {width}", width)
    Router.tables["/ip/firewall/filter"][stop] = kept
    page.evaluate("async () => { await api('PUT', '/api/router', window._ros); S.ros = null; S.rosEdit = null; }")


def access_form(page, check, where, width):
    page.click("#ac-on")
    page.fill("#ac-new", "192.168.88.0/24")
    page.press("#ac-new", "Enter")
    page.fill("#ac-new", "192.168.90.15")
    page.click("#acc-panel .form-actions .btn-secondary")
    text = page.inner_text("#acc-panel")
    expect(page.locator("#acc-panel li").count() == 3 and "key=AWG_UI_ALLOW value=any" in text and clean(text), "доступ: " + text)
    check.look(page, where + " список адресов", width)


def access_save(page, check):
    page.evaluate("location.hash = '/access'")
    page.wait_for_selector("#ac-on")
    page.click("#ac-on")
    page.fill("#ac-new", "192.168.88.0/24")
    page.click("#ac-save")
    until(page, "!S.busy && S.acc.on && S.acc.addrs.join() === '127.0.0.1,192.168.88.0/24' && document.querySelectorAll('#acc-panel li').length === 2")
    page.click("#ac-on")
    page.click("#ac-save")
    until(page, "!S.busy && !S.acc.on && !document.querySelector('#acc-panel li')")


def rule_use(route):
    """Расход правил: у первого много, у второго за 30 дней ничего."""
    rows = [{"name": "Телевизор в гостиной", "kind": "tv", "bytes": 9.8e9}, {"name": "", "bytes": 2.6e9}]
    use = lambda n, days: {"today": n // 20, "week": n // 4, "month": n, "days": days, "devices": rows if n else []}
    route.fulfill(json={"ok": True, "rules": {str(i): use(12_400_000_000 if i < 6 else 0, 30) for i in range(1, 60)}})


def rule_usage(page, check, where, width):
    page.wait_for_selector(".rt-use")
    page.click(".rt-use")
    page.wait_for_selector("dialog[open]")
    text, size = page.inner_text("dialog[open]"), size_of(page)
    expect(clean(text) and size[0] <= 560 and size[1] <= 0, f"расход правила: {size} {text}")
    check.look(page, where + " расход правила", width)
    page.click("dialog[open] .btn-secondary")


def transfer_file(tmp):
    """Файл с другого роутера: туннеля, устройства и источника из его правил здесь нет, у BGP-сервера был пароль."""
    rules = "#@ YouTube | youtube\nPROXY@LV geosite:iplist:youtube\n\n#@ TV\nPROXY tv.example src=@d7\n\nPROXY geosite:mine:x\n"
    feed = {"id": "own", "name": "Own BGP", "addr": "198.51.100.1", "remote_as": 65000, "local_as": 65001, "via": "vpn", "limit": 1000, "needs_password": True}
    lists = {"proxy_dns": "https://cloudflare-dns.com/dns-query, https://dns.quad9.net/dns-query", "direct_dns": "https://common.dot.dns.yandex.net/dns-query", "geosite_url": "", "geoip_url": "", "geo_update_hours": 24}
    v = {"format": "awg31-settings", "version": "0.15.0", "created": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "rules": {"enabled": True, "default_action": "direct", "text": rules, "device_names": {"d7": "Телевизор в гостиной"}},
         "lists": {"settings": lists, "bgp": [feed]}, "devices": [{"id": "d1", "name": "Ноутбук", "addr": "192.168.88.11", "kind": "laptop"}]}
    (tmp / "other.json").write_text(json.dumps(v))
    return str(tmp / "other.json")


def transfer(page, check, tmp, where, width, apply=False):
    page.set_input_files("#tr-file", transfer_file(tmp))
    page.wait_for_selector("#tr-plan")
    text = page.inner_text("#tr-plan")
    expect("undefined" not in text and "{" not in text and "NaN" not in text and page.locator("#tr-plan select").count() == 2, "перенос: " + text)
    check.look(page, where + " перенос", width)
    if not apply:
        page.click(".form-actions .btn-secondary")
        page.wait_for_selector("#copies")
        return
    page.select_option("#tr-t-LV", LONG)
    page.click("#tr-apply")
    page.wait_for_selector("#copies", timeout=20000)
    got = page.evaluate("api('GET','/api/policy').then(x => x.settings.rules)")
    expect(f"PROXY@{LONG} geosite:iplist:youtube" in got and "#~ PROXY tv.example src=@unknown-d7" in got, "правила после переноса: " + got)
    with page.expect_download() as d:
        page.click("#tr-get")
    d.value.save_as(tmp / "mine.json")
    raw = (tmp / "mine.json").read_text()
    expect('"awg31-settings"' in raw and Router.password not in raw and "PrivateKey" not in raw and "192.168.88.11" not in raw, "лишнее в файле переноса: " + raw)
    page.click("#copies li:first-child button")
    page.click("dialog[open] button[type=submit]")
    until(page, "!document.querySelector('dialog[open]') && !S.busy && document.querySelector('#copies li')?.innerText.includes('Перед возвратом к копии')", 40)


def wizard_again(page, check, where, width):
    """Мастер у настроенного контейнера: те же шаги, ничего не сохраняя."""
    skip = ".wz .form-actions button:nth-last-child(2)"
    page.click(skip)
    page.wait_for_selector(".wz-steps li:nth-child(3).is-cur")
    check.look(page, where + " роутер", width)
    page.click(".wz-add button")
    page.wait_for_selector("#wz-cmd")
    check.look(page, where + " команды", width)
    page.click(skip)
    page.wait_for_selector(".wz-steps li:nth-child(4).is-cur")
    check.look(page, where + " проверка", width)


def wizard_all(page, check):
    """«Всё, кроме российского»: роутер посылает в контейнер весь трафик, вход в роутер не нужен."""
    page.evaluate("location.hash = '/start'")
    page.wait_for_selector(".wz-goals")
    page.click(".wz-goals .pick:nth-child(2)")
    page.click("#wz-next")
    page.wait_for_selector("#wz-cmd")
    cmd, pol = page.inner_text("#wz-cmd"), page.evaluate("api('GET','/api/policy')")["settings"]
    expect("all=1" in cmd and "password" not in cmd, "команда для всего трафика: " + cmd)
    expect(pol["default_action"] == "proxy" and "DIRECT geoip:loyalsoldier:ru" in pol["rules"] and "PROXY geoip:iplist:youtube" in pol["rules"], "правила: " + pol["rules"])
    check.look(page, "мастер 3 весь трафик", 1300)


def scenarios(page, check):
    """Что идёт через VPN: каждый выбор меняет правила и действие, свои правила остаются; затем пауза."""
    pol = "api('GET','/api/policy').then(x => x.settings)"
    page.evaluate("location.hash = '/'")
    page.wait_for_selector("#scenario")
    mine = page.evaluate(pol)["rules"]
    active = {}
    for name, action in (("ru", "proxy"), ("white", "proxy"), ("all", "proxy"), ("pick", "direct")):
        page.click(f'[data-sc="{name}"]')
        until(page, f"document.querySelector('[data-sc=\"{name}\"]')?.getAttribute('aria-pressed') === 'true' && !S.busy")
        got = page.evaluate(pol)
        active[name] = [x for x in got["rules"].splitlines() if x.startswith("DIRECT ")]
        expect(got["default_action"] == action and got["enabled"] and got["scenario"] == name, f"сценарий {name}: {got}")
        expect(all(x in got["rules"] for x in mine.splitlines() if x.startswith("PROXY ")), f"сценарий {name} стёр свои правила: " + got["rules"])
        if name in ("ru", "white"):
            check.look(page, "обзор сценарий " + name, 1300)
    expect(any("loyalsoldier" in x for x in active["ru"]) and not any("whitelist" in x for x in active["ru"]), f"сценарии: {active}")
    expect(any("roscomvpn:whitelist" in x for x in active["white"]) and not any("loyalsoldier" in x for x in active["white"]), f"сценарии: {active}")
    expect(not active["all"] and not active["pick"], f"сценарии: {active}")
    page.click('[data-sc="ru"]')
    until(page, "document.querySelector('[data-sc=\"ru\"]')?.getAttribute('aria-pressed') === 'true' && !S.busy")
    expect(page.evaluate(pol)["rules"].count("geoip:loyalsoldier:ru") == 1, "блок России добавлен второй раз")
    page.click('[data-sc="pick"]')
    until(page, "document.querySelector('[data-sc=\"pick\"]')?.getAttribute('aria-pressed') === 'true' && !S.busy")
    page.click("#pause-btn")
    page.wait_for_selector("dialog[open] #pa-for")
    check.look(page, "обзор пауза вопрос", 1300)
    page.click("dialog[open] button[type=submit]")
    page.wait_for_selector("#pause-on")
    expect(page.evaluate("api('GET','/api/status').then(x => !!x.pause && !x.pause.forever)"), "пауза не включилась")
    for width in (1300, 390):
        check.look(page, f"обзор пауза {width}", width)
    page.click("#pause-on button")
    until(page, "!document.querySelector('#pause-on') && !!document.querySelector('#pause-btn')")


def device_modes(page, check):
    """Свои режимы устройств: сохраняются и видны на всех ширинах."""
    page.evaluate("""l => api('PUT','/api/devices',{devices:[{name:'Телевизор на кухне у окна',addr:'192.168.88.10',kind:'tv',mode:'vpn@'+l},
        {name:'Ноутбук',addr:'192.168.88.11',kind:'laptop',mode:''},{name:'Приставка',addr:'192.168.88.12',kind:'console',mode:'direct'}]})""", LONG)
    page.evaluate("location.hash = '/devices'")
    page.reload()
    page.wait_for_selector(".dev-mode select")
    expect(page.evaluate("[...document.querySelectorAll('.dev-mode select')].map(x => x.value)") == ["vpn@" + LONG, "", "direct"], "режимы устройств не прочитаны")
    page.select_option(".dev-table tbody tr:nth-child(2) .dev-mode select", "vpn")
    page.click(".save-bar .btn-primary")
    until(page, "api('GET','/api/devices').then(x => x.devices[1].mode === 'vpn')")
    check.look(page, "устройства режимы", 1300)


def timed(page, check):
    """То, что зависит от времени: срок режима устройства, расписание; затем группа и подсказки."""
    until(page, "!S.busy && !S.dirty")
    page.select_option(".dev-table tbody tr:nth-child(3) .dev-mode select", "vpn")
    page.select_option(".dev-table tbody tr:nth-child(3) .dev-term", "120")
    check.look(page, "устройства срок выбор", 1300)
    page.click(".save-bar .btn-primary")
    page.wait_for_selector(".dev-table tbody tr:nth-child(3) .dev-until")
    for width in (1300, 390):
        check.look(page, f"устройства срок {width}", width)
    page.click(".dev-until button")
    page.click(".save-bar .btn-primary")
    until(page, "api('GET','/api/devices').then(x => x.devices[2].mode === 'direct' && !x.devices[2].until && !S.busy)")
    page.select_option(".dev-table tbody tr:nth-child(3) .dev-mode select", "vpn")
    page.select_option(".dev-table tbody tr:nth-child(3) .dev-term", "morning")
    page.click(".save-bar .btn-primary")
    page.wait_for_selector(".dev-until")

    now = "document.querySelector('[data-sc][aria-pressed=true]')?.dataset.sc"
    page.evaluate("location.hash = '/'")
    page.wait_for_selector("#sh-add")
    before = page.evaluate("api('GET','/api/policy').then(x => x.settings.rules)")
    base = page.evaluate(now)
    for i, (a, b, what) in enumerate((("0", "2359", "all"), ("23:59", "7:30", "pause")), 1):
        page.click("#sh-add")
        row = f".sh-table tbody tr:nth-child({i})"
        page.fill(row + " .sh-time input:first-child", a)
        page.fill(row + " .sh-time input:last-child", b)
        page.select_option(row + " td:nth-child(3) select", what)
    page.wait_for_timeout(6000)  # обзор обновляется каждые пять секунд: черновик не должен пропасть
    times = page.evaluate("[...document.querySelectorAll('.sh-time input')].map(x => x.value).join()")
    expect(times == "00:00,23:59,23:59,7:30", "расписание: ввод времени " + times)
    page.click("#main .save-bar .btn-primary")
    until(page, now + " === 'all' && !S.busy")
    expect("23:59" in page.inner_text("#scenario .hint"), "не видно, что действует расписание: " + page.inner_text("#scenario .hint"))
    for width in (1300, 390):
        check.look(page, f"обзор расписание {width}", width)
    page.click('[data-sc="pick"]')
    until(page, now + " === 'pick' && !S.busy && !!S.pol.scenario.skip_until")
    expect(page.evaluate("api('GET','/api/policy').then(x => x.settings.rules)") == before, "расписание изменило правила")
    expect(base == "pick", "до расписания был не тот сценарий")

    page.evaluate("l => api('PUT','/api/groups',{groups:[{name:'europe',mode:'balance',members:[{name:l}]}]})", LONG)
    page.evaluate("location.hash = '/groups'")
    page.wait_for_selector('[data-mode="fastest"]')
    page.click('[data-mode="fastest"]')
    page.select_option("#grp-hold-0", "30")
    page.click(".save-bar .btn-primary")
    until(page, "api('GET','/api/groups').then(x => x.groups[0].mode === 'fastest' && x.groups[0].hold === 30 && x.groups[0].margin === 30)")

    extra = "#@ Ролики | video\nPROXY domain:video.example\n\n#@ Повтор | video\nPROXY domain:www.video.example\n\n#@ Поздно\nDIRECT full:m.video.example\n\n#@ Старый форум\nPROXY@gone domain:forum.example\n"
    page.evaluate("x => api('GET','/api/policy').then(p => api('PUT','/api/policy',{...p.settings, rules: p.settings.rules.replace(/\\n*$/, '\\n\\n') + x}))", extra)
    page.evaluate("location.hash = '/policy'")
    page.wait_for_selector("#hints .row")
    expect(page.locator("#hints .row").count() == 3, "подсказки: " + page.inner_text("#hints"))
    for width in (1300, 390):
        check.look(page, f"правила подсказки {width}", width)
    count = "RULES.blocks(S.rt.model).length"
    n = page.evaluate(count)
    page.click("#hints .row:nth-child(2) .btn:last-child")
    top = page.evaluate("RULES.blocks(S.rt.model).findIndex(b => b.name === 'Поздно')")
    page.click("#hints .row:nth-child(1) .btn:last-child")
    names = page.evaluate("RULES.blocks(S.rt.model).map(b => b.name)")
    expect(page.evaluate(count) == n - 1 and top == names.index("Ролики") - 1, f"кнопки подсказок: {names}")
    page.click(".save-bar .btn-secondary")


USAGE = {"by_device": True, "keep_month": 13, "days": [{"d": f"2026-12-{i + 1:02}", "down": (3 + i % 7) * 10**9, "up": (i % 4) * 10**8} for i in range(27)],
         "tunnels": [{"name": LONG, "down": 88 * 10**9, "up": 9 * 10**9}, {"name": "latvia", "down": 12 * 10**9, "up": 10**9}], "rest": {"name": "", "down": 4 * 10**9, "up": 10**8},
         "devices": [{"name": "Телевизор на кухне у окна", "addr": "192.168.88.10", "kind": "tv", "down": 60 * 10**9, "up": 10**9}, {"name": "192.168.88.77", "addr": "192.168.88.77", "down": 2 * 10**9, "up": 10**8}]}


def speed(page, check, where, width):
    """Скорость: настоящая проверка требует интернета, поэтому ответ готовый."""
    now = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    done = {"limit": 25 << 20, "running": "", "results": [{"name": LONG, "bps": 11.2e6, "ping_ms": 48, "server": "Cloudflare", "at": now}, {"name": "", "bps": 38.5e6, "ping_ms": 9, "server": "Yandex", "at": now}]}
    page.route("**/api/speed", lambda r: r.fulfill(json=done))
    page.click("#sp-all")
    until(page, "document.querySelectorAll('#speed .sub-bar').length === 2 && !!document.querySelector('#sp-all')")
    check.look(page, where + " скорость", width)
    page.unroute("**/api/speed")


def compare(page, check, where, width):
    """График двух туннелей и память контейнера на готовых данных."""
    now = int(time.time())
    v = page.evaluate("api('GET','/api/monitor?window=900')")
    v["traffic"] = [{"t": now - 900 + i * 30, "down": 3e6, "up": 4e5, "vdown": 25e5, "vup": 3e5, "tun": {LONG: [15e5 + i * 3e4, 2e5], "latvia": [9e5 - i * 1e4, 1e5]}} for i in range(30)]
    v["memory"] = {"peak": 187 << 20, "at": now - 7200, "oom": 0}
    page.route("**/api/monitor?*", lambda r: r.fulfill(json=v))
    page.evaluate("loadMonitor()")
    page.wait_for_selector("#memory")
    until(page, "[...document.querySelectorAll('#ov-vs option')].some(x => x.value === 'latvia')")
    page.click(f'.tc-ch button:has-text("{LONG}")')
    page.select_option("#ov-vs", "latvia")
    page.wait_for_timeout(300)
    check.look(page, where + " сравнение", width)
    page.unroute("**/api/monitor?*")


def stable_lists(route):
    """Списки сервисов качаются из интернета: их состояние зависит от сети и в проверку не входит."""
    if route.request.method != "GET":
        return route.continue_()
    v = route.fetch().json()
    v["geo_busy"] = False
    v.get("stats", {})["last_error"] = ""
    for s in v.get("geo_sources") or []:
        s["busy"], s["error"], s["retry_at"] = False, "", None
    route.fulfill(json=v)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--shots", type=Path, help="каталог для снимков страниц")
    ap.add_argument("--only", default="", help="ширины через запятую")
    a = ap.parse_args()
    if a.shots:
        a.shots.mkdir(parents=True, exist_ok=True)
    only = [int(x) for x in a.only.split(",") if x]
    tmp = Path(tempfile.mkdtemp(prefix="awg31-ui-"))
    stand = Stand(tmp)
    check, count = Checker(a.shots), 0
    try:
        router_port = start_router(tmp)
        broken_router()
        with sync_playwright() as p:
            browser = p.chromium.launch(channel="chrome", args=["--no-sandbox"])
            first = browser.new_context(viewport={"width": 1300, "height": 900}, locale="ru-RU")
            page = first.new_page()
            check.watch(page)
            wizard(page, check, stand, router_port)
            inbound(page, check)
            scenarios(page, check)
            backup(page, check, tmp)
            copies(page, check)
            undo_switch(page, check)
            transfer(page, check, tmp, "копии", 1300, apply=True)
            device_modes(page, check)
            timed(page, check)
            sessions(browser, page, check, stand)
            idle(browser, page, check, stand)
            config_check(page, check)
            state = first.storage_state()
            for width, lang, theme in VIEWS:
                if only and width not in only:
                    continue
                cx = browser.new_context(viewport={"width": width, "height": 900}, storage_state=state)
                cx.add_init_script(f"localStorage.setItem('awg31_lang','{lang}');localStorage.setItem('awg31_theme','{theme}')")
                page = cx.new_page()
                check.watch(page)
                page.route("**/api/policy", stable_lists)
                page.route("**/api/usage/rules", rule_use)
                page.route("**/api/traffic?*", lambda x: x.fulfill(json=USAGE))
                page.goto(f"http://127.0.0.1:{stand.port}/")
                page.wait_for_selector(".sidebar")
                for path in PAGES:
                    path = path % LONG if "%s" in path else path
                    page.evaluate("p => { location.hash = p }", path)
                    page.wait_for_timeout(700)
                    where = f"{width} {lang} {theme} {path}"
                    check.look(page, where, width)
                    if path == "/router/state":
                        router_state(page, check, where, width)
                    if path == "/policy":
                        rule_usage(page, check, where, width)
                    if path == "/access":
                        access_form(page, check, where, width)
                    if path == "/start":
                        wizard_again(page, check, where, width)
                    if path == "/backup":
                        transfer(page, check, tmp, where, width)
                        plans(page, check, tmp, where, width)
                    if path == "/profiles":
                        speed(page, check, where, width)
                    if path == "/monitor":
                        compare(page, check, where, width)
                    if path == "/trace":
                        why(page, check, where, width)
                    if path == "/maintenance":
                        report(page, check, where, width)
                    if page.evaluate("[...document.querySelectorAll('.main details:not(.row-menu)')].map(d => { d.open = true }).length"):
                        page.wait_for_timeout(150)
                        check.look(page, where + " раскрыто", width)
                    count += 1
                cx.close()
            page = first.new_page()
            check.watch(page)
            page.goto(f"http://127.0.0.1:{stand.port}/")
            page.wait_for_selector(".sidebar")
            router_fix(page, check)
            router_stops(page, check)
            device_fate(page, check)
            access_save(page, check)
            wizard_all(page, check)
            browser.close()
    finally:
        stand.stop()
        shutil.rmtree(tmp, ignore_errors=True)
    print(f"страниц проверено: {count}, замечаний: {len(check.found)}")
    return 1 if check.found else 0


if __name__ == "__main__":
    sys.exit(main())
