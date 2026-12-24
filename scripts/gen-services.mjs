// Собирает static/services.js: каталог популярных сервисов, темы сайтов для окна выбора правил
// маршрутизации и SVG-пути иконок из Simple Icons (CC0-1.0).
//
//   cd /tmp && npm init -y && npm install simple-icons
//   node scripts/gen-services.mjs /tmp/node_modules/simple-icons
//
// Сами пути иконок вшиваются в services.js: внешних запросов у панели нет (CSP).
// Знаки сервисов принадлежат их владельцам; здесь они лишь подписывают правила.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const lib = process.argv[2] || "node_modules/simple-icons";
const meta = JSON.parse(fs.readFileSync(path.join(lib, "data/simple-icons.json"), "utf8"));
const version = JSON.parse(fs.readFileSync(path.join(lib, "package.json"), "utf8")).version;
const hexOf = Object.fromEntries(meta.map((m) => [m.slug, m.hex]));

// id, название, slug иконки (null — буквенная плитка), условия правила
const CATALOG = [
  ["youtube", "YouTube", "youtube", ["geosite:youtube"]],
  ["telegram", "Telegram", "telegram", ["geosite:telegram", "geoip:telegram"]],
  ["google", "Google", "google", ["geosite:google"]],
  ["gemini", "Google Gemini", "googlegemini", ["geosite:google-gemini"]],
  ["openai", "OpenAI", null, ["geosite:openai"]],
  ["anthropic", "Claude", "anthropic", ["geosite:anthropic"]],
  ["netflix", "Netflix", "netflix", ["geosite:netflix", "geoip:netflix"]],
  ["instagram", "Instagram", "instagram", ["geosite:instagram"]],
  ["facebook", "Facebook", "facebook", ["geosite:facebook", "geoip:facebook"]],
  ["twitter", "X (Twitter)", "x", ["geosite:twitter", "geoip:twitter"]],
  ["tiktok", "TikTok", "tiktok", ["geosite:tiktok"]],
  ["spotify", "Spotify", "spotify", ["geosite:spotify"]],
  ["discord", "Discord", "discord", ["geosite:discord"]],
  ["whatsapp", "WhatsApp", "whatsapp", ["geosite:whatsapp"]],
  ["signal", "Signal", "signal", ["geosite:signal"]],
  ["microsoft", "Microsoft", null, ["geosite:microsoft"]],
  ["steam", "Steam", "steam", ["geosite:steam"]],
  ["github", "GitHub", "github", ["geosite:github"]],
  ["twitch", "Twitch", "twitch", ["geosite:twitch"]],
  ["linkedin", "LinkedIn", null, ["geosite:linkedin"]],
  ["apple", "Apple", "apple", ["geosite:apple"]],
  ["amazon", "Amazon", null, ["geosite:amazon"]],
  ["cloudflare", "Cloudflare", "cloudflare", ["geosite:cloudflare", "geoip:cloudflare"]],
  ["reddit", "Reddit", "reddit", ["geosite:reddit"]],
  ["zoom", "Zoom", "zoom", ["geosite:zoom"]],
  ["dropbox", "Dropbox", "dropbox", ["geosite:dropbox"]],
  ["wikipedia", "Wikipedia", "wikipedia", ["geosite:wikipedia"]],
  ["ru", "Россия (IP)", null, ["geoip:ru"]],
  ["private", "Локальные сети", null, ["geoip:private"]],
];

// Темы IPList и сайты в них (каталоги config/ в github.com/rekryt/iplist, MIT): раскладка для окна
// выбора. Сайт, которого здесь нет, попадёт в «Другие», выбирать его это не мешает.
const TOPICS = {
  ai: "aistudio.google.com canva.com chatgpt.com claude.ai copilot cursor.com deepl.com deepseek.com elevenlabs.io grammarly.com grok.com kilo.ai meta.ai notebooklm.google perplexity.ai pollo.ai stitch.withgoogle.com",
  socials: "4pda.to cwer.ws facebook.com hornet.com instagram.com linkedin.com patreon.com quora.com ru-board.com snapchat.com tiktok.com x.com",
  messengers: "messenger.com signal.org telegram.org viber.com whatsapp.com zello.com",
  discord: "discord.com discord.gg discord.media",
  video: "daramalive.life doramy.club filmix.fm hdrezka.ag kino.watch kinobase.org kinovod.pro kinozal.tv lostfilm.tv netflix.com seasonvar.ru stremio.com themoviedb.org zeflix.online",
  youtube: "revanced.app youtube.com",
  music: "deezer.com last.fm musicbrainz.org soundcloud.com spotify.com tidal.com",
  games: "arma2 chess.com heroes.thelazy.net itch.io modrinth.com nexusmods.com",
  news: "agents.media agentura.ru bbc.com bellingcat.com cherta.media colta.ru currenttime.tv dept.one doxa.team dw.com echofm.online ehorussia.com ej.ru euronews.com exler.ru golosameriki.com gordonua.com gulagu.net holod.media hrw.org istories.media kasparov.ru kavkaz-uzel.eu korrespondent.net krymr.com meduza.io memohrc.org moscowtimes.ru navalny.com newtimes.ru novayagazeta.ru ovd.info paperpaper.ru polit.ru proekt.media prostovpn.org radiosvoboda.org semnasem.org svoboda.org tayga.info the-village.ru theins.ru thetruestory.news tvrain.ru unian.net verstka.media vot-tak.tv zona.media",
  education: "duolingo.com flibusta.is ieee.org mrakopedia.net refactoring.guru wikiart.org znanija.com",
  art: "archiveofourown.org danbooru.donmai.us deviantart.com e621.net ficbook.net gelbooru.com hentaichan.live infinitenovel.eu pixabay.com pixiv.net rulate.ru vndb.org younettranslate.com",
  anime: "amedia.site anidub.pro anilibria.tv animego.org animevost.org bato.to crunchyroll.com hentailib.me jut.su kara.su kodik.info mangahub.ru mangapark.net myanimelist.net nyaa.land nyaa.si shikimori.one yummyanime.tv",
  tools: "10minutemail.com 9proxy.com aida64.com anydesk.com autodesk.com basecamp.com beeble.com bestchange.ru capcut.com clickup.com connect.garmin.com fastpic.org fatsecret.com fmhy.net linktr.ee make.com medium.com miro.com myheritage.com naukri.com notepad-plus-plus.org notion.so proton.me proxy6.net proxyline.net sankakucomplex.com sentry.io strava.com trainingpeaks.com tuta.com whoop.com wikidot.com zapier.com",
  hosting: "bitninja.com cloudlinux.com godaddy.com hetzner.com namecheap.com",
  jetbrains: "jetbrains.com jetbrains@cdn jetbrains@grazie.ai",
  finance: "aave.com euler.finance morpho.org wise.com",
  shop: "babook.org ralphlauren.eu ui.com",
  torrent: "1337x.to booktracker.org filmitorrent.net freetp.org kinozal.me newstudio.tv nnmclub.to rustorka.com rutor.info rutracker.org thepiratebay.org torrent.by",
  casino: "7k.casino combotech vavada.com",
  porn: "beeg.com f95zone.to hqporner.com kemono.cr pornhub.com pornolab.net reddxxx.com redgifs.com redtube.com rule34.xxx xhamster.com xhamsterlive.com xnxx-ru.com xvideos.com",
};

// Знаки для тегов вне каталога. Ключ — тег IPList (сайт) или Loyalsoldier/runetfreedom; без «=»
// знак называется так же, как тег (без дефисов) или как имя сайта без зоны.
const MARKS = `aistudio.google.com=googlegemini claude.ai=anthropic copilot=githubcopilot cursor.com deepl.com deepseek.com
elevenlabs.io grammarly.com meta.ai=meta notebooklm.google=notebooklm perplexity.ai stitch.withgoogle.com=google crunchyroll.com myanimelist.net shikimori.one
archiveofourown.org deviantart.com pixabay.com pixiv.net discord.gg=discord discord.media=discord discord.com duolingo.com ieee.org wise.com chess.com=chessdotcom itch.io=itchdotio
modrinth.com godaddy.com hetzner.com namecheap.com jetbrains jetbrains.com jetbrains@cdn=jetbrains jetbrains@grazie.ai=jetbrains messenger.com
viber.com deezer.com last.fm=lastdotfm musicbrainz.org soundcloud.com tidal.com patreon.com quora.com snapchat.com anydesk.com autodesk.com basecamp.com clickup.com
connect.garmin.com=garmin linktr.ee=linktree make.com medium.com miro.com notion.so proton.me sentry.io strava.com tuta.com zapier.com stremio.com revanced.app
themoviedb.org=themoviedatabase ui.com=ubiquiti notepad-plus-plus.org=notepadplusplus
4chan adguard airbnb akamai amd android anthropic apple-music=applemusic archlinux atlassian baidu bilibili binance bitwarden bluesky cisco codeberg coursera cursor debian deepseek dell
deviantart digitalocean docker dribbble duckduckgo duolingo ea ebay electron elevenlabs epicgames=epicgames f-droid=fdroid fandom fastly figma firebase firefox flickr flutter fontawesome
gitbook gitee github-copilot=githubcopilot gitlab godaddy google-play=googleplay google-scholar=googlescholar habr hetzner hp huggingface icloud imdb imgur intel internet-archive=internetarchive
kaggle kaspersky kick kinopoisk kubernetes line livejournal mastercard matrix medium mega messenger meta meta-ai=meta mikrotik modrinth mozilla nginx ngrok nordvpn notion nvidia
openstreetmap openwrt pastebin patreon paypal perplexity pinterest pixiv playstation plex protonmail python qualcomm quora redhat roblox rumble samsung sentry shopify snapchat sony soundcloud
sourceforge speedtest stackexchange stripe synology tailscale teamviewer ted tesla threads tidal torproject trello tumblr uber ubiquiti ubisoft ubuntu udemy unity vercel viber vimeo visa vk
vmware wise wordpress xiaomi ycombinator zotero`.split(/\s+/);

// Почти чёрные и почти белые знаки на одной из тем не видны: их цвет берётся из темы.
const lum = (hex) => {
  const c = [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
};

const pathOf = (slug) => {
  const f = path.join(lib, "icons", slug + ".svg");
  return fs.existsSync(f) ? (/<path d="([^"]+)"/.exec(fs.readFileSync(f, "utf8")) || [])[1] : null;
};
const icons = {}, colors = {};
const use = (slug) => {
  if (icons[slug]) return slug;
  const d = pathOf(slug);
  if (!d) return null;
  icons[slug] = d;
  const hex = hexOf[slug], l = hex ? lum(hex) : 0;
  if (l > 0.06 && l < 0.75) colors[slug] = "#" + hex;
  return slug;
};
const catalog = CATALOG.map(([id, name, slug, conds]) => ({ id, name, icon: slug ? use(slug) : null, conds }));
const marks = {}, missing = [];
for (const m of MARKS) {
  const [tag, own] = m.split("="), cands = own ? [own] : [tag.replace(/-/g, ""), tag.split(".").slice(-2)[0]];
  const slug = cands.map(use).find(Boolean);
  if (slug) marks[tag] = slug; else missing.push(tag);
}
const topics = Object.fromEntries(Object.entries(TOPICS).map(([k, v]) => [k, v.split(" ")]));

const js = `"use strict";
// Создано scripts/gen-services.mjs (Simple Icons ${version}, CC0-1.0). Не править руками.
window.AWG_SERVICES = ${JSON.stringify({ catalog, topics, marks, colors, icons })};
`;
fs.writeFileSync(path.join(root, "internal/web/static/services.js"), js);
console.log(`сервисов: ${catalog.length}, знаков: ${Object.keys(icons).length}, simple-icons ${version}` + (missing.length ? `; нет знака: ${missing.join(" ")}` : ""));
