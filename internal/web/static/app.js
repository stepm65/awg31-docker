"use strict";
// Весь интерфейс строится через DOM API и textContent: данные сервера никогда не
// попадают в разметку как HTML, поэтому XSS через имена профилей, ошибки или
// ссылки невозможен. Единственный разбор разметки — иконки из констант ниже.
// Вид и тексты повторяют AWG Console (amneziawg31-installer): RU/EN, тёмная тема.

/* ---------- иконки (Lucide-подобные, viewBox 24, как в панели) ---------- */
const ICONS = {
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>',
  moon: '<path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z"/>',
  route: '<path d="M6 19a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM18 9a2 2 0 1 0 0-4 2 2 0 0 0 0 4z"/><path d="M6 15V9a4 4 0 0 1 4-4h6M18 9v6a4 4 0 0 1-4 4H8"/>',
  arrowUp: '<path d="M12 19V5m-6 6 6-6 6 6"/>',
  dev_pc: '<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>',
  dev_laptop: '<rect x="5" y="5" width="14" height="10" rx="1.5"/><path d="M3 19h18"/>',
  dev_phone: '<rect x="7" y="3" width="10" height="18" rx="2"/><path d="M11 17h2"/>',
  dev_tablet: '<rect x="5" y="3" width="14" height="18" rx="2"/><path d="M11 17h2"/>',
  dev_tv: '<rect x="3" y="6" width="18" height="12" rx="2"/><path d="m9 2 3 3 3-3"/>',
  dev_console: '<rect x="2.5" y="7" width="19" height="10" rx="5"/><path d="M7 12h3M8.5 10.5v3M15 11h.01M17 13h.01"/>',
  dev_speaker: '<rect x="6" y="3" width="12" height="18" rx="2"/><circle cx="12" cy="14" r="3"/><path d="M12 7h.01"/>',
  dev_nas: '<rect x="3" y="4" width="18" height="7" rx="1.5"/><rect x="3" y="13" width="18" height="7" rx="1.5"/><path d="M7 7.5h.01M7 16.5h.01"/>',
  dev_printer: '<path d="M7 9V3h10v6"/><rect x="3" y="9" width="18" height="8" rx="2"/><path d="M7 14h10v7H7z"/>',
  dev_camera: '<path d="M4 8h3l2-3h6l2 3h3v11H4z"/><circle cx="12" cy="13" r="3.5"/>',
  dev_router: '<rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 16.5h.01M11 16.5h.01M17 13V8M14.5 6a3.5 3.5 0 0 1 5 0"/>',
  dev_wifi: '<path d="M2 8.5a15 15 0 0 1 20 0M5 12a10 10 0 0 1 14 0M8.5 15.5a5 5 0 0 1 7 0"/><path d="M12 19h.01"/>',
  dev_iot: '<rect x="7" y="7" width="10" height="10" rx="1.5"/><path d="M10 3v4M14 3v4M10 17v4M14 17v4M3 10h4M3 14h4M17 10h4M17 14h4"/>',
  dev_other: '<circle cx="12" cy="12" r="8"/><circle cx="12" cy="12" r="1.5"/>',
  devices: '<rect x="2" y="4" width="14" height="10" rx="1.5"/><path d="M6 18h6M9 14v4"/><rect x="16" y="9" width="6" height="11" rx="1.5"/>',
  wrench: '<path d="M15 4a5 5 0 0 0-4.6 7L4 17.4V20h2.6l6.4-6.4A5 5 0 0 0 20 9l-3 3-3-1-1-3z"/>',
  download: '<path d="M12 4v11m-5-5 5 5 5-5M5 20h14"/>',
  upload: '<path d="M12 16V5m-5 5 5-5 5 5M5 20h14"/>',
  search: '<circle cx="11" cy="11" r="6.5"/><path d="m16 16 4.5 4.5"/>',
  filter: '<path d="M3 5h18l-7 8v6l-4 2v-8z"/>',
  arrowDown: '<path d="M12 5v14m-6-6 6 6 6-6"/>',
  star: '<path d="m12 3 2.7 5.6 6.1.9-4.4 4.3 1 6.1L12 17l-5.4 2.9 1-6.1L3.2 9.5l6.1-.9z"/>',
  more: '<circle cx="5" cy="12" r="1.3"/><circle cx="12" cy="12" r="1.3"/><circle cx="19" cy="12" r="1.3"/>',
  home: '<path d="m3 10 9-7 9 7v10a1 1 0 0 1-1 1h-5v-7H9v7H4a1 1 0 0 1-1-1z"/>',
  server: '<rect x="3" y="3" width="18" height="8" rx="2"/><rect x="3" y="13" width="18" height="8" rx="2"/><path d="M7 7h.01M7 17h.01"/>',
  settings: '<path d="M4 7h9m4 0h3M4 17h3m4 0h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/>',
  shield: '<path d="M12 22s8-4 8-11V5l-8-3-8 3v6c0 7 8 11 8 11z"/><path d="m9 12 2 2 4-4"/>',
  lock: '<rect x="4" y="10" width="16" height="12" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  copy: '<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V6a2 2 0 0 1 2-2h9"/>',
  play: '<path d="m8 5 11 7-11 7z"/>',
  pause: '<path d="M9 5v14M15 5v14"/>',
  trash: '<path d="M3 6h18m-2 0-1 14H6L5 6m4 0V4h6v2M10 10v6M14 10v6"/>',
  restart: '<path d="M20 7v5h-5"/><path d="M20 12a8 8 0 1 0-2.3 5.7"/>',
  logout: '<path d="M10 17l5-5-5-5M15 12H3"/><path d="M12 3h7a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-7"/>',
  activity: '<path d="M3 12h4l3-7 4 14 3-7h4"/>',
  logs: '<path d="M4 6h16M4 12h16M4 18h10"/>',
  link: '<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  info: '<circle cx="12" cy="12" r="10"/><path d="M12 11v6M12 7h.01"/>',
  check: '<path d="m5 12 4 4L19 6"/>',
  arrow: '<path d="M5 12h14m-6-6 6 6-6 6"/>',
  chevron: '<path d="m9 18 6-6-6-6"/>',
  tag: '<path d="M3 12V4a1 1 0 0 1 1-1h8l9 9-9 9z"/><circle cx="7.5" cy="7.5" r="1.5"/>',
  alert: '<path d="M12 3 2 21h20L12 3zM12 9v5M12 18h.01"/>',
  key: '<circle cx="8" cy="15" r="4"/><path d="m11 12 10-10m-5 5 3 3"/>',
  file: '<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6M8 13h8M8 17h8"/>',
  x: '<path d="M18 6L6 18M6 6l12 12"/>',
  layers: '<path d="m12 2 9 5-9 5-9-5 9-5Zm-9 10 9 5 9-5M3 17l9 5 9-5"/>',
  merge: '<circle cx="5" cy="6" r="2.5"/><circle cx="5" cy="18" r="2.5"/><circle cx="19" cy="12" r="2.5"/><path d="M7.5 6H11a4 4 0 0 1 4 4v1m-7.5 7H11a4 4 0 0 0 4-4v-1"/>',
  bell: '<path d="M6 9a6 6 0 0 1 12 0c0 6 2 7 2 7H4s2-1 2-7z"/><path d="M10 20a2 2 0 0 0 4 0"/>',
  tp_ai: '<path d="M11 3l1.8 5.2L18 10l-5.2 1.8L11 17l-1.8-5.2L4 10l5.2-1.8zM18.5 15l.9 2.6 2.6.9-2.6.9-.9 2.6-.9-2.6-2.6-.9 2.6-.9z"/>',
  tp_socials: '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20a6.5 6.5 0 0 1 13 0M16 4.8a3.5 3.5 0 0 1 0 6.4M18.5 14.6A6.5 6.5 0 0 1 21.5 20"/>',
  tp_messengers: '<path d="M21 12a8 8 0 0 1-8 8H4l1.7-3.3A8 8 0 1 1 21 12z"/><path d="M9 12h.01M13 12h.01M17 12h.01"/>',
  tp_video: '<rect x="3" y="5" width="18" height="14" rx="3"/><path d="m10 9 5 3-5 3z"/>',
  tp_music: '<path d="M9 18V6l11-2v12"/><circle cx="6.5" cy="18" r="2.5"/><circle cx="17.5" cy="16" r="2.5"/>',
  tp_games: '<path d="M7 7h10a5 5 0 0 1 5 5v2a3.5 3.5 0 0 1-6.3 2H8.3A3.5 3.5 0 0 1 2 14v-2a5 5 0 0 1 5-5z"/><path d="M8 10.5v3M6.5 12h3M15.5 11h.01M17.5 13h.01"/>',
  tp_news: '<path d="M4 5h13v13a2 2 0 0 0 2 2H6a2 2 0 0 1-2-2zM17 9h3v9a2 2 0 0 1-2 2M7.5 9h6M7.5 12.5h6M7.5 16h4"/>',
  tp_education: '<path d="m2 9 10-5 10 5-10 5zM6 11.5V16c2 2.5 10 2.5 12 0v-4.5M22 9v6"/>',
  tp_art: '<path d="M12 3a9 9 0 1 0 0 18c1.7 0 2-1.2 1.4-2.3-.7-1.4.1-2.7 1.6-2.7h2.5a3.5 3.5 0 0 0 3.5-3.5C21 7 17 3 12 3z"/><path d="M7.5 12h.01M9.5 7.5h.01M14.5 7.5h.01"/>',
  tp_anime: '<circle cx="12" cy="13" r="8"/><path d="M5 9 4 3l5 2.5M19 9l1-6-5 2.5M9 12.5v1M15 12.5v1M10 17c1.2 1 2.8 1 4 0"/>',
  tp_tools: '<rect x="3.5" y="3.5" width="7" height="7" rx="2"/><rect x="13.5" y="3.5" width="7" height="7" rx="2"/><rect x="3.5" y="13.5" width="7" height="7" rx="2"/><rect x="13.5" y="13.5" width="7" height="7" rx="2"/>',
  tp_hosting: '<path d="M7 18a4.5 4.5 0 0 1-.5-9A6 6 0 0 1 18 8.5a4.8 4.8 0 0 1-.5 9.5z"/>',
  tp_finance: '<rect x="2.5" y="5" width="19" height="14" rx="3"/><path d="M2.5 10h19M6.5 15h4"/>',
  tp_shop: '<path d="M5 8h14l1 12H4zM8.5 10.5V7a3.5 3.5 0 0 1 7 0v3.5"/>',
  tp_torrent: '<path d="M6 3v8a6 6 0 0 0 12 0V3h-4v8a2 2 0 0 1-4 0V3zM6 7h4M14 7h4"/>',
  tp_casino: '<rect x="4" y="4" width="16" height="16" rx="4"/><path d="M8.5 8.5h.01M15.5 8.5h.01M12 12h.01M8.5 15.5h.01M15.5 15.5h.01"/>',
  globe: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c5 5 5 13 0 18M12 3c-5 5-5 13 0 18"/>',
  grip: '<circle cx="9" cy="6" r="1.4"/><circle cx="15" cy="6" r="1.4"/><circle cx="9" cy="12" r="1.4"/><circle cx="15" cy="12" r="1.4"/><circle cx="9" cy="18" r="1.4"/><circle cx="15" cy="18" r="1.4"/>',
};
const svgParser = new DOMParser();
function icon(name, size = 18) {
  const inner = ICONS[name] || ICONS.info;
  const doc = svgParser.parseFromString(
    '<svg xmlns="http://www.w3.org/2000/svg" class="icon" width="' + size + '" height="' + size +
    '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
    inner + "</svg>", "image/svg+xml");
  return document.importNode(doc.documentElement, true);
}

/* ---------- тексты RU/EN ---------- */
const I18N = {
  ru: {
    ssTitle: "Кто сейчас вошёл", ssHint: "Сеанс живёт сутки. Незнакомый адрес завершите и смените пароль.", ssOthers: "Завершить остальные", ssEnd: "Завершить", ssHere: "Этот браузер", ssMobile: "Телефон или планшет", ssPC: "Компьютер", ssOther: "Другая программа",
    ssVia: "Через туннель {name}", ssIn: "вход {at}", ssSeen: "активность {ago}", ssEnded: "Сеанс завершён.", ssEndedAll: "Остальные сеансы завершены.", dayAt: "{day} в {time}",
    ntEv_login_new: "Вход с нового адреса", ntEv_login_brute: "Подбор пароля: 5 неверных попыток подряд",
    cpTitle: "Копии перед изменениями", cpHint: "Контейнер сам запоминает настройки перед каждым сохранением. Хранятся последние 10, только на этом роутере.", cpNone: "Копий пока нет: первая появится перед следующим сохранением.", cpBack: "Вернуть", cpMeta: "правил {r}, туннелей {t}", cpMore: "Ещё копии: {n}",
    cpAsk: "Вернуть эти настройки?", cpAskText: "Копия: {at}. Вернутся правила, туннели и остальные настройки, какими они были тогда. Нынешние сохранятся в этом же списке.", cpDone: "Настройки возвращены.",
    cp_rules: "Перед изменением правил", cp_lists: "Перед изменением списков и DNS", cp_router: "Перед изменением настроек RouterOS", cp_groups: "Перед изменением групп", cp_failover: "Перед изменением резервирования", cp_devices: "Перед изменением устройств", cp_notify: "Перед изменением уведомлений", cp_bgp: "Перед изменением BGP-серверов",
    cp_profile: "Перед изменением туннеля {name}", cp_profile_new: "Перед добавлением туннеля {name}", cp_profile_del: "Перед удалением туннеля {name}", cp_sub: "Перед изменением подписки {name}", cp_sub_del: "Перед удалением подписки {name}", cp_inbound: "Перед изменением доступа через туннель {name}",
    cp_restore: "Перед восстановлением из файла", cp_import: "Перед переносом с другого роутера", cp_rollback: "Перед возвратом к копии",
    mvTitle: "Перенести на другой роутер", mvHint: "Файл без ключей, паролей и ссылок подписок. На другом роутере туннели остаются свои.", mvRules: "Правила", mvRulesHint: "Правил: {n}, и что делать с остальным трафиком", mvLists: "Списки и DNS", mvListsHint: "Источники, серверы DNS, статические записи, BGP-серверы", mvDevs: "Устройства", mvDevsHint: "Справочник: имена и адреса. Обычно у каждого роутера свои",
    mvLoad: "Загрузить файл", mvGet: "Скачать файл", mvSaved: "Файл для другого роутера сохранён.", mvFrom: "Перенос с другого роутера", mvFile: "Файл {name}, создан {at}. Проверьте, что изменится.", mvNotFile: "Это не файл переноса настроек.", mvApply: "Применить", mvNote: "Текущие настройки сохранятся в «Копиях перед изменениями»: перенос можно отменить.", mvDone: "Настройки перенесены. Отменить можно в «Копиях перед изменениями».",
    mvRulesNew: "Станет {n} вместо {m}. Прежние будут заменены.", mvRulesFirst: "Станет {n}. Сейчас правил нет.", mvRest: "Остальной трафик: {to}.", mvRest_proxy: "через VPN", mvRest_direct: "мимо VPN", mvOff: "Маршрутизация по правилам будет выключена.", mvDns: "DNS через VPN: {a}. Мимо VPN: {b}.", mvExtra: "Свои наборы: {l}.", mvBgp: "BGP-серверы: {l}.",
    mvPass: "Нужен пароль: {name}", mvPassText: "В файле паролей нет. Введите его в «Списки и DNS → BGP-серверы».", mvDevsNew: "Добавится {n}, всего станет {m}. Здешние останутся.", mvSrc: "Источника {name} здесь нет", mvSrcText: "Правил с ним: {n}. Они не сработают, пока источник не добавлен.",
    mvTun: "Туннель {name} здесь не найден", mvTunText: "Правил с ним: {n}. Куда их направить?", mvDev: "Устройства «{name}» здесь нет", mvDevText: "Правил с ним: {n}. Без замены правила только для него выключатся.", mvDevOff: "Без замены",
    geoIndep: "Источники работают одновременно и не мешают друг другу. Из какого источника взять сервис, выбирается при добавлении правила.", geoOptions: "Параметры", geoDefSrc: "Источник тегов без имени", geoDefSrcHint: "Для тегов вида geosite:youtube. При смене прежние правила остаются со своим источником.",
    geoUsed: "Условий в правилах", geoKept: "{kept} из {total}", geoCatSite: "Категории доменов", geoCatIp: "Категории адресов", geoReady: "Готов", geoBusy: "Скачивается", geoFail: "Ошибка", geoIdle: "Не скачан", geoDef: "По умолчанию", geoWhole: "целиком", geoUpd: "Обновить", geoGet: "Скачать", geoDrop: "Удалить файлы", geoRemoved: "{name}: файлы удалены.", geoStarted: "Скачивание началось.", geoBusyNote: "Списки скачиваются. Правила подключатся сами, как только они будут готовы.",
    pkDomains: "доменов: {n}", pkOnlyIp: "только адреса", pkNoteBusy: "Список скачивается: {p}.", pkNoteFail: "Список пока не скачан: {err}.", pkNoteSave: "Список ещё не скачан: он загрузится, когда вы сохраните правило.", pkNoteAnyway: "Выбирать можно уже сейчас.", pkNoOwn: "Список по вашим ссылкам ещё не скачан. Пока доступны только популярные сервисы.", geoGot: "{a} МБ", geoGotOf: "{a} из {b} МБ", geoGotLine: "Скачано {p}", geoRetryAt: "Повторю сам в {time}.",
    pingMs: "{n} мс", pingTitle: "Время ответа {via} через этот туннель", pingNone: "Время ответа ещё не измерено",
    console: "AWG CONSOLE", refresh: "Обновить", logout: "Выход", save: "Сохранить", delete: "Удалить",
    up: "Включить", down: "Выключить", running: "Запущен", stopped: "Остановлен", never: "не было",
    ago_s: "{n} с назад", ago_m: "{n} мин назад", ago_h: "{n} ч назад", ago_d: "{n} дн назад",
    loading: "Загрузка…", back: "К списку",
    version: "Версия", language: "Язык", close: "Закрыть",
    navInfra: "ИНФРАСТРУКТУРА", navProfiles: "ПРОФИЛИ", navSystem: "СИСТЕМА", navDevices: "Устройства", navMonitor: "Мониторинг", navLog: "Журнал",
    logSub: "Последние 3000 сообщений, хранятся до перезапуска контейнера.",
    logAll: "Все", logWarn: "Предупреждения", logErr: "Ошибки", logSearch: "Поиск по журналу", logFollow: "Следить за новыми", logDownload: "Скачать", logEmpty: "Записей нет.", logNoMatch: "Нет записей под фильтр.", logShown: "Показано {n} из {all}", logLevel_info: "инфо", logLevel_warn: "внимание", logLevel_error: "ошибка", logLevel: "Уровень", 
    toolExtraTitle: "Дополнительные наборы", toolExtraSub: "Любой .dat (например geo-slim или russia-blocked) под своим тегом. Не больше 8 наборов.",
    toolExtraEmpty: "Наборов нет.", toolExtraAdd: "Добавить набор", 
    toolExtraHint: "В правилах категория пишется с тегом: {ex}:{tag}:категория.", toolKind: "Тип", toolTag: "тег", toolCats: "{n} кат.", toolNotLoaded: "не скачан",
    toolDevice: "Устройство", toolAnyDevice: "Любое устройство", toolPort: "Порт",
    toolExport: "Экспорт правил", toolImport: "Импорт правил", toolImported: "Правила из файла загружены в редактор. Проверьте и сохраните.", toolTooBig: "Файл больше 64 КБ.",
    toolBackupWarn: "В файле ключи туннелей и пароли, поэтому он шифруется. Открыть его можно только паролем копии: забытый пароль восстановить нельзя.",
    toolBackupGet: "Скачать копию", toolRestoreTitle: "Восстановление", toolRestoreSub: "Заменяет профили и все настройки копией. Логин и пароль администратора остаются текущими. Туннели перезапускаются.",
    toolRestoreFile: "Файл копии", toolRestore: "Восстановить", toolRestored: "Копия восстановлена.", toolNotBackup: "Это не файл резервной копии.", ovTunnels: "Туннели и группы", ovRules: "Правила маршрутизации", ovAllRules: "Все правила", 
    ovNoRules: "По правилам сейчас нет соединений.", ovBalance: "балансировка", ovOrdered: "по порядку", 
    monWin15: "15 минут", monWin60: "1 час", monPeak: "пик", 
    ovLoad: "Нагрузка", ovCpu: "CPU", ovMemSys: "ОЗУ системы", ovMemCt: "ОЗУ контейнера", ovLoadHint: "Процессор и память ядра, общего для контейнера и хоста (на MikroTik это роутер).",
    ovModel: "Модель", ovArch: "Архитектура", ovAppVer: "Версия awg31", ovDisk: "Диск с данными", ovDiskFree: "{free} свободно из {total}", ovCtSize: "Контейнер на диске",
    ovRoute: "Основной маршрут", ovRouteHint: "Через какой туннель или группу идёт трафик по умолчанию.", ovRouteNone: "Нет поднятых туннелей и групп.", 
    roleAdmin: "администратор", win5: "5м", win15: "15м", win60: "1ч", heroOk: "Всё работает", heroLive: "Автообновление 5 с", heroStale: "Данные устарели",
    lvOk: "Норма", lvWarn: "Высокая", lvCrit: "Критично", kpiCpu: "Процессор", kpiRouter: "Роутер ", kpiHost: "Нагрузка хоста",
    kpiMemR: "Память роутера", kpiMem: "Память", kpiCt: "Контейнер", kpiOfMem: " памяти", kpiDisk: "Диск", ofWord: " из ",
    factUptime: "Работает", tcTitle: "Скорость трафика",
    tcRx: "Получение ", tcTx: "Отправка ", tcGot: "Получено через туннели", tcSent: "Отправлено через туннели", tcPeak: "Пик за период", 
    cnFrom: "от устройств локальной сети", cnRoutes: "Маршрутов в таблицах", themeToLight: "Включить светлую тему", themeToDark: "Включить тёмную тему",
    trTitle: "Как получилось", trOff: "Маршрутизация по правилам выключена: весь трафик идёт в основной туннель", trName: "Имя из ответов DNS: {v}", trSkipped: "Не подошли по устройству, порту или протоколу: правил {n}",
    trScopeNo: "Правила с условием {scope}: совпадений нет", trScopeYes: "Правило с условием {scope}: {by}", trLearned: "Адрес запомнен из ответа DNS для {by}", trGeneralNo: "Общие правила ({n}): совпадений нет",
    trGeneralYes: "Общее правило: {by}", trDefault: "Сработало действие для остального трафика", trLine: "строка {n}", exDirect: "Выйдет мимо VPN, через роутер",
    exDrop: "Заблокировано правилом", exTunnel: "Выйдет через туннель {name}", exGroup: "Выйдет через группу {name}", exPrimary: "это основной маршрут",
    exBlocked: "Не выйдет: туннель {name} не работает, kill switch не выпускает трафик мимо VPN", exNoTunnel: "Туннель {name} не работает, kill switch выключен: трафик пойдёт обычным маршрутом контейнера", exNone: "не выбран", monWhy: "Почему так?",
    monWhyHide: "Скрыть", delTitleProfile: "Удалить профиль {name}?", delTitleGroup: "Удалить группу {name}?", delTitleDevice: "Удалить устройство {name}?",
    delConf: "Конфигурация и ключи будут стёрты. Вернуть их можно только из резервной копии.", delUp: "Туннель сейчас работает и будет остановлен.", delPrimary: "Это основной маршрут: трафик по умолчанию останется без туннеля, пока не выбран другой.", delSub: "Подписка профиля тоже будет удалена.",
    delGroups: "Участник групп: {names}. Он будет убран из них.", delRules: "На удаляемое ссылаются правила ({n}):", delRulesKill: "Правила останутся, но их трафик будет блокироваться (kill switch), пока вы их не измените.", delRulesNoKill: "Правила останутся, но их трафик пойдёт основным маршрутом, пока вы их не измените.",
    delRulesDev: "Правила останутся, но перестанут действовать, пока вы не измените в них устройство.", delFree: "Правила и группы на него не ссылаются.", delLater: "Изменение вступит в силу после «Сохранить».", delMore: "и ещё {n}",
    upTitle: "Вышла версия {v}", upNow: "Сейчас установлена {v}. Обновление ставите вы сами: контейнер себя не обновляет. Данные в /data сохраняются.", upNotes: "Что нового", upHow: "Как обновить",
    upHide: "Скрыть до следующей версии", upMikrotik: "MikroTik, терминал RouterOS", upDocker: "Docker, в каталоге с проектом", upCard: "Обновления",
    upToggle: "Проверять новые версии", upToggleHint: "Раз в сутки один запрос к api.github.com. Версия и сведения об установке в нём не передаются.", upLocked: "Выключено переменной UPDATE_CHECK.", upCheck: "Проверить сейчас",
    upLatest: "Последняя версия", upSaved: "Настройка сохранена.", upChecked: "Проверено: последняя версия {v}.",
    ntEv_new_version: "Вышла новая версия awg31",
    secTunnels: "Туннели", tabProfiles: "Профили", tabGroups: "Группы", tabRules: "Правила",
    tabLists: "Списки и DNS", tabTrace: "Проверка маршрута", tabTraffic: "Трафик и нагрузка", tabMap: "Карта соединений",
    tabState: "Состояние", tabBackup: "Резервные копии", tabAccess: "Доступ", leaveTitle: "Уйти без сохранения?",
    leaveText: "На этой странице есть несохранённые изменения. Если уйти, они пропадут.", leaveStay: "Остаться", leaveGo: "Уйти", wzTitle: "Настройка по шагам", wzOpen: "Открыть мастер", wzManual: "Добавить профиль вручную", wzLead: "Мастер проведёт по шагам: туннель, что пускать через VPN, роутер и проверка.", wzClose: "Закрыть мастер", wzBack: "Назад", wzSkip: "Пропустить", wzNext: "Далее", wzDone: "Готово", wzWait: "Подождите…", wzConnect: "Подключить", wzS_tunnel: "Туннель", wzS_rules: "Что через VPN", wzS_router: "Роутер", wzS_check: "Проверка", wzTunT: "Подключите туннель", wzTunH: "Нужна ссылка подписки из панели AWG Console или файл .conf вашего сервера.", wzTunHave: "Туннель уже есть", wzTunHaveH: "Можно идти дальше или добавить ещё один.", wzTunMore: "Добавить ещё", wzURLH: "Конфиг скачается сам и будет обновляться каждые 15 минут.", wzFile: "Выбрать файл", wzTaken: "Профиль {name} уже есть: выберите другое имя", wzNeedURL: "Вставьте ссылку подписки", wzRulT: "Что пускать через VPN", wzRulH: "Это можно изменить в любой момент на странице «Правила».", wzG_pick: "Только выбранное", wzGH_pick: "Остальные сайты открываются напрямую.", wzG_ru: "Всё, кроме российского", wzGH_ru: "Российские сайты и адреса идут напрямую.", wzG_all: "Весь трафик", wzGH_all: "Правила выключены, через VPN идёт всё.", wzRulHave: "Сейчас правил: {n}. Они останутся, новые добавятся в конец.", wzTopicsH: "Отдельные сайты, устройства и другие списки добавляются на странице «Правила».", wzRuH: "Добавится правило «Россия» по спискам Loyalsoldier: домены и IP-адреса.", wzNeedTopic: "Отметьте хотя бы одну тему или выберите другой вариант", wzRosT: "Настройте роутер", wzRosH: "Роутер будет направлять в контейнер только нужные адреса, контейнер сам ведёт их список.", wzRosHAll: "Роутер будет направлять в контейнер весь интернет-трафик сети LAN.", wzRos1: "Скопируйте команды", wzRos1H: "Повторный запуск ничего не портит: существующие правила не дублируются.", wzRos2: "Вставьте их в терминал роутера", wzRos2H: "WinBox → New Terminal. Затем вернитесь сюда и нажмите «Проверить связь».", wzRos2HAll: "WinBox → New Terminal. Затем вернитесь сюда и нажмите «Далее».", wzRosCheck: "Проверить связь", wzHostH: "Адрес роутера со стороны контейнера. Обычно менять не нужно.", wzRosSafe: "Настройки IP → DNS не меняются. Пользователь awg31 входит только с адреса контейнера. Отпечаток сертификата роутера запоминается: подмену контейнер заметит.", wzRosSafeAll: "Настройки IP → DNS не меняются.", wzRosNoTLS: "Роутер не ответил по HTTPS ({err}). Проверьте, что команды выполнены без ошибок. Если служба www-ssl была включена раньше, добавьте в её Available From адрес контейнера.", wzRosHave: "Роутер уже подключён", wzRosHaveH: "Можно идти дальше или настроить связь заново.", wzRosAgain: "Настроить заново", wzChkT: "Проверка", wzCOk: "Всё работает. Откройте нужный сайт с телефона или компьютера в домашней сети.", wzCOkDocker: "Туннель работает.", wzCWait: "Почти готово: проверка обновляется сама.", wzCBad: "Есть, что исправить. Остальное продолжает работать.", wzCTun: "Туннель {name}", wzCTunNo: "Туннеля нет", wzCTunNoH: "Вернитесь к первому шагу или добавьте профиль.", wzCDown: "Туннель остановлен.", wzCHand: "Ждём ответа сервера. Если это длится больше минуты, проверьте конфиг и доступность сервера.", wzCPing: "Сервер отвечает, интернет через туннель есть: {n} мс.", wzCHs: "Сервер ответил {ago}.", wzCRules: "Правила", wzCRulesOk: "Действуют: правил {n}, маршрутов {r}.", wzCRos: "Роутер", wzCRosNo: "Не подключён: контейнер не может заполнять список адресов.", wzCSync: "Первая синхронизация.", wzCRosOk: "{who}, адресов в списке: {n}.", ntEv_subscription_traffic: "Трафик подписки на исходе", ntEv_subscription_expiry: "Срок подписки подходит к концу", netInFree: "все туннели, включая интернет через дом",
    startTitle: "С чего начать",
    startOpen: "Открыть", autostartL: "Включать при старте",
    cfgSummary: "Параметры", moreSecurity: "Безопасность ссылки", moreTuning: "Тонкая настройка", moreLimits: "Пределы и адреса",
    subBindShort: "Ссылка привяжется к этому контейнеру при первом запросе.", modeConfH: "Готовый файл от вашего сервера", modeSubH: "Ссылка из AWG Console, обновляется сама", accSession: "Сеанс",
    foInterval1: "Проверка", foTuneSum: "Проверка раз в {a} с, сбой после {b} неудач, пауза {c} с", grpNameHint: "В правилах пишется как PROXY@{name}.", grpHashNow: "Соединения распределяются {v}.",
    geoCustom: "Свои ссылки", 
    polGeoEvery1: "Обновлять базы",
    uHours: "ч", traceHint: "Введите сайт или IP: контейнер пройдёт весь путь, обратится к сайту и назовёт место, где путь обрывается.", mapHint: "Кто из устройств куда ходит, по какому правилу и через какой туннель.", mapVpn: "Через VPN",
    mapIdle: "Показывать без трафика", mapSummary: "Сейчас", mapPick: "Нажмите на карточку, чтобы увидеть её путь и соединения.", mapLegend: "Толщина линии — число соединений, цвет — выход: янтарный через VPN, зелёный напрямую, красный заблокировано.",
    mapGroup: "группа туннелей", mapFiltered: "Только: {name}", mapName: "Дать имя устройству",
    rosNotLinked: "Роутер не подключён", rosNotLinkedHint: "Контейнер не передаёт роутеру списки адресов. Укажите доступ к REST API и способ синхронизации.", rosGoConnect: "Подключить роутер", rosConnect: "Подключение",
    rosConnectHint: "Доступ контейнера к REST API роутера.", rosSyncT: "Синхронизация", rosSetupT: "Установка на роутере", rosLimSum: "До {a} сетей и {b} доменов, адреса хранятся {c} мин",
    ntWhere: "Куда отправлять", ntCounts: "Отправлено / ошибок / пропущено", devNone: "Устройств пока нет", 
    mapEmpty: "Карта пока пуста", mapEmptyHint: "Здесь появятся устройства, правила и туннели, как только через контейнер пойдёт трафик.",
    pkTopics: "Темы", pkPop: "Популярные", pkTopic: "тема", pkInTopic: "входит в тему", pkInRules: "уже есть в правилах", pkWhole: "Вся тема «{name}»", pkWholeHint: "{n} сайтов одним условием, новые добавятся сами",
    pkShowMore: "Показать ещё, осталось {n}", pkMany: "{a} и ещё {n}", pkManual: "Добавить вручную", pkManualHint: "Домен, сеть или категория", pkScope: "Устройства и порты", pkScopeHint: "Сузить правило: кому и на какие порты", rtSec_other: "Другие",
    tp_ai: "Нейросети", tp_socials: "Соцсети", tp_messengers: "Мессенджеры", tp_video: "Кино и видео", tp_music: "Музыка", tp_games: "Игры", tp_news: "Новости", tp_education: "Образование", tp_art: "Книги и арт", tp_anime: "Аниме", tp_tools: "Сервисы", tp_hosting: "Хостинг", tp_finance: "Финансы", tp_shop: "Магазины", tp_torrent: "Торренты", tp_casino: "Казино", tp_porn: "Для взрослых",
    geoAbout_loyalsoldier: "Популярные сервисы, страны, реклама", geoAbout_iplist: "Сайты по темам, со значками", geoAbout_runetfreedom: "Заблокированное в России и популярные сервисы", geoAbout_custom: "Свои файлы geosite и geoip", 
    geoWhatSite: "домены", geoWhatIp: "адреса и сети", 
    extraNav: "Свои наборы", pkBoth: "домены и адреса",
    peersT: "Пиры", bkMake: "Создать копию",
    ovChAll: "Весь трафик", ovChVpn: "Через туннели", ovChannel: "Канал", ovPeriod: "Период", ovWin5: "5 минут", ovWin30: "30 минут",
    ovConns: "Соединения", ovConnsNone: "conntrack недоступен", ovRulesT: "Правила", 
    ovLearned: "Адреса по доменам", ovRos: "Адреса в RouterOS", ovRosOff: "интеграция выключена",
    ovSubs: "Подписки", ovSubTraffic: "Трафик", ovSubLeft: "До окончания", ovSubForever: "бессрочно", ovSubDays: "{d} дн. · до {date}", ovSubToday: "сегодня · до {date}",
    ovSubExpired: "срок истёк", ovSubQuota: "лимит исчерпан", ovSubOf: "{used} из {total}", ovSubUnlim: "{used} · без лимита", ovSubUpDown: "↑ {up} · ↓ {down}",
    ovSubAt: "по данным сервера подписки на {at}",
    monVpn: "через VPN", monNoData: "Замеров пока нет: первые точки появятся через несколько секунд.",
    monDevices: "Устройства", monRules: "Правила", monOuts: "Выход",
    monSearch: "Устройство, домен, правило или туннель",
    monDefault: "по умолчанию", monDirect: "Напрямую", monDrop: "Блок", monVpnOut: "VPN", monMore: "ещё {n}",
    monStatConns: "соединений",
    monNoConntrack: "Таблица соединений (conntrack) недоступна: ядро не отдаёт /proc/net/nf_conntrack, и утилиты conntrack нет. Трафик по-прежнему считается.",
    monNoFlows: "Соединений клиентов сейчас нет. Здесь видно только то, что проходит через контейнер.",
    monConnTitle: "Соединения", monColDev: "Устройство", monColDst: "Назначение", monColRule: "Правило", monColOut: "Выход", monColBytes: "Объём", monColN: "Соед.", monShown: "Показаны {n} крупнейших из {m}: уточните поиск.",
    monNoBytes: "Учёт объёма в conntrack выключен, видно только число соединений.",
    devSub: "Имена и адреса устройств LAN: для правил по устройствам и мониторинга.",
    devName: "Имя", devAddr: "IP или сеть", devKind: "Тип", devAdd: "Добавить устройство",
    devFromDhcp: "Из DHCP роутера", devSaved: "Устройства сохранены.", devRemove: "Удалить {name}",
    devHint: "Закрепите адрес на роутере (статическая аренда DHCP): правило действует, пока у устройства этот IP. Можно указать и сеть.",
    devLeasesTitle: "Аренды DHCP роутера", devLeasesHint: "Отметьте устройства и нажмите «Добавить выбранные». Уже добавленные адреса скрыты.",
    devLeasesAdd: "Добавить выбранные", devLeasesNone: "Новых аренд нет: все адреса уже в списке.", devLeasesStatic: "статическая",
    devUsed: "в правилах: {n}",
    devKind_pc: "Компьютер", devKind_laptop: "Ноутбук", devKind_phone: "Телефон", devKind_tablet: "Планшет", devKind_tv: "Телевизор",
    devKind_console: "Приставка", devKind_speaker: "Колонка", devKind_nas: "NAS", devKind_printer: "Принтер", devKind_camera: "Камера",
    devKind_router: "Роутер", devKind_wifi: "Точка доступа", devKind_iot: "Умный дом", devKind_other: "Другое",
    navOverview: "Обзор", navAll: "Все профили", navMaint: "Обслуживание",
    // уведомления
    navNotify: "Уведомления", 
    ntEnabled: "Отправлять уведомления", ntKind: "Куда отправлять", ntKind_telegram: "Telegram", ntKind_json: "Webhook (JSON)", ntKind_text: "Webhook (простой текст)",
    ntToken: "Токен бота", ntTokenHint: "Создайте бота у @BotFather и вставьте его токен. Хранится в контейнере и в резервной копии, обратно не показывается.",
    ntTokenKept: "сохранён — оставьте пустым",
    ntChat: "Чат", ntChatHint: "Числовой ID чата или группы (у групп он со знаком минус) либо @имя_канала. Сначала напишите боту любое сообщение, иначе он не сможет писать вам.",
    ntURL: "Адрес приёма", ntURLKept: "сохранён: {url}",
    ntURLHint_json: "https://… (в локальной сети можно и обычный http, но только с IP-адресом). Адрес часто содержит токен, поэтому он хранится как секрет и не показывается. Отправляются поля event, subject, detail, time и text (его же понимают Slack, Mattermost, а в поле content — Discord).",
    ntURLHint_text: "https://… (в локальной сети можно и обычный http, но только с IP-адресом), например тема на ntfy. Адрес хранится как секрет и не показывается. Отправляется только строка сообщения.",
    ntName: "Подпись", ntNameHint: "Необязательно: добавляется в начало сообщения, например имя роутера.", ntLang: "Язык сообщений", ntLang_ru: "Русский", ntLang_en: "English",
    ntEvents: "О чём сообщать",
    ntEv_tunnel_down: "Туннель перестал работать", ntEv_tunnel_up: "Туннель снова работает", ntEv_failover_switch: "Переключён основной туннель",
    ntEv_no_tunnels: "Не осталось исправных туннелей", ntEv_subscription_error: "Подписка перестала обновляться", ntEv_geo_error: "Базы geo не обновились", ntEv_test: "Проверка",
    ntDirect: "Отправляет сам контейнер, мимо туннелей VPN. Если Telegram заблокирован, укажите адрес на своём сервере.",
    ntLimit: "До 10 сообщений подряд, потом по одному в 30 секунд.",
    ntSaved: "Настройки уведомлений сохранены.", ntTest: "Отправить проверку", ntTestOk: "Проверочное сообщение отправлено.",
    ntStatus: "Состояние отправки", ntLastOk: "Последняя удачная отправка", ntLastErr: "Последняя ошибка", ntLastEvent: "Последнее событие",
    // вход и настройка
    loginTitle: "Вход администратора", loginLead: "Управляйте профилями AmneziaWG 3.1, подпиской панели и автозапуском туннелей в одной консоли.",
    f1: "Профили .conf и автозапуск после перезагрузки", f2: "Подписка с вашей панели по HTTPS", f3: "Строгая проверка конфигов и TLS",
    accessEyebrow: "AMNEZIAWG 3.1 / ACCESS", accessTitle: "Доступ к консоли", accessLead: "Введите логин и пароль администратора.",
    user: "Логин", password: "Пароль", signIn: "Войти",
    setupTitle: "Первичная настройка", setupLead: "Токен настройки одноразовый и напечатан в журнале контейнера: docker logs awg31.",
    setupEyebrow: "AMNEZIAWG 3.1 / SETUP", setupToken: "Токен настройки", passwordNew: "Новый пароль (не короче 10 символов)",
    passwordRepeat: "Повторите пароль", createAdmin: "Создать администратора", passwordsDiffer: "Пароли не совпадают.",
    // обзор
    overviewTitle: "Обзор", statTunnels: "Туннели", 
    statHandshake: "Рукопожатие", 
    manage: "Управление", rx: "Получение", tx: "Отправка", handshake: "Рукопожатие",
    noProfiles: "Профилей пока нет", noProfilesHint: "Добавьте .conf или подключите подписку вашей панели.", addProfile: "Добавить профиль",
    statusTitle: "Состояние системы", level_ok: "В норме", level_warn: "Внимание", level_crit: "Сбой", level_info: "Нет данных",
    sumOk: "Все запущенные туннели работают", sumOkDetail: "Запущено {up} из {total}, у каждого свежее рукопожатие.",
    sumEmpty: "Профилей пока нет", sumEmptyDetail: "Добавьте профиль, и здесь появится состояние туннелей.",
    sumNoneUp: "Ни один туннель не запущен", sumNoneUpDetail: "Профилей: {total}. Включите нужный туннель в списке профилей.",
    sumWait: "Нет свежего рукопожатия", sumWaitDetail: "Ждут рукопожатия: {names}. Свежим считается рукопожатие не старше {min} мин.",
    sumErr: "Есть профили с ошибкой", sumErrDetail: "Проверьте: {names}.", sumSubErr: "Подписка не обновилась",
    sumTunnelErr: "Не удалось получить состояние туннелей", sumNetErr: "Ошибка маршрутизации",
    sumLost: "Нет связи с демоном", sumLostDetail: "Данные не обновлялись {s} с. Повторяю каждые 5 с.",
    stWaiting: "Ждёт рукопожатия", stError: "Ошибка", 
    fltLabel: "Фильтр по состоянию", fltAll: "Все", fltLive: "Работают", fltWait: "Ждут рукопожатия", fltStopped: "Остановлены", fltBad: "С ошибкой",
    noMatch: "В этом фильтре профилей нет", showAll: "Показать все", shownOf: "Показано {n} из {m}", moreActions: "Ещё действия",
    // профили
    colName: "Имя", colAddress: "Адрес", colState: "Состояние", colTraffic: "Трафик", colSub: "Подписка", colActions: "Действия",
    subOff: "вручную", subNone: "нет", profileMissing: "Профиль не найден",
    tabOverview: "Обзор", tabConfig: "Конфигурация", tabSub: "Подписка",
    noConfigYet: "Конфигурации ещё нет: она придёт по подписке или вставьте .conf.",
    peerEndpoint: "Endpoint", peerHandshake: "Рукопожатие", peerTraffic: "Трафик", peerAllowed: "AllowedIPs", peerKey: "Ключ пира",
    cfgAddresses: "Адреса", cfgEndpoints: "Endpoints", cfgObf: "Обфускация", cfgPsk: "PresharedKey", 
    on: "включена", off: "нет", present: "есть", absent: "нет", 
    // конфиг
    cfgTitle: "Заменить конфигурацию", cfgHint: "Приватные ключи нигде не показываются, поэтому конфиг заменяется целиком: вставьте новый .conf.",
    cfgHooks: "Строки PreUp/PostUp/PreDown/PostDown запрещены: NAT и подгонку MSS контейнер настраивает сам.",
    cfgPlaceholder: "[Interface]\nPrivateKey = …\nAddress = …\n\n[Peer]\nPublicKey = …\nEndpoint = …\nAllowedIPs = …", cfgSaved: "Конфигурация сохранена.",
    cfgSavedRestart: "Конфигурация сохранена. Перезапустите туннель, чтобы применить её.", cfgEmpty: "Вставьте текст конфигурации.",
    // подписка
    subTitle: "Подписка панели", subHint: "Контейнер сам забирает актуальный .conf по ссылке из вашей панели AWG Console (Подписка для роутера).",
    subBind: "Ссылка привязывается к этому контейнеру при первом запросе: он отправляет панели постоянный ID устройства (заголовок X-AWG31-Device, в нём только хэш). С другого устройства та же ссылка получит отказ 409. Если роутер заменён, отвяжите ссылку в панели (страница клиента, «Отвязать») или получите новую; ID устройства в резервную копию не входит.",
    subUrl: "Ссылка подписки", subUrlKeep: "Оставьте пустым, чтобы сохранить текущую ссылку: она скрыта, потому что токен панели лежит прямо в ней.",
    subUrlNew: "https://ваш-сервер/sub/awg0/…", subToken: "Токен (если сервер требует отдельный)", subTokenSet: "•••••• сохранён", subClearToken: "Удалить сохранённый токен",
    subPin: "Отпечаток сервера (пин)", subPinHint: "Для самоподписанного сертификата: sha256//… из панели или SHA-256 сертификата (64 hex).",
    subInterval: "Автообновление", subIntervalOff: "Выключено (только вручную)", subInsecure: "Не проверять сертификат TLS (небезопасно)",
    subInsecureHint: "Только если нет пина. Подмена сервера станет возможной.", subSave: "Сохранить подписку", subSync: "Обновить сейчас", subRemove: "Удалить подписку",
    subSaved: "Подписка сохранена.", subSynced: "Профиль обновлён из подписки.", subSyncedSame: "Подписка проверена: изменений нет.", subRemoved: "Подписка удалена.",
    subLast: "Последняя проверка", subLastError: "Ошибка", 
    minutes: "{n} мин", hours: "{n} ч", days: "{n} сут",
    // новый профиль
    newTitle: "Новый профиль", newSub: "Вставьте готовый .conf или подключите подписку панели.", profileName: "Имя профиля",
    nameHint: "Латиница, цифры, _ и -, до 15 символов: это и имя интерфейса.", modeConf: "Вставить .conf", modeSub: "Подписка панели", create: "Создать профиль",
    created: "Профиль создан.", needName: "Укажите имя профиля.",
    // действия
    upDone: "Туннель {name} включён.", downDone: "Туннель {name} выключен.", deleted: "Профиль {name} удалён.",
    // обслуживание
    pwTitle: "Пароль администратора",
    pwCurrent: "Текущий пароль", pwNew: "Новый пароль", pwRepeat: "Повторите новый пароль", pwChange: "Сменить пароль",
    pwChanged: "Пароль изменён, остальные сессии завершены.", navFailover: "Резервирование", primary: "Основной", primaryHint: "Туннель, в который сейчас идёт трафик LAN", makePrimary: "Сделать основным",
    primaryDone: "Трафик LAN переведён в туннель {name}.",
    foCheckNow: "Проверить сейчас", foChecked: "Проверка выполнена.", foSaved: "Настройки резервирования сохранены.",
    foNoGateway: "Резервирование работает только в режиме шлюза: включите AWG_AUTO_ROUTE и проверьте LAN-интерфейс на странице «Обслуживание».",
    foMode: "Режим", fo_mode_off: "Вручную", fo_mode_standby: "Горячий резерв", fo_mode_switch: "Переключение",
    foModeNote_off: "Туннели включаются и выбираются основным вручную.",
    foModeNote_standby: "Все туннели из списка включены; при сбое трафик мгновенно уходит в следующий.",
    foModeNote_switch: "Включён только основной; при сбое он выключается и включается следующий.",
    foTrigger: "Признак сбоя", fo_trigger_hybrid: "Рукопожатие и проба", fo_trigger_handshake: "Только рукопожатие", fo_trigger_probe: "Только проба",
    foProbe: "Цели пробы (IP:порт, до 4)", foProbeHint: "TCP-соединение через туннель; хватает ответа одного адреса. Только IP, через запятую.",
    foInterval: "Период проверки, с", foThreshold: "Неудач подряд до переключения", foCooldown: "Пауза после сбоя, с",
    foHsMax: "Макс. возраст рукопожатия, с", foGrace: "Ожидание первого рукопожатия, с",
    foFailback: "Возвращаться к более приоритетному туннелю", foFailbackHint: "Когда он снова исправен и пауза закончилась. Только для горячего резерва.",
    foSave: "Сохранить", foSettings: "Настройки", foPriority: "Порядок и состояние",
    foPrioritySub: "Первый — самый приоритетный. Исключённые туннели монитор не трогает.",
    foColRank: "№", foColCheck: "Проверка", foUp: "Выше", foDown: "Ниже", foExclude: "Исключить", foInclude: "Добавить",
    foSwitches: "Переключений", foLastCheck: "Последняя проверка", foEvery: "каждые {n} с",
    foCooldownLeft: "пауза ещё {n} с", foProbeOk: "проба {ms} мс · {via}", foProbeFail: "проба не прошла",
    foState_healthy: "Исправен", foState_starting: "Запускается", foState_failing: "Сбои", foState_unhealthy: "Неисправен",
    foState_cooldown: "Пауза", foState_down: "Не включён", foState_excluded: "Не участвует",
    navPolicy: "Маршрутизация", polSub: "Правила по доменам, geosite, geoip и сетям: что идёт через VPN, что мимо, что блокируется.",
    polNoGateway: "Правила работают только в режиме шлюза: включите AWG_AUTO_ROUTE и проверьте LAN-интерфейс на странице «Обслуживание».",
    polDefault: "Остальной трафик", 
    polLearned: "Выучено адресов", polQueries: "DNS-запросов",
    polDnsOff: "DNS-форвардер выключен",
    polAct_proxy: "через VPN", polAct_direct: "мимо VPN", polAct_drop: "блокировать",
    polEnable: "Включить маршрутизацию по правилам", polEnableHint: "Без неё весь трафик LAN идёт в основной туннель.",
    polDefaultHint: "Для всего, что не совпало ни с одним правилом.", polGeoKeepFull: "Хранить базы целиком", polGeoKeepFullHint: "Иначе на диске только категории из правил. У runetfreedom это 1,5 МБ вместо 90.", polGeoCompactOf: "хранится {kept} из {total} категорий",
    polGeoEveryHint: "0 — только вручную.",
    polRulesHint: "ДЕЙСТВИЕ УСЛОВИЕ. Действия: PROXY, PROXY@туннель или PROXY@группа, DIRECT, DROP. Условия: domain:, full:, keyword:, geosite:, geoip:, сеть или IP. Для доменов — первое совпавшее правило, для адресов — самый точный префикс. # — комментарий.",
    cov_ip: "Есть список IP", cov_self: "IP узнаёт сам", cov_dns: "По запросам DNS", cov_part: "Частично", covWhyOff: "IP сайтов контейнер не узнаёт и запросов DNS от устройств не видит. Включите «Адреса для правил» на странице DNS.",
    covWhyKeyword: "условие по ключевому слову работает, только если DNS устройств идёт через контейнер.", covWhyMany: "в списках доменов: {all}, контейнер проверяет: {n}. Остальные пройдут мимо VPN, если для них нет списка IP.",
    covWhyHard: "часть серверов работает на поддоменах, имена которых заранее неизвестны. Их адреса пройдут мимо VPN.", covTwin: "В IPList их адреса есть.", covTake: "Взять из IPList", covMoved: "Условия заменены на IPList. Сохраните правила.", covMore: "Ещё правил с неполными адресами: {n}",
    rsTitle: "Адреса для правил", rsHint: "Контейнер сам узнаёт IP сайтов из правил и заполняет address-list или BGP. Устройствам менять DNS не нужно.", rsOn: "Узнавать IP сайтов самому", rsOnHint: "Раз в 10 минут, через «DNS мимо VPN»; если он без шифрования — через VPN. Адрес помнится сутки.",
    rsNow: "Сейчас", rsCount: "Доменов: {n} · адресов: {a}", rsSkipped: "Не вошло в предел 1000 доменов: {n}", rsAt: "Обновлено {at}", rsWait: "Собираю адреса…", rsFail: "DNS не отвечает", rsRulesOff: "Правила выключены",
    rosBgpLeak: "Если контейнер остановится, его маршруты пропадут и трафик пойдёт мимо VPN. В режиме Address-List он в этом случае блокируется.", rosBgpNoPass: "Пароль роутера не задан: анонсы BGP работают и без него, перенаправление DNS — нет.",
    bgpTitle: "BGP-серверы", bgpHint: "Контейнер получает от них списки сетей. Куда их направить, решают правила: сами по себе маршруты ничего не меняют.", bgpAdd: "Добавить сервер", bgpEmpty: "Серверов пока нет", bgpEmptyHint: "Подойдут antifilter.download, antifilter.network или ваш собственный BGP-сервер.",
    bgpNets: "Получено сетей", bgpLists: "Списков", bgpChanged: "Последнее изменение", bgpSince: "Подключён", bgpEdit: "Настроить", bgpClose: "Свернуть", bgpNew: "Не сохранён", bgpOff: "Выключен", bgpInRules: "Его списки стоят в правилах", bgpKept: "Работает прежний список",
    bgpDropped: "Не вошло в предел: {n}", bgpRefused: "Отклонено частных, служебных и слишком крупных сетей: {n}", bgpFormHint: "Готовые серверы заполняются сами, свой вписывается вручную.", bgpAddrHint: "IPv4 или IPv4:порт. Обычный порт — 179.", bgpRemoteAS: "AS сервера",
    bgpLocalHint: "Любой из 64512–65534, кроме AS сервера.", bgpVia: "Подключаться", bgpViaHint: "BGP не шифруется: напрямую провайдер видит соединение и может его закрыть.", bgpViaOpt_vpn: "Через VPN", bgpViaOpt_direct: "Напрямую, мимо VPN", bgpViaOpt_auto: "Сначала через VPN, не вышло — напрямую",
    bgpVia_vpn: "через VPN", bgpVia_direct: "напрямую", bgpVia_auto: "через VPN или напрямую", bgpPass: "Пароль (MD5)", bgpPassHint: "Нужен, только если его требует сервер.", bgpPassNone: "не задан", bgpPassDrop: "Убрать сохранённый пароль", bgpLimitHint: "Если сервер пришлёт больше, лишнее не принимается.",
    bgpOn: "Получать списки", bgpCheckOK: "Отвечает {via}", bgpSaved: "BGP-серверы сохранены.", bgpNoGateway: "BGP-серверы работают только в режиме шлюза.", bgpAll: "всё, что прислал сервер", bgpMark: "метка {tag}", pkNets: "сетей: {n}", geoAbout_bgp: "Списки внешних BGP-серверов",
    dnsProxyHint: "Для сайтов, которые идут через VPN. Запрос уходит внутри туннеля.", dnsDirectHint: "Для сайтов, которые открываются напрямую, и для самого контейнера. Без шифрования эти запросы видит провайдер.",
    dnsSaved: "Настройки DNS сохранены.", dnsCheck: "Проверить", dnsChecking: "Проверяю…", dnsAnswers: "Отвечает · {ms} мс", dnsSilent: "Не работает", dnsServer: "Сервер", dnsOwn: "Свой сервер", dnsOwnHint: "IP, https://…/dns-query (DoH) или tls://… (DoT).", dnsOwnAddr: "Адрес сервера",
    dnsOwnIP: "IP сервера", dnsOwnIPHint: "Сохранится статической записью для {name}: контейнер не будет искать его открытым запросом.", dnsEnc: "Шифрование", dnsEncHint: "DoH идёт по порту 443, DoT — по порту 853.", dnsPlain: "Без шифрования",
    dnsPin: "Отпечаток сертификата", dnsPinHint: "Нужен только для самоподписанного: тогда доверие лишь этому сертификату.", dnsBackup: "Запасной сервер", dnsBackupHint: "Если основной не ответил. Шифрование такое же.", dnsNone: "Нет",
    dnsCert: "Сертификат", dnsCertPlain: "Без шифрования проверять нечего", dnsCertOK: "Проверен, действует до {until}", dnsCertPinned: "Совпал с отпечатком, действует до {until}", dnsCertNone: "Не проверен: сервер не принят", dnsCertLater: "Проверяется при каждом соединении", dnsFp: "Отпечаток сервера:",
    dnsNoteQuad9: "блокирует опасные сайты", dnsNoteAdguard: "убирает рекламу", dnsRecTitle: "Статические записи", dnsRecHint: "Имя и его IP. Эти имена контейнер берёт отсюда и никого не спрашивает; ваши записи отвечают и устройствам дома.",
    dnsRecAdd: "Добавить запись", dnsRecName: "Имя", dnsRecBuiltin: "Встроенная: {name}", dnsRecEdit: "Изменить", dnsRecEmpty: "Записей нет.", dnsLocalTitle: "Домашние имена", dnsLocalHint: "Имена ваших устройств знает роутер, а не серверы в интернете.",
    dnsLocalLabel: "Спрашивать у роутера", dnsLocalNote: "Домены через запятую. Пусто — роутер не спрашивать.",
    polProxyDNS: "DNS через VPN", polDirectDNS: "DNS мимо VPN",
    polSaved: "Правила сохранены.", polSavedWarn: "Правила сохранены, но:",
    polTestLabel: "Сайт или IP", polTestBtn: "Проверить", 
    // редактор маршрутов
    rtAdd: "Добавить сервис", rtSearch: "Поиск по правилам", rtFltAll: "Все", rtFltProxy: "Через VPN", rtFltDirect: "Напрямую", rtFltDrop: "Блок", rtFltOff: "Выключены", rtFltDevs: "С устройствами", rtFltExtra: "С портами", rtHits: "Соединений по этому правилу сейчас: {n}",
    rtColDevices: "Устройства", rtAllDevices: "Все устройства", rtNDevices: "{n} устр.", rtDevicesOf: "Устройства правила «{name}»",
    rtScopeAll: "Все устройства", rtScopeSearch: "Поиск устройства", rtScopeChosen: "Выбрано: {n}",
    rtScopeReset: "сбросить", rtScopeNoDevices: "Устройств пока нет: добавьте их на странице «Устройства».", rtScopeGoDevices: "Открыть «Устройства»",
    rtPorts: "Порты назначения", rtPortsHint: "Например 443 или 27000-27100 через запятую. Пусто — любые.", rtNet: "Протокол",
    rtNetAny: "Любой", rtNetTcp: "TCP", rtNetUdp: "UDP", rtNetBoth: "TCP и UDP", rtPortsBad: "Порты: число 1–65535 или диапазон, например 8000-8100",
    rtScopeMixed: "У условий этого правила разные ограничения. После «Готово» у всех будет одно.",
    rtScopeNote: "Правило с устройствами или портами проверяется раньше общих: для этих устройств оно главнее.",
    rtScopeEmpty: "Выключите «Все устройства» и выберите хотя бы одно устройство.",
    rtColService: "Сервис", rtColConds: "Условия", rtColDest: "Куда", rtColOn: "Вкл.",
    rtDestProxy: "Через VPN", rtTunnels: "Туннели", rtGroups: "Группы", rtDestDirect: "Напрямую", rtDestDrop: "Блокировать", rtMixed: "Разные", rtGone: "такого нет",
    rtDestOf: "Куда направить: {name}", rtToggleOn: "Включить правило: {name}", rtToggleOff: "Выключить правило: {name}", rtStateOn: "включено", rtStateOff: "выключено",
    rtGrip: "Переместить: {name}. Позиция {n} из {m}. Стрелки вверх и вниз меняют порядок.", rtGripLocked: "Порядок нельзя менять, пока включён поиск или фильтр",
    rtMoved: "{name}: позиция {n} из {m}", rtEdit: "Изменить", rtDup: "Дублировать", rtUp: "Выше", rtDown: "Ниже", rtCopy: "{name} (копия)",
    rtMore: "ещё {n}", rtCustom: "Свои правила ({n})", rtEmpty: "Без условий", rtNoCond: "нет условий",
    rtNoRules: "Правил пока нет", rtNoRulesHint: "Добавьте сервис: например, YouTube через VPN, а российские адреса напрямую.",
    rtNoMatch: "Ничего не найдено", rtNoMatchHint: "Измените поиск или фильтр.",
    rtOrderHint: "Для доменов побеждает верхнее правило, для адресов — самая точная сеть. Правила с устройствами и портами проверяются первыми.",
    rtBadLines: "Движок не понимает строк: {n}. Пока они есть, правила не сохранятся: исправьте их в тексте или удалите.", rtBadShow: "Показать текст", rtBadDrop: "Удалить эти строки",
    rtOffCond: "выключено", rtMissing: "категории нет в загруженных базах",
    rtUnsaved: "Не сохранено", rtRevert: "Отменить", rtReverted: "Изменения отменены.",
    rtAdv: "Текст правил", rtAdvHint: "Те же правила одним текстом: удобно копировать и править списком",
    rtPresetLabel: "Источники списков", 
    svcRu: "Россия (IP)", svcPrivate: "Локальные сети", rtDlgAdd: "Добавить сервис", rtDlgEdit: "Изменить: {name}", rtCatalog: "Каталог сервисов", 
    rtCatalogSearch: "Найти сайт или тему", 
    rtCatNone: "Ничего не найдено.",
    rtName: "Название", rtConds: "Что входит в правило", rtKind: "Тип условия", rtKindAuto: "Автоопределение",
    rtKindDomain: "Домен и поддомены", rtKindFull: "Только это имя", rtKindKeyword: "Часть имени", rtKindCidr: "Сеть или IP",
    rtCondValue: "Домены, сети или категории", rtCondAdd: "Добавить", rtCondRemove: "Убрать условие {v}", rtCondNone: "Отметьте сайты или темы слева",
    rtCondNeed: "Добавьте хотя бы одно условие.", rtCondBad: "Не понял: {v}", rtCondDup: "уже есть: {v}",
    rtDest: "Куда направить трафик", rtDone: "Готово", rtCancel: "Отмена", rtAdded: "Добавлено: {name}",
    polGeoTitle: "Источники", 
    polGeoSize: "Размер", polGeoDate: "Обновлён", 
    polGeoHave: "Есть", polGeoMissing: "Нет в базе",
    navRouter: "RouterOS", rosSub: "Контейнер сам передаёт роутеру адреса для VPN и забирает на себя DNS нужных доменов.",
    rosNoGateway: "Интеграция работает только в режиме шлюза: включите AWG_AUTO_ROUTE и проверьте LAN-интерфейс.",
    rosSyncNow: "Синхронизировать", rosSynced: "Синхронизация выполнена.", rosSaved: "Настройки RouterOS сохранены.", rosTest: "Проверить подключение", rosTestOk: "Подключение работает: {who}.",
    rosModeLabel: "Режим", rosMode_off: "Выключено", rosMode_address_list: "Address-List", rosMode_bgp: "BGP",
    rosModeHint_off: "Роутер настраивается только скриптами router-setup.rsc.",
    rosModeHint_address_list: "Сети PROXY и адреса из DNS попадают в address-list; mangle роутера ведёт их в контейнер.",
    rosModeHint_bgp: "Сети PROXY и адреса из DNS анонсируются роутеру по BGP с next-hop = контейнер. Только IPv4.",
    rosNoRouter: "роутер ещё не опрошен", rosStatic: "Сетей из правил", rosStaticNote: "PROXY: сети и geoip", rosDropped: "{n} не вошли в предел", rosFill: "Список загружается на роутер: {a} из {b}", rosOver: "Роутер получит не все сети из правил: {n} не вошли в предел ({lim}). Если роутер направляет в контейнер только адреса из списка, эти сети пойдут мимо туннеля.", rosOverBtn: "Изменить предел",
    rosDynamic: "Адресов из DNS", rosDynamicNote: "с ограниченным сроком", rosDomains: "Доменов в DNS FWD", rosFwdTo: "пересылаются на {ip}", rosDnsOff: "перенаправление выключено",
    rosAnnounced: "Анонсировано сетей", rosBgpErr: "Последняя ошибка", rosBgp_idle: "Не запущен", rosBgp_connecting: "Подключение", rosBgp_established: "Установлен", rosBgp_error: "Ошибка",
    rosURL: "Адрес роутера", rosURLHint: "https://IP; http — только для частного IP на veth.",
    rosUser: "Пользователь", rosPass: "Пароль", rosPassKept: "сохранён — оставьте пустым", rosPassHint: "Хранится в state.json (0600) и никогда не отдаётся обратно.",
    rosPin: "Пин сертификата", rosPinHint: "sha256//… (SPKI) или SHA-256 сертификата: для самоподписанного сертификата роутера.",
    rosList: "Имя address-list", rosListHint: "Можно указать свой список. То же имя — в :global AWG31LIST. Чужие записи не трогаются.",
    rosFwd: "IP контейнера", rosFwdHint: "Пусто — определить по LAN-интерфейсу.", rosLimit: "Предел сетей", rosDynMin: "Срок адресов из DNS, мин", rosDomLimit: "Предел доменов",
    rosLocalAS: "AS контейнера", rosRemoteAS: "AS роутера", rosPeer: "IP роутера для BGP", rosPeerHint: "Пусто — шлюз LAN.",
    rosSyncDNS: "Перенаправлять DNS доменных правил на контейнер", rosSyncDNSHint: "Записи FWD в /ip/dns/static: контейнеру не нужно отдавать весь DNS. Не работает, если на роутере включён DoH.",
    rosInsecure: "Не проверять сертификат роутера", rosInsecureHint: "Только если нет пина: иначе пароль можно перехватить.",
    rosOnRouter: "Что настроить на роутере", rosOnRouterSub: "Выполните один раз в терминале RouterOS (команды подставлены из настроек).",
    rosScrUser: "пользователь с минимальными правами для контейнера",
    rosScrPass: "пароль",
    rosScrRest: "REST API только для контейнера (https; сертификат самоподписанный — укажите пин)",
    rosScrBgp: "BGP: роутер принимает от контейнера только сети, без default",
    rosSetupTitle: "Настроить роутер одной командой",
    rosSetupSub: "Выполните в терминале RouterOS. Скрипт отдаёт сам контейнер, настройки уже подставлены; повторный запуск безопасен.",
    rosSetupMode: "Что направлять в туннель", rosSetupModeList: "Адреса из списка {list}", rosSetupModeAll: "Весь трафик LAN (дальше решают правила)",
    rosSetupIIF: "Список интерфейсов клиентов", rosSetupIIFHint: "Пусто — любой интерфейс, кроме veth контейнера (для режима «весь трафик» — LAN). «!WAN» — всё, кроме WAN. Список создаётся пустым, если его нет.",
    rosSetupBad: "Имя списка может содержать латинские буквы, цифры и _ . - (в списке интерфейсов допустим «!» в начале), до 63 символов.",
    rosSetupCopy: "Копировать", rosSetupCopied: "Команда скопирована.", rosSetupCopyFail: "Не удалось скопировать: выделите команду и скопируйте вручную.",
    rosSetupNote: "Секретов в скрипте нет. check-certificate=no нужен из-за самоподписанного сертификата консоли: запрос идёт напрямую на контейнер.",
    navGroups: "Группы туннелей", grpSub: "Несколько VPS как один выход: соединения распределяются между участниками, упавший выводится из группы сам.",
    grpAdd: "Добавить группу", grpNone: "Групп пока нет", grpNoneHint: "Создайте группу, добавьте в неё туннели и используйте её основным выходом или в правилах: PROXY@имя_группы.",
    grpName: "Имя группы", grpMode: "Режим", grp_mode_balance: "Балансировка", grp_mode_ordered: "По порядку",
    grpModeNote_balance: "Новые соединения распределяются между исправными участниками по весам; один поток остаётся в одном туннеле.",
    grpModeNote_ordered: "Трафик идёт через первого исправного участника; если он упал, то через следующего.",
    grpMembers: "Участники", grpColMember: "Туннель", grpColWeight: "Вес", grpAddMember: "Туннель для добавления", grpAddBtn: "Добавить",
    grpNoMembers: "В группе нет туннелей.", grpNoFree: "Свободных профилей клиента нет.", grpInRoute: "В маршруте", grpNotSaved: "Не сохранён",
    grpRemove: "Убрать", grpTable: "таблица {n}", grpActiveOf: "в маршруте {a} из {n}", grpRouteErr: "маршрут не применён",
    grpEmpty: "Нет исправных участников: через группу сейчас ничего не передаётся (при включённом kill switch трафик блокируется).",
    grpSaved: "Группы сохранены.", grpSavedWarn: "Сохранено, но не всё поднялось",
    grpNoGateway: "Группы работают только в режиме шлюза: включите AWG_AUTO_ROUTE и проверьте LAN-интерфейс на странице «Обслуживание».",
    grpAffinity: "Привязка клиента", grpAffinity_: "Нет: каждое соединение отдельно", grpAffinity_client: "Все соединения клиента через один туннель",
    grpAffinityNote_: "Соединения одного клиента могут идти через разные туннели (и с разных адресов выхода).",
    grpAffinityNote_client: "Хеш по адресу клиента: у сайта один адрес выхода на клиента, пока туннель исправен. Настройка ядра одна на контейнер: если она включена хотя бы у одной группы, действует для всех.",
    grpHashClient: "по клиенту", grpHashClientPair: "по паре клиент–сервер",
    grpV6Fallback: "Ядро не приняло IPv6-маршрут с несколькими участниками (AWG_GROUP_IPV6_BALANCE=on): IPv6 идёт через одного участника группы. IPv4 делится как обычно.",
    grpHashPairNote: "Ядро без fib_multipath_hash_fields (нужен Linux 6.0+): соединения клиента к одному серверу идут через один туннель, к разным серверам — через разные.",
    grpHashWarn: "fib_multipath_hash_policy сейчас «{v}»: ядро делит потоки по адресам, а не по портам, и весь трафик одного клиента пойдёт через один туннель. Нужно net.ipv4.fib_multipath_hash_policy=1 (sysctls контейнера).",
    grpHashPorts: "по портам", grpHashAddr: "по адресам", grpHashUnknown: "неизвестно",
    grpMakePrimary: "Сделать основной", grpDeleteGroup: "Удалить группу",
    foNoteGroup: "Основной — группа «{name}»: переключение по списку приоритета не выполняется, участников группа проверяет и выводит из маршрута сама.",
    netTitle: "Сеть", netGateway: "Режим шлюза", netLan: "LAN-интерфейс", netKill: "Kill switch", netIPv6: "IPv6 в туннеле", netTable: "Таблица маршрутов",
    toolBackupDone: "Копия сохранена", netInbound: "Домашняя сеть", netInHint: "Устройства и подсети дома. Они увидят адрес контейнера.", netInLocked: "Задано для всех туннелей переменной AWG_TUNNEL_INBOUND.", netInOn: "{name}: доступ открыт.", netInOff: "{name}: доступ закрыт.", netInet: "Интернет через мой дом", netInetHint: "Клиенты этого VPN смогут выходить в интернет с вашего домашнего адреса. Нужна «Домашняя сеть».", netInetToo: "(и интернет)", bkPass: "Пароль копии", bkPassHint: "Не короче 10 символов. Понадобится при восстановлении.", bkPass2: "Пароль копии ещё раз", bkMe: "Пароль от консоли", bkMeHint: "Подтверждает, что копию скачиваете вы.", bkShort: "Пароль копии короче 10 символов", bkSealed: "Копия зашифрована, создана {at}, версия {v}.", bkOpen: "Копия без шифрования, создана {at}, версия {v}.", bkAny: "Старые копии без шифрования тоже подходят.", bkOther: "Другой файл", netInLead: "Что открыто тем, кто приходит из этого VPN: серверу и его клиентам. Когда всё выключено, проходят только ответы на ваши соединения.", netCon: "Эта консоль и DNS контейнера", netConHint: "Выключено: по адресу контейнера из туннеля ничего не открывается. Если вы сейчас вошли через этот туннель, связь прервётся.", whyBusy: "Проверяю путь: DNS, правила, список на роутере, туннель, сайт. До минуты.", whyT_dns: "DNS", whyT_rule: "Правило", whyT_list: "Список на роутере", whyT_tunnel: "Туннель", whyT_site: "Сайт", whyT_device: "Устройство", whyOk: "{q}: сайт отвечает, путь в порядке. Если на устройстве он не открывается, причина в самом устройстве или его DNS.", whyPart: "{q}: ошибок на пути не найдено, но сайт проверить не удалось.", whySoft: "Путь есть, но с оговоркой, она отмечена ниже.", whyBad_dns: "Обрывается на DNS: контейнер не узнал адрес сайта.", whyBad_rule: "Обрывается на правилах.", whyBad_list: "Обрывается на роутере: он не отправит этот адрес в контейнер.", whyBad_tunnel: "Обрывается на туннеле: он не работает.", whyBad_site: "Туннель работает, но сайт через него не открывается. Попробуйте другой сервер.", whyBad_direct: "Сайт идёт мимо VPN и напрямую не открывается. Возможно, его блокирует провайдер: добавьте правило.", why_dnsIP: "Проверяется адрес, имя узнавать не нужно.", why_dnsOff: "DNS контейнера выключен: адрес сайта узнать нечем, проверены только правила.", why_dnsErr: "Серверы DNS не ответили: {err}.", why_dnsNone: "Такого имени нет или у него нет адресов.", why_dnsOk: "Адрес найден: {ip} (всего {n}).", why_ruleDrop: "Заблокирован правилом {rule}.", why_ruleDirect: "Мимо VPN: {rule}.", why_ruleOff: "Правила выключены: через VPN идёт всё.", why_ruleProxy: "Через VPN: {rule}.", why_ruleNoIP: "Имя подходит под правило {rule}, но адреса {ip} контейнер ещё не знает и пропустит мимо VPN. Помогает список с IP-адресами или DNS через контейнер.", why_listOff: "Контейнер не ведёт список на роутере: туда приходит весь трафик или список задан вручную.", why_listErr: "Роутер не ответил: {err}", why_listOk: "{ip} есть в списке {list}.", why_listPart: "В списке {list} только часть адресов сайта: {n} из {all}. Иногда он будет открываться мимо VPN.", why_listFill: "{ip} ещё нет в списке {list}: он загружается, {a} из {b}.", why_listLimit: "{ip} нет в списке {list}: {dropped} сетей не вошли в предел {limit}.", why_listNo: "{ip} нет в списке {list}. Нажмите «Синхронизировать» на странице RouterOS.", why_listBGP: "BGP работает, роутеру передано сетей: {n}.", why_listBGPDown: "Соединения BGP с роутером нет.", why_tunOk: "{name} работает{hsago}.", whyHs: ", сервер ответил {s} с назад", why_tunBlocked: "{name} не работает, kill switch не выпускает трафик мимо VPN.", why_tunNone: "{name} не работает, трафик пойдёт мимо VPN.", why_tunErr: "{name} не отвечает: {err}.", why_tunUnknown: "{name} поднят, но ещё не проверен.", whyVia: "Через {name}", whyDirect: "Напрямую", why_siteUDP: "По UDP проверить нельзя: сайт не обязан отвечать.", why_siteFail: "{via}: {ip}, порт {port}, не отвечает.", why_siteRefused: "{via}: {ip} отвечает, но порт {port} закрыт.", why_siteOpen: "{via}: порт {port} открыт, {ms} мс.", why_siteCert: "{via}: отвечает чужой сертификат. Соединение подменяют или сайт настроен неверно.", why_siteCut: "{via}: соединение есть, но обрывается при включении шифрования. Так обычно выглядит блокировка.", why_siteOk: "{via}: отвечает за {ms} мс, сертификат верный.", why_devYes: "Сейчас соединений с сайтом: {n} ({who}).", why_devNo: "Соединений с этим сайтом через контейнер сейчас нет. Откройте его на устройстве и повторите.", whyFixDns: "Настроить DNS", whyFixRules: "Открыть правила", whyFixRouter: "Открыть RouterOS", whyFixTun: "Открыть туннели", whyRules: "Как выбрано правило", whyRulesH: "Порядок проверки правил, для тех, кому нужны подробности", repTitle: "Отчёт для разбора", repHint: "Один текстовый файл вместо десятка снимков. Собирается в вашем браузере, контейнер его никуда не отправляет.", repShow: "Посмотреть", repClose: "Скрыть", repGet: "Скачать", repDone: "Отчёт сохранён", repHide: "Скрыть адреса и сайты", repHideHint: "Адреса серверов, домашние подсети и сайты из правил заменяются метками: сервер-1, сеть-1, сайт-1. Названия туннелей и правил остаются.", repIn: "Войдёт", repInV: "Версии, туннели, правила, роутер", repLog: "Журнал", repLogV: "Последние 300 строк", repNever: "Не войдёт", repNeverV: "Ключи, пароли, токены, ссылки", rep_server: "сервер", rep_net: "сеть", rep_addr: "адрес", rep_site: "сайт", repS_net: "сеть", repS_tun: "туннели", repS_rules: "правила", repS_ros: "роутер", repS_log: "журнал", repFail: "не получено", repUp: "запущен", repDown: "остановлен", repServer: "профиль-сервер", repNoHs: "нет рукопожатия",
    netInTitle: "Доступ через туннель", netInNone: "закрыт для всех туннелей", netInAll: "открыт для всех туннелей", sumInbound: "Соединения из туннеля не закрыты", sumInFail: "Доступ через туннель может не работать",
    netKillErr: "не включён", netOn: "включён", netOff: "выключен", netHint: "Задаётся переменными AWG_AUTO_ROUTE, AWG_LAN_IFACE, AWG_KILLSWITCH и AWG_ENABLE_IPV6. При kill switch трафик LAN без туннеля отбрасывается.",
    aboutTitle: "О контейнере", aboutUser: "Администратор",
    aboutTls: "Соединение", tlsOk: "защищено TLS", tlsNo: "без TLS: не публикуйте порт в сети", 
  },
  en: {
    ssTitle: "Who is signed in", ssHint: "A session lasts 24 hours. End any address you do not know and change the password.", ssOthers: "End the others", ssEnd: "End", ssHere: "This browser", ssMobile: "Phone or tablet", ssPC: "Computer", ssOther: "Another program",
    ssVia: "Through tunnel {name}", ssIn: "signed in {at}", ssSeen: "active {ago}", ssEnded: "Session ended.", ssEndedAll: "The other sessions are ended.", dayAt: "{day} at {time}",
    ntEv_login_new: "Sign-in from a new address", ntEv_login_brute: "Password guessing: 5 wrong attempts in a row",
    cpTitle: "Copies before changes", cpHint: "The container saves the settings before every change. The last 10 are kept, only on this router.", cpNone: "No copies yet: the first one appears before the next change.", cpBack: "Restore", cpMeta: "rules {r}, tunnels {t}", cpMore: "More copies: {n}",
    cpAsk: "Restore these settings?", cpAskText: "Copy: {at}. Rules, tunnels and other settings return to what they were then. The current ones are saved in this same list.", cpDone: "Settings restored.",
    cp_rules: "Before changing rules", cp_lists: "Before changing lists and DNS", cp_router: "Before changing RouterOS settings", cp_groups: "Before changing groups", cp_failover: "Before changing failover", cp_devices: "Before changing devices", cp_notify: "Before changing notifications", cp_bgp: "Before changing BGP servers",
    cp_profile: "Before changing tunnel {name}", cp_profile_new: "Before adding tunnel {name}", cp_profile_del: "Before deleting tunnel {name}", cp_sub: "Before changing subscription {name}", cp_sub_del: "Before deleting subscription {name}", cp_inbound: "Before changing access through tunnel {name}",
    cp_restore: "Before restoring from a file", cp_import: "Before the transfer from another router", cp_rollback: "Before returning to a copy",
    mvTitle: "Move to another router", mvHint: "The file has no keys, passwords or subscription links. The other router keeps its own tunnels.", mvRules: "Rules", mvRulesHint: "Rules: {n}, and what to do with other traffic", mvLists: "Lists and DNS", mvListsHint: "Sources, DNS servers, static records, BGP servers", mvDevs: "Devices", mvDevsHint: "The directory: names and addresses. Usually each router has its own",
    mvLoad: "Upload a file", mvGet: "Download the file", mvSaved: "The file for the other router is saved.", mvFrom: "Transfer from another router", mvFile: "File {name}, created {at}. Check what will change.", mvNotFile: "This is not a settings transfer file.", mvApply: "Apply", mvNote: "The current settings are saved in \"Copies before changes\": the transfer can be undone.", mvDone: "Settings transferred. You can undo this in \"Copies before changes\".",
    mvRulesNew: "Will be {n} instead of {m}. The existing ones are replaced.", mvRulesFirst: "Will be {n}. There are no rules now.", mvRest: "Other traffic: {to}.", mvRest_proxy: "through the VPN", mvRest_direct: "past the VPN", mvOff: "Routing by rules will be turned off.", mvDns: "DNS through the VPN: {a}. Past the VPN: {b}.", mvExtra: "Own sets: {l}.", mvBgp: "BGP servers: {l}.",
    mvPass: "Password needed: {name}", mvPassText: "The file has no passwords. Enter it in \"Lists and DNS → BGP servers\".", mvDevsNew: "{n} added, {m} in total. The existing ones stay.", mvSrc: "There is no source {name} here", mvSrcText: "Rules that use it: {n}. They will not work until the source is added.",
    mvTun: "Tunnel {name} is not found here", mvTunText: "Rules that use it: {n}. Where should they go?", mvDev: "There is no device \"{name}\" here", mvDevText: "Rules that use it: {n}. Without a replacement, rules only for it are turned off.", mvDevOff: "No replacement",
    geoIndep: "Sources work at the same time and do not affect each other. You pick the source of a service when you add a rule.", geoOptions: "Settings", geoDefSrc: "Source of unnamed tags", geoDefSrcHint: "For tags such as geosite:youtube. Existing rules keep their source when you change it.",
    geoUsed: "Conditions in rules", geoKept: "{kept} of {total}", geoCatSite: "Domain categories", geoCatIp: "Address categories", geoReady: "Ready", geoBusy: "Downloading", geoFail: "Error", geoIdle: "Not downloaded", geoDef: "Default", geoWhole: "whole file", geoUpd: "Update", geoGet: "Download", geoDrop: "Delete files", geoRemoved: "{name}: files deleted.", geoStarted: "Download started.", geoBusyNote: "Lists are being downloaded. The rules start working by themselves once they are ready.",
    pkDomains: "domains: {n}", pkOnlyIp: "addresses only", pkNoteBusy: "The list is being downloaded: {p}.", pkNoteFail: "The list is not downloaded yet: {err}.", pkNoteSave: "The list is not downloaded yet: that happens when you save the rule.", pkNoteAnyway: "You can already choose from it.", pkNoOwn: "The list from your own links is not downloaded yet. Only popular services are available for now.", geoGot: "{a} MB", geoGotOf: "{a} of {b} MB", geoGotLine: "Downloaded {p}", geoRetryAt: "The next try is at {time}.",
    pingMs: "{n} ms", pingTitle: "Response time of {via} through this tunnel", pingNone: "Response time is not measured yet",
    console: "AWG CONSOLE", refresh: "Refresh", logout: "Sign out", save: "Save", delete: "Delete",
    up: "Turn on", down: "Turn off", running: "Running", stopped: "Stopped", never: "never",
    ago_s: "{n}s ago", ago_m: "{n}m ago", ago_h: "{n}h ago", ago_d: "{n}d ago",
    loading: "Loading…", back: "Back to list",
    version: "Version", language: "Language", close: "Close",
    navInfra: "INFRASTRUCTURE", navProfiles: "PROFILES", navSystem: "SYSTEM", navDevices: "Devices", navMonitor: "Monitoring", navLog: "Log",
    logSub: "The last 3000 messages, kept until the container restarts.",
    logAll: "All", logWarn: "Warnings", logErr: "Errors", logSearch: "Search the log", logFollow: "Follow new lines", logDownload: "Download", logEmpty: "No entries.", logNoMatch: "No entries match the filter.", logShown: "Showing {n} of {all}", logLevel_info: "info", logLevel_warn: "warning", logLevel_error: "error", logLevel: "Level", 
    toolExtraTitle: "Extra sets", toolExtraSub: "Any .dat (for example geo-slim or russia-blocked) under its own tag. Up to 8 sets.",
    toolExtraEmpty: "No sets.", toolExtraAdd: "Add set", 
    toolExtraHint: "In rules write the category with the tag: {ex}:{tag}:category.", toolKind: "Type", toolTag: "tag", toolCats: "{n} cat.", toolNotLoaded: "not downloaded",
    toolDevice: "Device", toolAnyDevice: "Any device", toolPort: "Port",
    toolExport: "Export rules", toolImport: "Import rules", toolImported: "Rules from the file are loaded into the editor. Check and save them.", toolTooBig: "The file is larger than 64 KB.",
    toolBackupWarn: "The file holds tunnel keys and passwords, so it is encrypted. Only the backup password opens it: a forgotten one cannot be recovered.",
    toolBackupGet: "Download backup", toolRestoreTitle: "Restore", toolRestoreSub: "Replaces profiles and all settings with the backup. The administrator login and password stay as they are. Tunnels restart.",
    toolRestoreFile: "Backup file", toolRestore: "Restore", toolRestored: "Backup restored.", toolNotBackup: "This is not a backup file.", ovTunnels: "Tunnels and groups", ovRules: "Routing rules", ovAllRules: "All rules", 
    ovNoRules: "No connections by rules right now.", ovBalance: "balance", ovOrdered: "ordered", 
    monWin15: "15 minutes", monWin60: "1 hour", monPeak: "peak", 
    ovLoad: "Load", ovCpu: "CPU", ovMemSys: "System RAM", ovMemCt: "Container RAM", ovLoadHint: "CPU and memory of the kernel shared by the container and the host (on MikroTik, the router).",
    ovModel: "Model", ovArch: "Architecture", ovAppVer: "awg31 version", ovDisk: "Data disk", ovDiskFree: "{free} free of {total}", ovCtSize: "Container on disk",
    ovRoute: "Primary route", ovRouteHint: "The tunnel or group that carries traffic by default.", ovRouteNone: "No tunnels or groups are up.", 
    roleAdmin: "administrator", win5: "5m", win15: "15m", win60: "1h", heroOk: "All good", heroLive: "Refresh every 5 s", heroStale: "Data is stale",
    lvOk: "Normal", lvWarn: "High", lvCrit: "Critical", kpiCpu: "CPU", kpiRouter: "Router ", kpiHost: "Host load",
    kpiMemR: "Router memory", kpiMem: "Memory", kpiCt: "Container", kpiOfMem: " of memory", kpiDisk: "Disk", ofWord: " of ",
    factUptime: "Uptime", tcTitle: "Traffic rate",
    tcRx: "Receive ", tcTx: "Send ", tcGot: "Received via tunnels", tcSent: "Sent via tunnels", tcPeak: "Peak in period", 
    cnFrom: "from local devices", cnRoutes: "Routes in tables", themeToLight: "Switch to the light theme", themeToDark: "Switch to the dark theme",
    trTitle: "How it was decided", trOff: "Rule-based routing is off: all traffic goes to the primary tunnel", trName: "Name from DNS answers: {v}", trSkipped: "Did not match by device, port or protocol: {n} rules",
    trScopeNo: "Rules limited to {scope}: no match", trScopeYes: "Rule limited to {scope}: {by}", trLearned: "The address was learned from a DNS answer for {by}", trGeneralNo: "General rules ({n}): no match",
    trGeneralYes: "General rule: {by}", trDefault: "The action for everything else applied", trLine: "line {n}", exDirect: "Leaves past the VPN, through the router",
    exDrop: "Blocked by a rule", exTunnel: "Leaves through tunnel {name}", exGroup: "Leaves through group {name}", exPrimary: "this is the primary route",
    exBlocked: "Does not leave: tunnel {name} is down and the kill switch keeps traffic inside the VPN", exNoTunnel: "Tunnel {name} is down and the kill switch is off: traffic takes the container's default route", exNone: "not chosen", monWhy: "Why?",
    monWhyHide: "Hide", delTitleProfile: "Delete profile {name}?", delTitleGroup: "Delete group {name}?", delTitleDevice: "Delete device {name}?",
    delConf: "The configuration and keys will be erased. Only a backup can bring them back.", delUp: "The tunnel is running and will be stopped.", delPrimary: "This is the primary route: default traffic has no tunnel until another one is chosen.", delSub: "The profile subscription will be removed too.",
    delGroups: "Member of groups: {names}. It will be removed from them.", delRules: "Rules that refer to it ({n}):", delRulesKill: "The rules stay, but their traffic will be blocked (kill switch) until you change them.", delRulesNoKill: "The rules stay, but their traffic will take the primary route until you change them.",
    delRulesDev: "The rules stay, but stop working until you change the device in them.", delFree: "No rules or groups refer to it.", delLater: "The change takes effect after Save.", delMore: "and {n} more",
    upTitle: "Version {v} is out", upNow: "You are running {v}. You install the update yourself: the container does not update itself. Data in /data is kept.", upNotes: "What's new", upHow: "How to update",
    upHide: "Hide until the next version", upMikrotik: "MikroTik, RouterOS terminal", upDocker: "Docker, in the project directory", upCard: "Updates",
    upToggle: "Check for new versions", upToggleHint: "One request to api.github.com a day. It carries neither the version nor any details of this installation.", upLocked: "Turned off by the UPDATE_CHECK variable.", upCheck: "Check now",
    upLatest: "Latest version", upSaved: "Setting saved.", upChecked: "Checked: the latest version is {v}.",
    ntEv_new_version: "A new awg31 version is out",
    secTunnels: "Tunnels", tabProfiles: "Profiles", tabGroups: "Groups", tabRules: "Rules",
    tabLists: "Lists and DNS", tabTrace: "Route check", tabTraffic: "Traffic and load", tabMap: "Connection map",
    tabState: "Status", tabBackup: "Backups", tabAccess: "Access", leaveTitle: "Leave without saving?",
    leaveText: "This page has unsaved changes. They will be lost if you leave.", leaveStay: "Stay", leaveGo: "Leave", wzTitle: "Step-by-step setup", wzOpen: "Open the wizard", wzManual: "Add a profile manually", wzLead: "The wizard takes you through the tunnel, what goes through the VPN, the router and a final check.", wzClose: "Close the wizard", wzBack: "Back", wzSkip: "Skip", wzNext: "Next", wzDone: "Done", wzWait: "Please wait…", wzConnect: "Connect", wzS_tunnel: "Tunnel", wzS_rules: "What uses the VPN", wzS_router: "Router", wzS_check: "Check", wzTunT: "Connect a tunnel", wzTunH: "You need a subscription link from AWG Console or a .conf file of your server.", wzTunHave: "You already have a tunnel", wzTunHaveH: "Go on, or add another one.", wzTunMore: "Add another", wzURLH: "The config is downloaded automatically and refreshed every 15 minutes.", wzFile: "Choose a file", wzTaken: "Profile {name} already exists: choose another name", wzNeedURL: "Paste the subscription link", wzRulT: "What should use the VPN", wzRulH: "You can change this at any time on the Rules page.", wzG_pick: "Only what I choose", wzGH_pick: "Other sites open directly.", wzG_ru: "Everything except Russian sites", wzGH_ru: "Russian sites and addresses go directly.", wzG_all: "All traffic", wzGH_all: "Rules are off, everything goes through the VPN.", wzRulHave: "Existing rules: {n}. They stay, new ones are added at the end.", wzTopicsH: "Single sites, devices and other lists are added on the Rules page.", wzRuH: "A “Russia” rule is added from the Loyalsoldier lists: domains and IP addresses.", wzNeedTopic: "Pick at least one topic or choose another option", wzRosT: "Set up the router", wzRosH: "The router sends only the needed addresses to the container, and the container keeps the list.", wzRosHAll: "The router sends all internet traffic of the LAN to the container.", wzRos1: "Copy the commands", wzRos1H: "Running them again is safe: existing rules are not duplicated.", wzRos2: "Paste them into the router terminal", wzRos2H: "WinBox → New Terminal. Then come back and press “Check the link”.", wzRos2HAll: "WinBox → New Terminal. Then come back and press “Next”.", wzRosCheck: "Check the link", wzHostH: "The router address as the container sees it. Usually no change is needed.", wzRosSafe: "IP → DNS settings are not changed. User awg31 can sign in only from the container address. The router certificate fingerprint is remembered, so a substitution is noticed.", wzRosSafeAll: "IP → DNS settings are not changed.", wzRosNoTLS: "The router did not answer over HTTPS ({err}). Check that the commands ran without errors. If the www-ssl service was already on, add the container address to its Available From.", wzRosHave: "The router is already connected", wzRosHaveH: "Go on, or set up the link again.", wzRosAgain: "Set up again", wzChkT: "Check", wzCOk: "Everything works. Open a site from a phone or computer in your home network.", wzCOkDocker: "The tunnel works.", wzCWait: "Almost there: this page updates itself.", wzCBad: "Something needs fixing. The rest keeps working.", wzCTun: "Tunnel {name}", wzCTunNo: "No tunnel", wzCTunNoH: "Go back to the first step or add a profile.", wzCDown: "The tunnel is stopped.", wzCHand: "Waiting for the server. If it takes over a minute, check the config and whether the server is reachable.", wzCPing: "The server answers and the internet works through the tunnel: {n} ms.", wzCHs: "The server answered {ago}.", wzCRules: "Rules", wzCRulesOk: "Active: {n} rules, {r} routes.", wzCRos: "Router", wzCRosNo: "Not connected: the container cannot fill the address list.", wzCSync: "First synchronisation.", wzCRosOk: "{who}, addresses in the list: {n}.", ntEv_subscription_traffic: "Subscription traffic is running out", ntEv_subscription_expiry: "Subscription is about to expire", netInFree: "all tunnels, including internet through home",
    startTitle: "Getting started",
    startOpen: "Open", autostartL: "Start with the container",
    cfgSummary: "Parameters", moreSecurity: "Link security", moreTuning: "Fine tuning", moreLimits: "Limits and addresses",
    subBindShort: "The link binds to this container on the first request.", modeConfH: "A ready file from your server", modeSubH: "A link from AWG Console, updates itself", accSession: "Session",
    foInterval1: "Check", foTuneSum: "Check every {a} s, failure after {b} misses, pause {c} s", grpNameHint: "Used in rules as PROXY@{name}.", grpHashNow: "Connections are distributed {v}.",
    geoCustom: "Custom links", 
    polGeoEvery1: "Update the databases",
    uHours: "h", traceHint: "Enter a site or an IP: the container walks the whole path, contacts the site and names the place where it breaks.", mapHint: "Which device goes where, by which rule and through which tunnel.", mapVpn: "Through VPN",
    mapIdle: "Show idle", mapSummary: "Now", mapPick: "Select a card to see its path and connections.", mapLegend: "Line width is the number of connections; colour is the exit: amber through the VPN, green direct, red blocked.",
    mapGroup: "tunnel group", mapFiltered: "Only: {name}", mapName: "Name this device",
    rosNotLinked: "The router is not connected", rosNotLinkedHint: "The container does not send address lists to the router. Set the REST API access and the sync mode.", rosGoConnect: "Connect the router", rosConnect: "Connection",
    rosConnectHint: "The container's access to the router REST API.", rosSyncT: "Sync", rosSetupT: "Router setup", rosLimSum: "Up to {a} networks and {b} domains, addresses kept {c} min",
    ntWhere: "Where to send", ntCounts: "Sent / failed / skipped", devNone: "No devices yet", 
    mapEmpty: "The map is empty", mapEmptyHint: "Devices, rules and tunnels appear here once traffic goes through the container.",
    pkTopics: "Topics", pkPop: "Popular", pkTopic: "topic", pkInTopic: "part of the topic", pkInRules: "already in the rules", pkWhole: "The whole \"{name}\" topic", pkWholeHint: "{n} sites in one condition, new ones are added on their own",
    pkShowMore: "Show more, {n} left", pkMany: "{a} and {n} more", pkManual: "Add by hand", pkManualHint: "Domain, network or category", pkScope: "Devices and ports", pkScopeHint: "Narrow the rule to devices and ports", rtSec_other: "Other",
    tp_ai: "AI", tp_socials: "Social", tp_messengers: "Messengers", tp_video: "Films and video", tp_music: "Music", tp_games: "Games", tp_news: "News", tp_education: "Education", tp_art: "Books and art", tp_anime: "Anime", tp_tools: "Tools", tp_hosting: "Hosting", tp_finance: "Finance", tp_shop: "Shops", tp_torrent: "Torrents", tp_casino: "Casino", tp_porn: "Adult",
    geoAbout_loyalsoldier: "Popular services, countries, ads", geoAbout_iplist: "Sites by topic, with icons", geoAbout_runetfreedom: "What is blocked in Russia, plus popular services", geoAbout_custom: "Your own geosite and geoip files", 
    geoWhatSite: "domains", geoWhatIp: "addresses and networks", 
    extraNav: "Extra sets", pkBoth: "domains and addresses",
    peersT: "Peers", bkMake: "Make a backup",
    ovChAll: "All traffic", ovChVpn: "Through tunnels", ovChannel: "Channel", ovPeriod: "Period", ovWin5: "5 minutes", ovWin30: "30 minutes",
    ovConns: "Connections", ovConnsNone: "conntrack is not available", ovRulesT: "Rules", 
    ovLearned: "Addresses from domains", ovRos: "Addresses in RouterOS", ovRosOff: "integration is off",
    ovSubs: "Subscriptions", ovSubTraffic: "Traffic", ovSubLeft: "Until the end", ovSubForever: "no end date", ovSubDays: "{d} d · until {date}", ovSubToday: "today · until {date}",
    ovSubExpired: "expired", ovSubQuota: "limit reached", ovSubOf: "{used} of {total}", ovSubUnlim: "{used} · no limit", ovSubUpDown: "↑ {up} · ↓ {down}",
    ovSubAt: "as reported by the subscription server at {at}",
    monVpn: "via VPN", monNoData: "No samples yet: the first points appear in a few seconds.",
    monDevices: "Devices", monRules: "Rules", monOuts: "Outbound",
    monSearch: "Device, domain, rule or tunnel",
    monDefault: "default", monDirect: "Direct", monDrop: "Blocked", monVpnOut: "VPN", monMore: "{n} more",
    monStatConns: "connections",
    monNoConntrack: "The connection table (conntrack) is not available: the kernel has no /proc/net/nf_conntrack and there is no conntrack tool. Traffic is still counted.",
    monNoFlows: "No client connections right now. Only traffic that goes through the container is visible here.",
    monConnTitle: "Connections", monColDev: "Device", monColDst: "Destination", monColRule: "Rule", monColOut: "Outbound", monColBytes: "Volume", monColN: "Conn.", monShown: "Showing the {n} largest of {m}: refine the search.",
    monNoBytes: "Byte accounting in conntrack is off, only connection counts are shown.",
    devSub: "Names and addresses of LAN devices: for per-device rules and monitoring.",
    devName: "Name", devAddr: "IP or network", devKind: "Type", devAdd: "Add device",
    devFromDhcp: "From router DHCP", devSaved: "Devices saved.", devRemove: "Remove {name}",
    devHint: "Pin the address on the router (static DHCP lease): a rule works while the device has this IP. A network works too.",
    devLeasesTitle: "Router DHCP leases", devLeasesHint: "Tick devices and press \"Add selected\". Addresses already in the list are hidden.",
    devLeasesAdd: "Add selected", devLeasesNone: "No new leases: every address is already in the list.", devLeasesStatic: "static",
    devUsed: "in rules: {n}",
    devKind_pc: "Computer", devKind_laptop: "Laptop", devKind_phone: "Phone", devKind_tablet: "Tablet", devKind_tv: "TV",
    devKind_console: "Console", devKind_speaker: "Speaker", devKind_nas: "NAS", devKind_printer: "Printer", devKind_camera: "Camera",
    devKind_router: "Router", devKind_wifi: "Access point", devKind_iot: "Smart home", devKind_other: "Other",
    navOverview: "Overview", navAll: "All profiles", navMaint: "Maintenance",
    // notifications
    navNotify: "Notifications", 
    ntEnabled: "Send notifications", ntKind: "Send to", ntKind_telegram: "Telegram", ntKind_json: "Webhook (JSON)", ntKind_text: "Webhook (plain text)",
    ntToken: "Bot token", ntTokenHint: "Create a bot with @BotFather and paste its token. It is stored in the container and in the backup and is never shown again.",
    ntTokenKept: "saved — leave empty",
    ntChat: "Chat", ntChatHint: "Numeric chat or group ID (groups have a minus sign) or @channel_name. Send the bot any message first, otherwise it cannot write to you.",
    ntURL: "Receiving address", ntURLKept: "saved: {url}",
    ntURLHint_json: "https://… (on a local network plain http is allowed, but only with an IP address). The address often holds a token, so it is stored as a secret and never shown. Fields sent: event, subject, detail, time and text (Slack and Mattermost read it; Discord reads content).",
    ntURLHint_text: "https://… (on a local network plain http is allowed, but only with an IP address), for example an ntfy topic. The address is stored as a secret and never shown. Only the message line is sent.",
    ntName: "Label", ntNameHint: "Optional: added to the start of each message, for example the router name.", ntLang: "Message language", ntLang_ru: "Русский", ntLang_en: "English",
    ntEvents: "Notify about",
    ntEv_tunnel_down: "Tunnel stopped working", ntEv_tunnel_up: "Tunnel is working again", ntEv_failover_switch: "Primary tunnel switched",
    ntEv_no_tunnels: "No healthy tunnels left", ntEv_subscription_error: "Subscription stopped updating", ntEv_geo_error: "Geo databases were not updated", ntEv_test: "Test",
    ntDirect: "Sent by the container itself, past the VPN tunnels. If Telegram is blocked, give an address on your own server.",
    ntLimit: "Up to 10 messages in a row, then one per 30 seconds.",
    ntSaved: "Notification settings saved.", ntTest: "Send a test", ntTestOk: "Test message sent.",
    ntStatus: "Delivery status", ntLastOk: "Last successful send", ntLastErr: "Last error", ntLastEvent: "Last event",
    loginTitle: "Administrator login", loginLead: "Manage AmneziaWG 3.1 profiles, the panel subscription and tunnel autostart from one console.",
    f1: "Profiles from .conf and autostart after a reboot", f2: "Subscription from your panel over HTTPS", f3: "Strict config and TLS validation",
    accessEyebrow: "AMNEZIAWG 3.1 / ACCESS", accessTitle: "Console access", accessLead: "Enter the administrator login and password.",
    user: "Login", password: "Password", signIn: "Sign in",
    setupTitle: "First-time setup", setupLead: "The setup token is single-use and printed in the container log: docker logs awg31.",
    setupEyebrow: "AMNEZIAWG 3.1 / SETUP", setupToken: "Setup token", passwordNew: "New password (at least 10 characters)",
    passwordRepeat: "Repeat the password", createAdmin: "Create administrator", passwordsDiffer: "The passwords do not match.",
    overviewTitle: "Overview", statTunnels: "Tunnels", 
    statHandshake: "Handshake", 
    manage: "Manage", rx: "Received", tx: "Sent", handshake: "Handshake",
    noProfiles: "No profiles yet", noProfilesHint: "Add a .conf or connect your panel's subscription.", addProfile: "Add profile",
    statusTitle: "System status", level_ok: "Healthy", level_warn: "Attention", level_crit: "Failure", level_info: "No data",
    sumOk: "All running tunnels are working", sumOkDetail: "{up} of {total} running, each with a fresh handshake.",
    sumEmpty: "No profiles yet", sumEmptyDetail: "Add a profile and the tunnel state will appear here.",
    sumNoneUp: "No tunnel is running", sumNoneUpDetail: "Profiles: {total}. Turn on the one you need from the profile list.",
    sumWait: "No fresh handshake", sumWaitDetail: "Waiting for a handshake: {names}. A handshake counts as fresh for {min} min.",
    sumErr: "Some profiles have an error", sumErrDetail: "Check: {names}.", sumSubErr: "A subscription failed to update",
    sumTunnelErr: "Could not read the tunnel state", sumNetErr: "Routing error",
    sumLost: "No connection to the daemon", sumLostDetail: "No update for {s} s. Retrying every 5 s.",
    stWaiting: "Waiting for handshake", stError: "Error", 
    fltLabel: "Filter by state", fltAll: "All", fltLive: "Working", fltWait: "Waiting for handshake", fltStopped: "Stopped", fltBad: "With errors",
    noMatch: "No profiles match this filter", showAll: "Show all", shownOf: "Showing {n} of {m}", moreActions: "More actions",
    colName: "Name", colAddress: "Address", colState: "State", colTraffic: "Traffic", colSub: "Subscription", colActions: "Actions",
    subOff: "manual", subNone: "none", profileMissing: "Profile not found",
    tabOverview: "Overview", tabConfig: "Configuration", tabSub: "Subscription",
    noConfigYet: "No configuration yet: it arrives via the subscription, or paste a .conf.",
    peerEndpoint: "Endpoint", peerHandshake: "Handshake", peerTraffic: "Traffic", peerAllowed: "AllowedIPs", peerKey: "Peer key",
    cfgAddresses: "Addresses", cfgEndpoints: "Endpoints", cfgObf: "Obfuscation", cfgPsk: "PresharedKey", 
    on: "on", off: "off", present: "set", absent: "none", 
    cfgTitle: "Replace the configuration", cfgHint: "Private keys are never shown, so the config is replaced as a whole: paste a new .conf.",
    cfgHooks: "PreUp/PostUp/PreDown/PostDown lines are not allowed: the container sets up NAT and MSS clamping itself.",
    cfgPlaceholder: "[Interface]\nPrivateKey = …\nAddress = …\n\n[Peer]\nPublicKey = …\nEndpoint = …\nAllowedIPs = …", cfgSaved: "Configuration saved.",
    cfgSavedRestart: "Configuration saved. Restart the tunnel to apply it.", cfgEmpty: "Paste the configuration text.",
    subTitle: "Panel subscription", subHint: "The container fetches the current .conf from your AWG Console panel link (Router subscription).",
    subBind: "The link is tied to this container on its first request: it sends the panel a permanent device ID (the X-AWG31-Device header, a hash only). The same link from another device is refused with 409. If the router was replaced, unbind the link in the panel (client page, \"Unbind\") or get a new one; the device ID is not part of the backup.",
    subUrl: "Subscription link", subUrlKeep: "Leave empty to keep the current link: it is hidden because the panel token is part of the link itself.",
    subUrlNew: "https://your-server/sub/awg0/…", subToken: "Token (only if the server needs a separate one)", subTokenSet: "•••••• saved", subClearToken: "Remove the saved token",
    subPin: "Server fingerprint (pin)", subPinHint: "For a self-signed certificate: sha256//… from the panel, or the certificate SHA-256 (64 hex).",
    subInterval: "Auto-refresh", subIntervalOff: "Off (manual only)", subInsecure: "Do not verify the TLS certificate (insecure)",
    subInsecureHint: "Only when there is no pin. The server can then be impersonated.", subSave: "Save subscription", subSync: "Refresh now", subRemove: "Remove subscription",
    subSaved: "Subscription saved.", subSynced: "Profile updated from the subscription.", subSyncedSame: "Subscription checked: nothing changed.", subRemoved: "Subscription removed.",
    subLast: "Last check", subLastError: "Error", 
    minutes: "{n} min", hours: "{n} h", days: "{n} d",
    newTitle: "New profile", newSub: "Paste a ready .conf or connect the panel subscription.", profileName: "Profile name",
    nameHint: "Latin letters, digits, _ and -, up to 15 characters: it is also the interface name.", modeConf: "Paste .conf", modeSub: "Panel subscription", create: "Create profile",
    created: "Profile created.", needName: "Enter a profile name.",
    upDone: "Tunnel {name} is up.", downDone: "Tunnel {name} is down.", deleted: "Profile {name} deleted.",
    pwTitle: "Administrator password",
    pwCurrent: "Current password", pwNew: "New password", pwRepeat: "Repeat the new password", pwChange: "Change password",
    pwChanged: "Password changed, other sessions were signed out.", navFailover: "Failover", primary: "Primary", primaryHint: "The tunnel LAN traffic currently goes through", makePrimary: "Make primary",
    primaryDone: "LAN traffic now goes through {name}.",
    foCheckNow: "Check now", foChecked: "Check done.", foSaved: "Failover settings saved.",
    foNoGateway: "Failover works only in gateway mode: turn on AWG_AUTO_ROUTE and check the LAN interface on the Maintenance page.",
    foMode: "Mode", fo_mode_off: "Manual", fo_mode_standby: "Hot standby", fo_mode_switch: "Switch over",
    foModeNote_off: "Tunnels are brought up and made primary by hand.",
    foModeNote_standby: "All listed tunnels are up; on failure traffic moves to the next one instantly.",
    foModeNote_switch: "Only the primary is up; on failure it goes down and the next one comes up.",
    foTrigger: "Failure signal", fo_trigger_hybrid: "Handshake and probe", fo_trigger_handshake: "Handshake only", fo_trigger_probe: "Probe only",
    foProbe: "Probe targets (IP:port, up to 4)", foProbeHint: "A TCP connection through the tunnel; one answer is enough. IP only, comma-separated.",
    foInterval: "Check interval, s", foThreshold: "Failures in a row before switching", foCooldown: "Pause after a failure, s",
    foHsMax: "Max handshake age, s", foGrace: "Wait for the first handshake, s",
    foFailback: "Return to a higher-priority tunnel", foFailbackHint: "Once it is healthy again and its pause is over. Hot standby only.",
    foSave: "Save", foSettings: "Settings", foPriority: "Order and health",
    foPrioritySub: "The first one has the highest priority. Excluded tunnels are left alone.",
    foColRank: "#", foColCheck: "Check", foUp: "Up", foDown: "Down", foExclude: "Exclude", foInclude: "Add",
    foSwitches: "Switches", foLastCheck: "Last check", foEvery: "every {n} s",
    foCooldownLeft: "paused for {n} s", foProbeOk: "probe {ms} ms · {via}", foProbeFail: "probe failed",
    foState_healthy: "Healthy", foState_starting: "Starting", foState_failing: "Failing", foState_unhealthy: "Unhealthy",
    foState_cooldown: "Paused", foState_down: "Not up", foState_excluded: "Excluded",
    navPolicy: "Routing", polSub: "Rules by domain, geosite, geoip and network: what goes through the VPN, what bypasses it, what is blocked.",
    polNoGateway: "Rules work only in gateway mode: turn on AWG_AUTO_ROUTE and check the LAN interface on the Maintenance page.",
    polDefault: "Everything else", 
    polLearned: "Learned addresses", polQueries: "DNS queries",
    polDnsOff: "DNS forwarder is off",
    polAct_proxy: "through VPN", polAct_direct: "bypass VPN", polAct_drop: "block",
    polEnable: "Turn on rule-based routing", polEnableHint: "Without it all LAN traffic goes to the primary tunnel.",
    polDefaultHint: "For everything that matches no rule.", polGeoKeepFull: "Keep whole databases", polGeoKeepFullHint: "Otherwise only the categories used by the rules are on disk: 1.5 MB instead of 90 for runetfreedom.", polGeoCompactOf: "{kept} of {total} categories stored",
    polGeoEveryHint: "0 — manual only.",
    polRulesHint: "ACTION CONDITION. Actions: PROXY, PROXY@tunnel or PROXY@group, DIRECT, DROP. Conditions: domain:, full:, keyword:, geosite:, geoip:, a network or an IP. Domains use the first matching rule, addresses the most specific prefix. # starts a comment.",
    cov_ip: "IP list ready", cov_self: "Finds IPs itself", cov_dns: "From DNS requests", cov_part: "Partial", covWhyOff: "the container neither looks up site IPs nor sees DNS requests of your devices. Turn on \"Addresses for rules\" on the DNS page.",
    covWhyKeyword: "a keyword condition works only when the DNS of your devices goes through the container.", covWhyMany: "the lists hold {all} domains, the container checks {n}. The rest will bypass the VPN unless there is an IP list for them.",
    covWhyHard: "some servers work on subdomains whose names are not known in advance. Their addresses will bypass the VPN.", covTwin: "IPList has their addresses.", covTake: "Take from IPList", covMoved: "Conditions replaced with IPList. Save the rules.", covMore: "More rules with incomplete addresses: {n}",
    rsTitle: "Addresses for rules", rsHint: "The container finds the IPs of the sites in your rules and fills the address list or BGP. Your devices keep their DNS.", rsOn: "Find site IPs itself", rsOnHint: "Every 10 minutes through the DNS bypassing the VPN; if that one is not encrypted, through the VPN. An address is kept for a day.",
    rsNow: "Now", rsCount: "Domains: {n} · addresses: {a}", rsSkipped: "Beyond the limit of 1000 domains: {n}", rsAt: "Updated {at}", rsWait: "Collecting addresses…", rsFail: "DNS does not answer", rsRulesOff: "Rules are off",
    rosBgpLeak: "If the container stops, its routes disappear and the traffic bypasses the VPN. In Address-List mode it is blocked instead.", rosBgpNoPass: "No router password: BGP announcements work without it, DNS forwarding does not.",
    bgpTitle: "BGP servers", bgpHint: "The container receives lists of networks from them. The rules decide where they go: the routes change nothing by themselves.", bgpAdd: "Add server", bgpEmpty: "No servers yet", bgpEmptyHint: "antifilter.download, antifilter.network or your own BGP server will do.",
    bgpNets: "Networks received", bgpLists: "Lists", bgpChanged: "Last change", bgpSince: "Connected", bgpEdit: "Set up", bgpClose: "Collapse", bgpNew: "Not saved", bgpOff: "Off", bgpInRules: "Its lists are used by the rules", bgpKept: "The previous list stays in use",
    bgpDropped: "Beyond the limit: {n}", bgpRefused: "Private, special and oversized networks refused: {n}", bgpFormHint: "Known servers fill in by themselves, your own is typed in.", bgpAddrHint: "IPv4 or IPv4:port. The usual port is 179.", bgpRemoteAS: "Server AS",
    bgpLocalHint: "Any of 64512–65534 except the server AS.", bgpVia: "Connect", bgpViaHint: "BGP is not encrypted: directly, your provider sees the connection and can cut it.", bgpViaOpt_vpn: "Through the VPN", bgpViaOpt_direct: "Directly, bypassing the VPN", bgpViaOpt_auto: "Through the VPN first, directly if that fails",
    bgpVia_vpn: "through VPN", bgpVia_direct: "directly", bgpVia_auto: "through VPN or directly", bgpPass: "Password (MD5)", bgpPassHint: "Only if the server requires it.", bgpPassNone: "not set", bgpPassDrop: "Remove the saved password", bgpLimitHint: "Anything beyond it is not accepted.",
    bgpOn: "Receive lists", bgpCheckOK: "Answers {via}", bgpSaved: "BGP servers saved.", bgpNoGateway: "BGP servers work only in gateway mode.", bgpAll: "everything the server sent", bgpMark: "mark {tag}", pkNets: "networks: {n}", geoAbout_bgp: "Lists of external BGP servers",
    dnsProxyHint: "For sites that go through the VPN. The query travels inside the tunnel.", dnsDirectHint: "For sites opened directly and for the container itself. Without encryption your provider sees these queries.",
    dnsSaved: "DNS settings saved.", dnsCheck: "Check", dnsChecking: "Checking…", dnsAnswers: "Answers · {ms} ms", dnsSilent: "Not working", dnsServer: "Server", dnsOwn: "Own server", dnsOwnHint: "IP, https://…/dns-query (DoH) or tls://… (DoT).", dnsOwnAddr: "Server address",
    dnsOwnIP: "Server IP", dnsOwnIPHint: "Saved as a static record for {name}: the container will not look it up with a plain query.", dnsEnc: "Encryption", dnsEncHint: "DoH uses port 443, DoT uses port 853.", dnsPlain: "No encryption",
    dnsPin: "Certificate fingerprint", dnsPinHint: "Only for a self-signed one: then this certificate alone is trusted.", dnsBackup: "Backup server", dnsBackupHint: "Used when the main one does not answer. Same encryption.", dnsNone: "None",
    dnsCert: "Certificate", dnsCertPlain: "Nothing to verify without encryption", dnsCertOK: "Verified, valid until {until}", dnsCertPinned: "Matches the fingerprint, valid until {until}", dnsCertNone: "Not verified: the server was rejected", dnsCertLater: "Verified on every connection", dnsFp: "Server fingerprint:",
    dnsNoteQuad9: "blocks dangerous sites", dnsNoteAdguard: "removes ads", dnsRecTitle: "Static records", dnsRecHint: "A name and its IP. The container takes these names from here and asks nobody; your records also answer devices at home.",
    dnsRecAdd: "Add record", dnsRecName: "Name", dnsRecBuiltin: "Built-in: {name}", dnsRecEdit: "Edit", dnsRecEmpty: "No records.", dnsLocalTitle: "Home names", dnsLocalHint: "The names of your devices are known to the router, not to servers on the internet.",
    dnsLocalLabel: "Ask the router", dnsLocalNote: "Domains separated by commas. Empty: the router is not asked.",
    polProxyDNS: "DNS through VPN", polDirectDNS: "DNS bypassing VPN",
    polSaved: "Rules saved.", polSavedWarn: "Rules saved, but:",
    polTestLabel: "Site or IP", polTestBtn: "Test", 
    // routing editor
    rtAdd: "Add service", rtSearch: "Search rules", rtFltAll: "All", rtFltProxy: "Via VPN", rtFltDirect: "Direct", rtFltDrop: "Blocked", rtFltOff: "Off", rtFltDevs: "With devices", rtFltExtra: "With ports", rtHits: "Connections by this rule right now: {n}",
    rtColDevices: "Devices", rtAllDevices: "All devices", rtNDevices: "{n} dev.", rtDevicesOf: "Devices of rule \"{name}\"",
    rtScopeAll: "All devices", rtScopeSearch: "Find a device", rtScopeChosen: "Selected: {n}",
    rtScopeReset: "reset", rtScopeNoDevices: "No devices yet: add them on the \"Devices\" page.", rtScopeGoDevices: "Open \"Devices\"",
    rtPorts: "Destination ports", rtPortsHint: "For example 443 or 27000-27100, comma-separated. Empty — any.", rtNet: "Protocol",
    rtNetAny: "Any", rtNetTcp: "TCP", rtNetUdp: "UDP", rtNetBoth: "TCP and UDP", rtPortsBad: "Ports: a number 1–65535 or a range such as 8000-8100",
    rtScopeMixed: "The conditions of this rule have different limits. After \"Done\" they all get one.",
    rtScopeNote: "A rule with devices or ports is checked before general rules: for these devices it wins.",
    rtScopeEmpty: "Turn off \"All devices\" and pick at least one device.",
    rtColService: "Service", rtColConds: "Conditions", rtColDest: "Goes to", rtColOn: "On",
    rtDestProxy: "Via VPN", rtTunnels: "Tunnels", rtGroups: "Groups", rtDestDirect: "Direct", rtDestDrop: "Block", rtMixed: "Mixed", rtGone: "not found",
    rtDestOf: "Send to: {name}", rtToggleOn: "Turn on rule: {name}", rtToggleOff: "Turn off rule: {name}", rtStateOn: "on", rtStateOff: "off",
    rtGrip: "Move: {name}. Position {n} of {m}. Up and down arrows change the order.", rtGripLocked: "The order cannot change while a search or filter is active",
    rtMoved: "{name}: position {n} of {m}", rtEdit: "Edit", rtDup: "Duplicate", rtUp: "Move up", rtDown: "Move down", rtCopy: "{name} (copy)",
    rtMore: "{n} more", rtCustom: "Custom rules ({n})", rtEmpty: "No conditions", rtNoCond: "no conditions",
    rtNoRules: "No rules yet", rtNoRulesHint: "Add a service: for example YouTube through the VPN and Russian addresses direct.",
    rtNoMatch: "Nothing found", rtNoMatchHint: "Change the search or the filter.",
    rtOrderHint: "For domains the top rule wins, for addresses the most specific network. Rules with devices or ports are checked first.",
    rtBadLines: "The engine does not understand {n} lines. The rules will not save while they are there: fix them in the text or delete them.", rtBadShow: "Show the text", rtBadDrop: "Delete these lines",
    rtOffCond: "off", rtMissing: "category is not in the loaded databases",
    rtUnsaved: "Not saved", rtRevert: "Discard", rtReverted: "Changes discarded.",
    rtAdv: "Rules text", rtAdvHint: "The same rules as plain text, handy for copying and bulk edits",
    rtPresetLabel: "List sources", 
    svcRu: "Russia (IP)", svcPrivate: "Local networks", rtDlgAdd: "Add service", rtDlgEdit: "Edit: {name}", rtCatalog: "Service catalog", 
    rtCatalogSearch: "Find a site or topic", 
    rtCatNone: "Nothing found.",
    rtName: "Name", rtConds: "What the rule covers", rtKind: "Condition type", rtKindAuto: "Auto-detect",
    rtKindDomain: "Domain and subdomains", rtKindFull: "This exact name", rtKindKeyword: "Part of a name", rtKindCidr: "Network or IP",
    rtCondValue: "Domains, networks or categories", rtCondAdd: "Add", rtCondRemove: "Remove condition {v}", rtCondNone: "Pick sites or topics on the left",
    rtCondNeed: "Add at least one condition.", rtCondBad: "Not understood: {v}", rtCondDup: "already there: {v}",
    rtDest: "Where to send the traffic", rtDone: "Done", rtCancel: "Cancel", rtAdded: "Added: {name}",
    polGeoTitle: "Sources", 
    polGeoSize: "Size", polGeoDate: "Updated", 
    polGeoHave: "Present", polGeoMissing: "Not in the database",
    navRouter: "RouterOS", rosSub: "The container gives the router the addresses for the VPN and takes over DNS for the needed domains.",
    rosNoGateway: "The integration works only in gateway mode: turn on AWG_AUTO_ROUTE and check the LAN interface.",
    rosSyncNow: "Sync now", rosSynced: "Sync done.", rosSaved: "RouterOS settings saved.", rosTest: "Test connection", rosTestOk: "Connection works: {who}.",
    rosModeLabel: "Mode", rosMode_off: "Off", rosMode_address_list: "Address-List", rosMode_bgp: "BGP",
    rosModeHint_off: "The router is set up by the router-setup.rsc scripts only.",
    rosModeHint_address_list: "PROXY networks and DNS-learned addresses go into an address list; the router's mangle sends them to the container.",
    rosModeHint_bgp: "PROXY networks and DNS-learned addresses are announced to the router over BGP with next-hop = container. IPv4 only.",
    rosNoRouter: "router not queried yet", rosStatic: "Networks from rules", rosStaticNote: "PROXY: networks and geoip", rosDropped: "{n} over the limit", rosFill: "Loading the list to the router: {a} of {b}", rosOver: "The router will not get every network from the rules: {n} are over the limit ({lim}). If the router sends only listed addresses to the container, these networks will bypass the tunnel.", rosOverBtn: "Change the limit",
    rosDynamic: "Addresses from DNS", rosDynamicNote: "with a limited lifetime", rosDomains: "Domains in DNS FWD", rosFwdTo: "forwarded to {ip}", rosDnsOff: "forwarding is off",
    rosAnnounced: "Announced networks", rosBgpErr: "Last error", rosBgp_idle: "Not running", rosBgp_connecting: "Connecting", rosBgp_established: "Established", rosBgp_error: "Error",
    rosURL: "Router address", rosURLHint: "https://IP; http only for a private IP on the veth.",
    rosUser: "User", rosPass: "Password", rosPassKept: "saved — leave empty", rosPassHint: "Stored in state.json (0600) and never returned.",
    rosPin: "Certificate pin", rosPinHint: "sha256//… (SPKI) or the certificate's SHA-256: for the router's self-signed certificate.",
    rosList: "Address-list name", rosListHint: "You can use your own list. The same name goes to :global AWG31LIST. Other entries are left alone.",
    rosFwd: "Container IP", rosFwdHint: "Empty — detect from the LAN interface.", rosLimit: "Network limit", rosDynMin: "Lifetime of DNS addresses, min", rosDomLimit: "Domain limit",
    rosLocalAS: "Container AS", rosRemoteAS: "Router AS", rosPeer: "Router IP for BGP", rosPeerHint: "Empty — the LAN gateway.",
    rosSyncDNS: "Forward DNS of domain rules to the container", rosSyncDNSHint: "FWD entries in /ip/dns/static, so the container does not serve all DNS. Does not work while DoH is on at the router.",
    rosInsecure: "Do not verify the router certificate", rosInsecureHint: "Only without a pin: otherwise the password can be intercepted.",
    rosOnRouter: "What to set up on the router", rosOnRouterSub: "Run once in the RouterOS terminal (values come from the settings).",
    rosScrUser: "least-privilege user for the container",
    rosScrPass: "password",
    rosScrRest: "REST API for the container only (https; self-signed certificate, so set the pin)",
    rosScrBgp: "BGP: the router accepts only networks from the container, no default route",
    rosSetupTitle: "Set up the router with one command",
    rosSetupSub: "Run it in the RouterOS terminal. The container serves the script with these settings filled in; running it again is safe.",
    rosSetupMode: "What goes into the tunnel", rosSetupModeList: "Addresses from the list {list}", rosSetupModeAll: "All LAN traffic (the rules decide the rest)",
    rosSetupIIF: "Client interface list", rosSetupIIFHint: "Empty — any interface except the container veth (LAN for the \"all traffic\" mode). \"!WAN\" — everything except WAN. The list is created empty if it does not exist.",
    rosSetupBad: "A list name may contain latin letters, digits and _ . - (an interface list may start with \"!\"), up to 63 characters.",
    rosSetupCopy: "Copy", rosSetupCopied: "Command copied.", rosSetupCopyFail: "Could not copy: select the command and copy it by hand.",
    rosSetupNote: "The script holds no secrets. check-certificate=no is needed because the console certificate is self-signed: the request goes straight to the container.",
    navGroups: "Tunnel groups", grpSub: "Several VPS servers as one exit: connections are spread across the members and a failed one leaves the group on its own.",
    grpAdd: "Add group", grpNone: "No groups yet", grpNoneHint: "Create a group, add tunnels to it and use it as the primary exit or in rules: PROXY@group_name.",
    grpName: "Group name", grpMode: "Mode", grp_mode_balance: "Balancing", grp_mode_ordered: "In order",
    grpModeNote_balance: "New connections are spread across the healthy members by weight; one flow stays in one tunnel.",
    grpModeNote_ordered: "Traffic goes through the first healthy member; if it fails, through the next one.",
    grpMembers: "Members", grpColMember: "Tunnel", grpColWeight: "Weight", grpAddMember: "Tunnel to add", grpAddBtn: "Add",
    grpNoMembers: "The group has no tunnels.", grpNoFree: "No free client profiles.", grpInRoute: "In the route", grpNotSaved: "Not saved",
    grpRemove: "Remove", grpTable: "table {n}", grpActiveOf: "{a} of {n} in the route", grpRouteErr: "route not applied",
    grpEmpty: "No healthy members: nothing goes through the group right now (with the kill switch on, traffic is blocked).",
    grpSaved: "Groups saved.", grpSavedWarn: "Saved, but not everything came up",
    grpNoGateway: "Groups work only in gateway mode: turn on AWG_AUTO_ROUTE and check the LAN interface on the Maintenance page.",
    grpAffinity: "Client affinity", grpAffinity_: "Off: each connection on its own", grpAffinity_client: "All connections of a client through one tunnel",
    grpAffinityNote_: "Connections of one client may use different tunnels (and different exit addresses).",
    grpAffinityNote_client: "Hash by the client address: a site sees one exit address per client while the tunnel is healthy. The kernel setting is one per container: if any group turns it on, it applies to all.",
    grpHashClient: "by client", grpHashClientPair: "by client–server pair",
    grpV6Fallback: "The kernel did not accept an IPv6 route with several members (AWG_GROUP_IPV6_BALANCE=on): IPv6 goes through one member of the group. IPv4 is balanced as usual.",
    grpHashPairNote: "The kernel has no fib_multipath_hash_fields (Linux 6.0+ needed): connections of a client to one server use one tunnel, to different servers different tunnels.",
    grpHashWarn: "fib_multipath_hash_policy is \"{v}\" now: the kernel spreads flows by address, not by port, so all traffic of one client will use one tunnel. Set net.ipv4.fib_multipath_hash_policy=1 (container sysctls).",
    grpHashPorts: "by ports", grpHashAddr: "by addresses", grpHashUnknown: "unknown",
    grpMakePrimary: "Make primary", grpDeleteGroup: "Delete group",
    foNoteGroup: "The primary is the group \"{name}\": the priority list is not used for switching, the group checks its members and drops failed ones from the route itself.",
    netTitle: "Network", netGateway: "Gateway mode", netLan: "LAN interface", netKill: "Kill switch", netIPv6: "IPv6 in the tunnel", netTable: "Routing table",
    toolBackupDone: "Backup saved", netInbound: "Home network", netInHint: "Devices and subnets at home. They will see the container address.", netInLocked: "Set for all tunnels by the AWG_TUNNEL_INBOUND variable.", netInOn: "{name}: access is open.", netInOff: "{name}: access is closed.", netInet: "Internet through my home", netInetHint: "Clients of this VPN can go online from your home address. Needs “Home network”.", netInetToo: "(and internet)", bkPass: "Backup password", bkPassHint: "At least 10 characters. You will need it to restore.", bkPass2: "Backup password again", bkMe: "Console password", bkMeHint: "Confirms that it is you.", bkShort: "The backup password is shorter than 10 characters", bkSealed: "The backup is encrypted, made {at}, version {v}.", bkOpen: "The backup is not encrypted, made {at}, version {v}.", bkAny: "Older backups without encryption also work.", bkOther: "Another file", netInLead: "What is open to those who come from this VPN: the server and its clients. With everything off, only replies to your own connections pass.", netCon: "This console and the container DNS", netConHint: "Off: nothing opens at the container address from the tunnel. If you are signed in through this tunnel now, you will lose the connection.", whyBusy: "Checking the path: DNS, rules, the router list, the tunnel, the site. Up to a minute.", whyT_dns: "DNS", whyT_rule: "Rule", whyT_list: "Router list", whyT_tunnel: "Tunnel", whyT_site: "Site", whyT_device: "Device", whyOk: "{q}: the site answers and the path is fine. If it does not open on a device, the cause is the device or its DNS.", whyPart: "{q}: no errors on the path, but the site itself could not be checked.", whySoft: "The path exists, with a reservation marked below.", whyBad_dns: "It breaks at DNS: the container could not find the site address.", whyBad_rule: "It breaks at the rules.", whyBad_list: "It breaks at the router: it will not send this address to the container.", whyBad_tunnel: "It breaks at the tunnel: it is not working.", whyBad_site: "The tunnel works, but the site does not open through it. Try another server.", whyBad_direct: "The site bypasses the VPN and does not open directly. Your provider may be blocking it: add a rule.", why_dnsIP: "An address is checked, no name lookup is needed.", why_dnsOff: "The container DNS is off: there is no way to find the address, only the rules are checked.", why_dnsErr: "DNS servers did not answer: {err}.", why_dnsNone: "No such name, or it has no addresses.", why_dnsOk: "Address found: {ip} ({n} in total).", why_ruleDrop: "Blocked by rule {rule}.", why_ruleDirect: "Bypasses the VPN: {rule}.", why_ruleOff: "Rules are off: everything goes through the VPN.", why_ruleProxy: "Through the VPN: {rule}.", why_ruleNoIP: "The name matches rule {rule}, but the container does not know address {ip} yet and will let it bypass the VPN. A list with IP addresses or DNS through the container helps.", why_listOff: "The container does not keep a list on the router: all traffic comes in, or the list is kept by hand.", why_listErr: "The router did not answer: {err}", why_listOk: "{ip} is in list {list}.", why_listPart: "List {list} has only some of the site addresses: {n} of {all}. Sometimes it will open without the VPN.", why_listFill: "{ip} is not in list {list} yet: it is loading, {a} of {b}.", why_listLimit: "{ip} is not in list {list}: {dropped} networks are over the limit of {limit}.", why_listNo: "{ip} is not in list {list}. Press “Sync now” on the RouterOS page.", why_listBGP: "BGP is up, networks announced to the router: {n}.", why_listBGPDown: "There is no BGP session with the router.", why_tunOk: "{name} works{hsago}.", whyHs: ", the server answered {s}s ago", why_tunBlocked: "{name} is not working, the kill switch keeps traffic from bypassing the VPN.", why_tunNone: "{name} is not working, traffic will bypass the VPN.", why_tunErr: "{name} does not answer: {err}.", why_tunUnknown: "{name} is up but not checked yet.", whyVia: "Through {name}", whyDirect: "Directly", why_siteUDP: "UDP cannot be checked: a site does not have to answer.", why_siteFail: "{via}: {ip}, port {port}, does not answer.", why_siteRefused: "{via}: {ip} answers, but port {port} is closed.", why_siteOpen: "{via}: port {port} is open, {ms} ms.", why_siteCert: "{via}: a foreign certificate answers. The connection is intercepted or the site is misconfigured.", why_siteCut: "{via}: it connects, but breaks when encryption starts. This is what blocking usually looks like.", why_siteOk: "{via}: answers in {ms} ms, the certificate is valid.", why_devYes: "Connections to the site now: {n} ({who}).", why_devNo: "No connections to this site through the container now. Open it on the device and try again.", whyFixDns: "DNS settings", whyFixRules: "Open the rules", whyFixRouter: "Open RouterOS", whyFixTun: "Open the tunnels", whyRules: "How the rule was chosen", whyRulesH: "The order of rule checks, for those who need details", repTitle: "Troubleshooting report", repHint: "One text file instead of a dozen screenshots. It is built in your browser, the container does not send it anywhere.", repShow: "View", repClose: "Hide", repGet: "Download", repDone: "Report saved", repHide: "Hide addresses and sites", repHideHint: "Server addresses, home subnets and sites from the rules become labels: server-1, net-1, site-1. Tunnel and rule names stay.", repIn: "Included", repInV: "Versions, tunnels, rules, router", repLog: "Log", repLogV: "The last 300 lines", repNever: "Left out", repNeverV: "Keys, passwords, tokens, links", rep_server: "server", rep_net: "net", rep_addr: "addr", rep_site: "site", repS_net: "network", repS_tun: "tunnels", repS_rules: "rules", repS_ros: "router", repS_log: "log", repFail: "not received", repUp: "up", repDown: "stopped", repServer: "server profile", repNoHs: "no handshake",
    netInTitle: "Access through the tunnel", netInNone: "closed for all tunnels", netInAll: "open for all tunnels", sumInbound: "Connections from the tunnel are not blocked", sumInFail: "Access through the tunnel may not work",
    netKillErr: "not active", netOn: "on", netOff: "off", netHint: "Set by AWG_AUTO_ROUTE, AWG_LAN_IFACE, AWG_KILLSWITCH and AWG_ENABLE_IPV6. With the kill switch on, LAN traffic is dropped while no tunnel is up.",
    aboutTitle: "About the container", aboutUser: "Administrator",
    aboutTls: "Connection", tlsOk: "protected by TLS", tlsNo: "no TLS: do not expose this port to a network", 
  },
};
const LANG_KEY = "awg31_lang";
const THEME_KEY = "awg31_theme";
let theme = "dark";
try { if (localStorage.getItem(THEME_KEY) === "light") theme = "light"; } catch (_) { /* хранилище закрыто */ }
function setTheme(v) {
  theme = v; document.documentElement.dataset.theme = v;
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.content = v === "light" ? "#ffffff" : "#15181c";
  try { localStorage.setItem(THEME_KEY, v); } catch (_) { /* хранилище закрыто */ }
}
setTheme(theme);
function pickLang() {
  try { const v = localStorage.getItem(LANG_KEY); if (v === "ru" || v === "en") return v; } catch (_) { /* хранилище недоступно */ }
  return (navigator.language || "ru").toLowerCase().startsWith("en") ? "en" : "ru";
}
let lang = pickLang();
function t(key, params) {
  let s = (I18N[lang] && I18N[lang][key]) || I18N.ru[key] || key;
  if (params) for (const [k, v] of Object.entries(params)) s = s.split("{" + k + "}").join(String(v));
  return s;
}

// Причины от сервера приходят по-русски; в английском интерфейсе известные переводим, остальное (тексты ошибок) оставляем как есть.
const FO_REASONS_EN = [
  [/не в списке резервирования/g, "not in the failover list"],
  [/нет рукопожатия/g, "no handshake"],
  [/рукопожатие (\d+) с назад/g, "handshake $1 s ago"],
  [/ждём первое рукопожатие/g, "waiting for the first handshake"],
  [/поднят резервом/g, "brought up as standby"],
  [/не поднялся: /g, "failed to come up: "],
  [/^проба /g, "probe "],
  [/ неисправен: /g, " is unhealthy: "],
];
const foReason = (r) => (lang === "en" ? FO_REASONS_EN.reduce((acc, [re, to]) => acc.replace(re, to), String(r || "")) : r);
function setLang(l) {
  lang = l;
  try { localStorage.setItem(LANG_KEY, l); } catch (_) { /* не критично */ }
  document.documentElement.lang = l;
  render();
}

/* ---------- DOM-помощники ---------- */
function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "value" || k === "checked" || k === "disabled" || k === "selected") el[k] = v;
    else if (v === true) el.setAttribute(k, "");
    else el.setAttribute(k, v);
  }
  for (const kid of kids.flat(Infinity)) {
    if (kid == null || kid === false) continue;
    el.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
  }
  return el;
}

async function api(method, path, body) {
  // английскому интерфейсу сервер отвечает английскими текстами ошибок
  const opts = { method, headers: lang === "en" ? { "X-Lang": "en" } : {}, credentials: "same-origin" };
  if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  const res = await fetch(path, opts);
  let data = {};
  try { data = await res.json(); } catch (_) { /* пустой ответ */ }
  if (!res.ok) {
    const err = new Error(data.error || ("HTTP " + res.status));
    err.status = res.status;
    err.data = data;
    throw err;
  }
  return data;
}

/* ---------- форматирование ---------- */
function fmtBytes(n) {
  const u = lang === "ru" ? ["Б", "КиБ", "МиБ", "ГиБ", "ТиБ"] : ["B", "KiB", "MiB", "GiB", "TiB"];
  let i = 0;
  n = Number(n) || 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return (i ? n.toFixed(1) : String(Math.round(n))) + " " + u[i];
}
function fmtAgo(unix) {
  if (!unix) return t("never");
  const s = Math.max(0, Math.floor(Date.now() / 1000 - unix));
  let n = s, u = "s";
  if (s >= 86400) { n = Math.floor(s / 86400); u = "d"; }
  else if (s >= 3600) { n = Math.floor(s / 3600); u = "h"; }
  else if (s >= 60) { n = Math.floor(s / 60); u = "m"; }
  return t("ago_" + u).replace("{n}", String(n));
}
function fmtDate(iso) {
  const d = new Date(iso);
  if (!iso || isNaN(d) || d.getFullYear() < 2000) return t("never");
  return new Intl.DateTimeFormat(lang, { dateStyle: "medium", timeStyle: "short" }).format(d);
}
function fmtInterval(min) {
  if (!min) return t("subOff");
  if (min % 1440 === 0) return t("days", { n: min / 1440 });
  if (min % 60 === 0) return t("hours", { n: min / 60 });
  return t("minutes", { n: min });
}
function shortKey(k) { return k && k.length > 14 ? k.slice(0, 6) + "…" + k.slice(-6) : (k || "—"); }

function fmtDur(sec) {
  sec = Math.max(0, sec | 0);
  const d = Math.floor(sec / 86400), hh = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
  const [ud, uh, um] = lang === "ru" ? ["д", "ч", "мин"] : ["d", "h", "min"];
  return d ? d + ud + " " + hh + uh : hh ? hh + uh + " " + m + um : m + " " + um;
}

/* ---------- состояние ---------- */
const S = {
  auth: null,        // {configured, authenticated, user}
  data: null,        // ответ /api/status
  route: { page: "overview" },
  flash: null,       // {kind: ok|error|warn, text}
  dirty: false,      // в форме есть несохранённый ввод: не перерисовывать страницу по таймеру
  busy: false,
  newMode: "conf",
  newName: "",       // имя нового профиля переживает переключение режима
  authError: "",
  missed: 0,         // подряд неудачных опросов /api/status
  okAt: 0,           // когда данные обновлялись в последний раз
  pfFilter: "all",   // фильтр списка профилей
};
// Пометка «есть несохранённое» видна всей странице: по ней показывается панель сохранения.
let dirtyFlag = false;
Object.defineProperty(S, "dirty", { get: () => dirtyFlag, set: (v) => { dirtyFlag = !!v; document.body.classList.toggle("is-dirty", dirtyFlag); } });
const root = document.getElementById("app");
let sideEl = null, mainEl = null;
// Один постоянный регион для озвучивания: его текст меняется только при смене смысла,
// а не при каждой перерисовке страницы по таймеру.
const live = h("div", { class: "sr-only", role: "status", "aria-live": "polite" });
document.body.append(live);
function announce(text) { if (live.textContent !== text) live.textContent = text; }

function say(kind, text) { S.flash = { kind, text }; }

const PAGES = ["start", "profiles", "new", "failover", "groups", "policy", "devices", "lists", "trace", "monitor", "map", "router", "maintenance", "backup", "notify", "log", "access"];
const SUBS = { lists: ["geo", "extra", "bgp", "dns"], router: ["state", "connect", "sync", "setup"] };
function parseRoute(hash) {
  const parts = (hash || location.hash || "#/").replace(/^#\/?/, "").split("/").filter(Boolean).map(decodeURIComponent);
  if (parts[0] === "tools") return { page: "lists", tab: "geo" }; // прежний адрес «Инструментов»
  if (parts[0] === "p" && parts[1]) return { page: "profile", name: parts[1], tab: ["config", "sub"].includes(parts[2]) ? parts[2] : "overview" };
  if (!PAGES.includes(parts[0])) return { page: "overview" };
  const subs = SUBS[parts[0]];
  return { page: parts[0], tab: subs ? (subs.includes(parts[1]) ? parts[1] : subs[0]) : "" };
}
function go(path) {
  S.flash = null; S.dirty = false;
  if (location.hash === "#" + path) { S.route = parseRoute(); renderSide(); renderMain(); } else location.hash = path;
}
// Данные страницы при входе на неё. Переход между группами одной страницы правки не сбрасывает.
function enterPage(page) {
  S.why = null;
  if (page === "failover") { S.foEdit = null; loadFailover(true); }
  if (page === "groups") { S.grpEdit = null; loadGroups(true); }
  if (page === "policy" || page === "lists") { S.polEdit = null; S.extraEdit = null; S.bgpEdit = null; S.bgpSel = null; loadBGP(true); loadPolicy(true); }
  if (page === "router") { S.rosEdit = null; loadRouter(true); }
  if (page === "start") { S.wz = null; S.polEdit = null; loadPolicy(true); S.rosEdit = null; loadRouter(true); }
  if (page === "access") { S.sess = null; loadSessions(true); }
  if (page === "backup") { S.tr = null; loadCopies(true); S.polEdit = null; loadPolicy(true); }
  if (page === "notify") { S.ntEdit = null; loadNotify(true); }
  if (page === "devices") { S.devEdit = null; S.leases = null; loadDevices(true); }
  if (page === "trace") { S.toolTest = null; loadDevices(true); }
  if (page === "monitor") loadMonitor(true);
  if (page === "map") { loadFlows(true); loadDevices(true); loadGroups(true); }
  if (page === "log") loadLog(true);
}
window.addEventListener("hashchange", () => {
  const was = routeKey(S.route);
  S.route = parseRoute(); S.flash = null;
  if (routeKey(S.route) !== was) { S.dirty = false; enterPage(S.route.page); }
  if (S.auth && S.auth.authenticated) { renderSide(); renderMain(); }
});
document.addEventListener("input", (e) => { if (e.target.closest && e.target.closest("#main form") && !e.target.closest("[data-nodirty]")) S.dirty = true; });
document.addEventListener("click", (e) => {
  for (const d of document.querySelectorAll(".row-menu[open]")) if (!d.contains(e.target)) d.open = false;
});
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  const d = document.querySelector(".row-menu[open]");
  if (d) { d.open = false; const sm = d.querySelector("summary"); if (sm) sm.focus(); }
});

async function act(fn, ok) {
  if (S.busy) return;
  S.busy = true;
  try {
    const r = await fn();
    const m = typeof ok === "function" ? ok(r) : ok; // текст или { kind, text }
    if (m) say(m.kind || "ok", m.text || m);
    S.dirty = false;
  } catch (e) {
    S.busy = false;
    if (e.status === 401) { S.auth = { configured: true, authenticated: false }; render(); return; }
    // Ошибка: страницу не перерисовываем, чтобы не стереть введённое (конфиг, пароль).
    say("error", e.message);
    renderFlash();
    return;
  }
  S.busy = false;
  await refresh();
}

async function refresh(quiet) {
  try {
    S.data = await api("GET", "/api/status");
    S.missed = 0; S.okAt = Date.now();
  } catch (e) {
    if (e.status === 401) { S.auth = { configured: true, authenticated: false }; render(); return; }
    S.missed++;
    if (!quiet) say("error", e.message);
  }
  // Открытое меню строки не закрываем перерисовкой по таймеру.
  if (quiet) { renderSide(); if (!S.dirty && !S.busy && !interacting() && !onPage("log")) renderMain(); } else { renderSide(); renderMain(); }
}

async function boot() {
  try { S.auth = await api("GET", "/api/auth/status"); } catch (e) { S.auth = { configured: true, authenticated: false }; S.authError = e.message; }
  S.route = parseRoute();
  if (S.auth.authenticated) { await refresh(); wizardAuto(); } else render();
  if (S.auth.authenticated) render();
}

/* ---------- каркас ---------- */
function themeBtn() {
  const next = theme === "dark" ? "light" : "dark", label = t(next === "light" ? "themeToLight" : "themeToDark");
  return h("button", { class: "icon-btn", id: "theme-btn", type: "button", title: label, "aria-label": label,
    onclick: (e) => { setTheme(next); const b = themeBtn(); e.currentTarget.replaceWith(b); b.focus(); } }, icon(theme === "dark" ? "moon" : "sun", 18));
}

function topbar() {
  const authed = S.auth && S.auth.authenticated;
  return h("header", { class: "topbar" },
    h("a", { class: "brand", href: "#/", "aria-label": "AmneziaWG 3.1" },
      h("span", { class: "brand-emblem" }, icon("shield", 18)), h("span", {}, "AmneziaWG ", h("b", {}, "3.1"))),
    h("div", { class: "top-actions" },
      h("div", { class: "lang", role: "group", "aria-label": t("language") },
        ["ru", "en"].map((l) => h("button", { type: "button", "aria-pressed": String(lang === l), onclick: () => setLang(l) }, l.toUpperCase()))),
      themeBtn(),
      authed && h("button", { class: "icon-btn", type: "button", title: t("refresh"), "aria-label": t("refresh"), onclick: () => refresh() }, icon("restart", 18)),
      authed && h("span", { class: "account-chip" }, icon("shield", 16), h("span", {}, h("b", {}, S.auth.user || "admin"), h("small", {}, t("roleAdmin")))),
      authed && h("button", { class: "text-btn", type: "button", onclick: logout }, icon("logout", 18), h("span", { class: "lbl" }, t("logout")))));
}

async function logout() {
  try { await api("POST", "/api/auth/logout"); } catch (_) { /* уже вышли */ }
  S.auth = { configured: true, authenticated: false }; S.data = null; S.flash = null;
  render();
}

function render() {
  document.title = "AmneziaWG 3.1 · AWG Console";
  document.documentElement.lang = lang;
  if (!S.auth) { root.replaceChildren(topbar(), h("div", { class: "loading" }, t("loading"))); return; }
  if (!S.auth.configured) { root.replaceChildren(topbar(), authView("setup")); return; }
  if (!S.auth.authenticated) { root.replaceChildren(topbar(), authView("login")); return; }
  sideEl = h("nav", { class: "sidebar", "aria-label": "AWG Console" });
  mainEl = h("main", { class: "main", id: "main" });
  root.replaceChildren(topbar(), h("div", { class: "shell" }, sideEl, mainEl));
  renderSide(); renderMain();
}

function profiles() { return (S.data && S.data.profiles) || []; }
function agg(p) {
  const peers = (p.iface && p.iface.peers) || [];
  let rx = 0, tx = 0, hs = 0;
  for (const x of peers) { rx += x.rx_bytes || 0; tx += x.tx_bytes || 0; hs = Math.max(hs, x.latest_handshake || 0); }
  return { rx, tx, hs, peers };
}
function addrOf(p) { return (p.summary && p.summary.addresses && p.summary.addresses[0]) || "—"; }

function renderSide() {
  if (!sideEl) return;
  const r = S.route, list = profiles(), sec = sectionOf(r.page);
  const link = (cur, ico, label, path) => h("a", { class: "side-link", href: "#" + path, "aria-current": cur ? "page" : null, title: label }, icon(ico, 20), h("span", { class: "lbl" }, label));
  const secLink = (k) => link(sec === k && r.page !== "profile", SECTIONS[k].icon, t(SECTIONS[k].label), "/" + SECTIONS[k].tabs[0][0]);
  sideEl.replaceChildren(...[
    h("div", { class: "side-title" }, h("span", {}, t("navInfra"))),
    link(r.page === "overview", "home", t("navOverview"), "/"), secLink("tunnels"), secLink("routing"), secLink("monitor"),
    list.length > 0 && [h("div", { class: "side-title side-group" }, h("span", {}, t("navProfiles")), h("span", { class: "badge" }, String(list.length))),
      list.map((p) => h("a", { class: "side-inst", href: "#/p/" + encodeURIComponent(p.name), "aria-current": r.page === "profile" && r.name === p.name ? "page" : null, title: p.name },
        sideDot(p), h("span", { class: "names" }, h("span", { class: "n" }, p.name), h("span", { class: "a" }, addrOf(p))), pingBadge(p), h("span", { class: "side-chev" }, icon("chevron", 15))))],
    h("div", { class: "side-title" }, h("span", {}, t("navSystem"))),
    link(r.page === "router", "link", t("navRouter"), "/router"), secLink("service"),
    h("div", { class: "side-foot" }, icon("tag", 16), h("span", { class: "ver" }, "v" + ((S.data && S.data.version) || "…"))),
  ].flat(Infinity).filter(Boolean));
  // телефон: меню — прокручиваемая строка значков, текущий раздел должен быть виден
  const cur = sideEl.querySelector('.side-link[aria-current="page"]');
  if (cur && sideEl.scrollWidth > sideEl.clientWidth) sideEl.scrollLeft = cur.offsetLeft - (sideEl.clientWidth - cur.offsetWidth) / 2;
}

function renderMain() {
  if (!mainEl) return;
  const r = S.route;
  const pages = { overview: pageOverview, profiles: pageProfiles, profile: pageProfile, new: pageNew, failover: pageFailover, groups: pageGroups, policy: pagePolicy, devices: pageDevices, lists: pageLists, trace: pageTrace,
    start: pageStart, monitor: pageMonitor, map: pageMap, router: pageRouter, maintenance: pageMaintenance, backup: pageBackup, notify: pageNotify, log: pageLog, access: pageAccess };
  mainEl.replaceChildren(h("div", { id: "flash-slot" }, flashBox()), pages[r.page](r));
  // Вкладки на узком экране прокручиваются: активная должна быть видна.
  for (const a of mainEl.querySelectorAll('.tabs [aria-current="page"], .rail [aria-current="page"]')) {
    const box = a.parentElement;
    if (box.scrollWidth > box.clientWidth) box.scrollLeft = a.offsetLeft - box.offsetLeft - 24;
  }
}

// Обновляет только блок сообщения: введённое в форме при этом сохраняется.
function renderFlash() {
  const slot = document.getElementById("flash-slot");
  if (!slot) return;
  const box = flashBox();
  slot.replaceChildren(...(box ? [box] : []));
  if (box && S.flash.kind === "error") slot.scrollIntoView({ block: "nearest" });
}

// Сообщение об успехе закрывается само, ошибки и предупреждения ждут человека. Отсчёт идёт, пока
// сообщение видно: наведение, фокус на нём и скрытая вкладка его останавливают.
function flashTimer(f) {
  let left = Math.min(10000, 4000 + f.text.length * 30);
  const step = 250, id = setInterval(() => {
    if (S.flash !== f) { clearInterval(id); return; }
    if (document.hidden || document.querySelector(".flash.toast:hover, .flash.toast:focus-within")) return;
    if ((left -= step) > 0) return;
    clearInterval(id); S.flash = null; renderFlash();
  }, step);
}

function flashBox() {
  if (!S.flash) return null;
  const f = S.flash, toast = f.kind === "ok", fresh = !f.shown;
  if (toast && fresh) flashTimer(f);
  f.shown = true;
  return h("div", { class: "flash " + f.kind + (toast ? " toast" : "") + (toast && fresh ? " is-new" : ""), role: f.kind === "error" ? "alert" : "status" },
    icon(f.kind === "ok" ? "check" : "alert", 18), h("div", { class: "msg" }, f.text),
    h("button", { type: "button", "aria-label": t("close"), onclick: () => { S.flash = null; renderFlash(); } }, icon("x", 16)));
}

function heading(eyebrow, title, sub, actions) {
  return h("div", { class: "page-heading" }, h("div", { class: "heading-row" },
    h("div", {}, h("div", { class: "eyebrow" }, eyebrow), h("h1", {}, title), sub && h("p", { class: "heading-sub" }, sub)),
    actions && h("div", { class: "actions" }, actions)));
}
/* ---------- разделы, вкладки и общие блоки страниц ---------- */
// Раздел = пункт меню. Внутри — вкладки (адреса страниц). Одна вкладка — одна задача и одна область во всю ширину.
const SECTIONS = {
  tunnels: { icon: "layers", label: "secTunnels", tabs: [["profiles", "tabProfiles"], ["groups", "tabGroups"], ["failover", "navFailover"]] },
  routing: { icon: "route", label: "navPolicy", tabs: [["policy", "tabRules"], ["devices", "navDevices"], ["lists", "tabLists"], ["trace", "tabTrace"]] },
  monitor: { icon: "activity", label: "navMonitor", tabs: [["monitor", "tabTraffic"], ["map", "tabMap"]] },
  service: { icon: "settings", label: "navMaint", tabs: [["maintenance", "tabState"], ["backup", "tabBackup"], ["notify", "navNotify"], ["log", "navLog"], ["access", "tabAccess"]] },
};
const sectionOf = (page) => (page === "profile" || page === "new" ? "tunnels" : Object.keys(SECTIONS).find((k) => SECTIONS[k].tabs.some(([p]) => p === page)));
const onPage = (...names) => names.includes(S.route.page);

function tabBar(items, label) {
  return h("nav", { class: "tabs", "aria-label": label }, items.map(([href, text, cur]) => h("a", { class: "tab", href, "aria-current": cur ? "page" : null }, text)));
}
// Заголовок страницы раздела: надзаголовок — раздел, h1 — вкладка, под ним вкладки.
function sectionHead(page, title) {
  const sec = SECTIONS[sectionOf(page)];
  return [heading(t("console") + " / " + t(sec.label), title || t(sec.tabs.find(([p]) => p === page)[1])),
    tabBar(sec.tabs.map(([p, l]) => ["#/" + p, t(l), p === page]), t(sec.label))];
}
const loadingPage = (page) => h("div", {}, sectionHead(page), h("div", { class: "loading" }, t("loading")));
// Рабочая область: заголовок и пояснение слева, действия справа.
function panel(o, ...body) {
  return h("section", { class: "card pnl" + (o.cls ? " " + o.cls : ""), id: o.id || null },
    (o.title || o.hint || o.actions) && h("div", { class: "pnl-head" }, h("div", { class: "pnl-t" }, o.title && h("h2", {}, o.title), o.hint && h("p", { class: "hint" }, o.hint)),
      o.actions && h("div", { class: "actions" }, o.actions)), body);
}
// Строка настройки: слева название и пояснение, справа значение. Одинакова на всех страницах.
function row(id, label, hint, control) {
  return h("div", { class: "row" }, h("div", { class: "row-l" }, h(id ? "label" : "span", { class: "row-t", for: id || null }, label), hint && h("p", { class: "hint" }, hint)),
    h("div", { class: "row-c" }, control));
}
function rows(title, ...items) { return h("div", { class: "rows" }, title && h("h3", {}, title), items); }
function sw(id, on, onchange, o) {
  return h("input", { type: "checkbox", role: "switch", class: "sw", id, checked: !!on, onchange: (e) => onchange(e.target.checked, e), ...(o || {}) });
}
const unit = (control, text) => h("span", { class: "unit" }, control, h("span", {}, text));
// Сведения только для чтения: название над значением, в несколько колонок.
function defs(...items) {
  return h("dl", { class: "defs" }, items.filter(Boolean).map(([l, v, n]) => h("div", {}, h("dt", {}, l), h("dd", {}, v), n && h("dd", { class: "hint" }, n))));
}
// Настройки большого раздела: меню групп слева, одна группа справа.
function railed(label, items, body) {
  return h("div", { class: "with-rail" }, h("nav", { class: "rail", "aria-label": label }, items.map(([href, ico, text, cur, mark]) => h("a", { class: "rail-a", href, "aria-current": cur ? "page" : null }, icon(ico, 17), h("span", {}, text), mark && h("i", { class: "dot " + mark })))),
    h("div", { class: "rail-body" }, body));
}
// Одна панель сохранения на все страницы: появляется, как только что-то изменили.
function savebar(save, revert) {
  return h("div", { class: "save-bar", role: "region", "aria-label": t("rtUnsaved") }, h("span", { class: "save-msg" }, icon("info", 16), t("rtUnsaved")),
    h("div", { class: "actions" }, h("button", { class: "btn btn-secondary", type: "button", onclick: revert }, t("rtRevert")),
      h("button", { class: "btn btn-primary", type: "button", onclick: save }, icon("check", 16), t("foSave"))));
}
const revertPage = (reset) => () => { S.dirty = false; reset(); renderMain(); announce(t("rtReverted")); };
function note(kind, text) { return h("div", { class: "flash " + kind, role: kind === "error" ? "alert" : "status" }, icon(kind === "warn" || kind === "error" ? "alert" : "info", 18), h("div", { class: "msg" }, text)); }
const moreHead = (title, summary) => h("summary", {}, h("span", { class: "row-l" }, h("span", { class: "row-t" }, title), summary && h("span", { class: "hint" }, summary)), icon("chevron", 18));
function more(key, title, summary, ...body) {
  S.open = S.open || {};
  return h("details", { class: "more", open: !!S.open[key], ontoggle: (e) => { S.open[key] = e.target.open; } }, moreHead(title, summary), body);
}
// Меню «⋯» для редких действий.
function dots(label, items) {
  return h("details", { class: "row-menu" }, h("summary", { class: "icon-btn", title: label, "aria-label": label }, icon("more", 18)), h("div", { class: "row-menu-list" }, items));
}
// Уход со страницы с несохранёнными правками.
function askLeave(go2) {
  const dlg = h("dialog", { class: "rt-dialog del-dialog", "aria-labelledby": "lv-title" });
  dlg.addEventListener("close", () => dlg.remove());
  dlg.append(h("form", { onsubmit: (e) => { e.preventDefault(); dlg.close(); S.dirty = false; go2(); } }, h("h2", { id: "lv-title" }, t("leaveTitle")), h("p", { class: "hint" }, t("leaveText")),
    h("div", { class: "actions form-actions" }, h("button", { type: "button", class: "btn btn-secondary", autofocus: true, onclick: () => dlg.close() }, t("leaveStay")), h("button", { type: "submit", class: "btn btn-danger" }, t("leaveGo")))));
  document.body.append(dlg); dlg.showModal();
}
const routeKey = (r) => [r.page, r.name || "", r.page === "profile" ? r.tab : ""].join("|");
document.addEventListener("click", (e) => {
  const a = e.target.closest && e.target.closest('a[href^="#/"]');
  if (!a || !S.dirty || e.defaultPrevented || e.ctrlKey || e.metaKey || e.button) return;
  if (routeKey(parseRoute(a.getAttribute("href"))) === routeKey(S.route)) return;
  e.preventDefault(); askLeave(() => { location.hash = a.getAttribute("href"); });
}, true);

/* ---------- состояние туннелей ---------- */
// Рукопожатие моложе этого срока (с) считаем свежим. WireGuard обновляет сессию примерно раз в 2 минуты
// при трафике; запас до 3 минут — рабочая граница интерфейса, а не требование протокола.
const HS_FRESH = 180;
const hsAge = (p) => { const a = agg(p); return a.hs ? Math.max(0, Math.floor(Date.now() / 1000 - a.hs)) : -1; };
function liveness(p) {
  if (!p.up) return "stopped";
  const age = hsAge(p);
  return age >= 0 && age <= HS_FRESH ? "live" : "wait";
}
const hasProblem = (p) => !!(p.error || (p.subscription && p.subscription.last_error));
function tunnelState(p) {
  if (p.error) return { key: "error", cls: "pill-off", label: t("stError") };
  const k = liveness(p);
  return k === "live" ? { key: k, cls: "pill-on", label: t("running") }
    : k === "wait" ? { key: k, cls: "pill-warn", label: t("stWaiting") } : { key: k, cls: "pill-idle", label: t("stopped") };
}
function pill(p) { const s = tunnelState(p); return h("span", { class: "pill " + s.cls }, s.label); }
// Время ответа через туннель: замер контейнера (раз в 15 секунд), не ping браузера.
function pingBadge(p) {
  if (!p.up || p.server) return null;
  const ms = p.ping_ms, title = ms ? t("pingTitle", { via: p.ping_via || "" }) : t("pingNone");
  return h("span", { class: "ping" + (!ms ? " is-none" : ms < 100 ? " is-good" : ms < 250 ? " is-mid" : " is-bad"), title }, ms ? t("pingMs", { n: ms }) : "—");
}
function sideDot(p) {
  const s = tunnelState(p);
  return [h("span", { class: "dot" + ({ live: " on", wait: " warn", error: " crit" }[s.key] || "") }), h("span", { class: "sr-only" }, s.label)];
}
function fleet(list) {
  const c = { all: list.length, live: 0, wait: 0, stopped: 0, bad: 0 };
  for (const p of list) { c[liveness(p)]++; if (hasProblem(p)) c.bad++; }
  return c;
}
const nameList = (ps) => ps.slice(0, 3).map((p) => p.name).join(", ") + (ps.length > 3 ? " +" + (ps.length - 3) : "");

// Одна фраза о состоянии: уровень, заголовок, пояснение. Порядок — от тяжёлого к лёгкому.
function summary(list, c) {
  const d = S.data || {}, net = d.network || {}, up = c.live + c.wait;
  if (S.missed >= 3) return { level: "crit", icon: "alert", head: t("sumLost"), detail: t("sumLostDetail", { s: Math.max(1, Math.round((Date.now() - S.okAt) / 1000)) }) };
  if (d.tunnel_error) return { level: "crit", icon: "alert", head: t("sumTunnelErr"), detail: d.tunnel_error };
  const broken = list.filter((p) => p.error), subErr = list.filter((p) => !p.error && hasProblem(p));
  if (broken.length) return { level: "crit", icon: "alert", head: t("sumErr"), detail: t("sumErrDetail", { names: nameList(broken) }) };
  if (net.error) return { level: "crit", icon: "alert", head: t("sumNetErr"), detail: net.error };
  if (!list.length) return { level: "info", icon: "info", head: t("sumEmpty"), detail: t("sumEmptyDetail") };
  if (!up) return { level: "warn", icon: "alert", head: t("sumNoneUp"), detail: t("sumNoneUpDetail", { total: list.length }) };
  if (subErr.length) return { level: "warn", icon: "alert", head: t("sumSubErr"), detail: t("sumErrDetail", { names: nameList(subErr) }) };
  const inErr = list.find((p) => p.inbound_error);
  if (inErr) return { level: "warn", icon: "alert", head: t(inErr.inbound ? "sumInFail" : "sumInbound"), detail: inErr.name + ": " + inErr.inbound_error };
  if (c.wait) return { level: "warn", icon: "alert", head: t("sumWait"), detail: t("sumWaitDetail", { names: nameList(list.filter((p) => liveness(p) === "wait")), min: HS_FRESH / 60 }) };
  return { level: "ok", icon: "shield", head: t("sumOk"), detail: t("sumOkDetail", { up, total: list.length }) };
}

const SVGNS = "http://www.w3.org/2000/svg";
function primaryBadge(p) { return p.primary && h("span", { class: "pill pill-warn", title: t("primaryHint") }, t("primary")); }
const doPrimary = (name) => act(() => api("POST", "/api/profiles/" + encodeURIComponent(name) + "/primary"), t("primaryDone", { name }));
function primaryBtn(p, small) {
  const net = (S.data && S.data.network) || {};
  if (!p.up || p.primary || !net.gateway || !net.lan_iface) return null;
  return h("button", { class: "btn btn-secondary" + (small ? " btn-small" : ""), type: "button", disabled: S.busy, onclick: () => doPrimary(p.name) }, icon("star", 16), t("makePrimary"));
}

/* ---------- действия ---------- */
const doUp = (name) => act(() => api("POST", "/api/profiles/" + encodeURIComponent(name) + "/up"), t("upDone", { name }));
const doDown = (name) => act(() => api("POST", "/api/profiles/" + encodeURIComponent(name) + "/down"), t("downDone", { name }));
function toggleBtn(p, small) {
  return h("button", { class: "btn btn-secondary" + (small ? " btn-small" : ""), type: "button", disabled: S.busy,
    onclick: () => (p.up ? doDown(p.name) : doUp(p.name)) }, icon(p.up ? "pause" : "play", 16), p.up ? t("down") : t("up"));
}
// Перед удалением показываем, что от этого зависит: правила, группы, основной маршрут.
// always — спрашивать и без зависимостей; later — удаление применится только после «Сохранить».
async function askDelete(kind, name, label, onYes, o) {
  o = o || {};
  let u = null;
  if (name) { try { u = await api("GET", "/api/usage/" + kind + "/" + encodeURIComponent(name)); } catch (e) { if (e.status === 401) { refresh(); return; } } }
  const rules = (u && u.rules) || [], groups = (u && u.groups) || [];
  if (!o.always && !rules.length && !(u && u.primary)) { onYes(); return; }
  const dlg = h("dialog", { class: "rt-dialog del-dialog", "aria-labelledby": "del-title" });
  const close = () => { if (dlg.open) dlg.close(); };
  dlg.addEventListener("close", () => dlg.remove());
  const note = (x) => h("li", {}, x);
  dlg.append(h("form", { onsubmit: (e) => { e.preventDefault(); close(); onYes(); } },
    h("h2", { id: "del-title" }, t({ profile: "delTitleProfile", group: "delTitleGroup", device: "delTitleDevice" }[kind], { name: label })),
    h("ul", { class: "del-notes" },
      kind === "profile" && note(t("delConf")), u && u.up && note(t("delUp")), u && u.primary && note(t("delPrimary")), u && u.subscription && note(t("delSub")),
      groups.length > 0 && note(t("delGroups", { names: groups.join(", ") })),
      kind === "profile" && u && !rules.length && !groups.length && note(t("delFree")),
      o.later && note(t("delLater"))),
    rules.length > 0 && [h("p", { class: "del-rules-t" }, t("delRules", { n: rules.length })),
      h("ul", { class: "del-rules mono" }, rules.slice(0, 8).map((x) => h("li", {}, x.name ? h("b", {}, x.name + ": ") : null, x.text)), rules.length > 8 && h("li", {}, t("delMore", { n: rules.length - 8 }))),
      h("p", { class: "info-line" }, icon("alert", 16), h("span", {}, t(kind === "device" ? "delRulesDev" : u.kill_switch ? "delRulesKill" : "delRulesNoKill")))],
    h("div", { class: "actions form-actions" },
      h("button", { type: "button", class: "btn btn-secondary", autofocus: true, onclick: close }, t("rtCancel")),
      h("button", { type: "submit", class: "btn btn-danger" }, icon("trash", 16), t("delete")))));
  document.body.append(dlg);
  dlg.showModal();
}
const askDeleteProfile = (p) => askDelete("profile", p.name, p.name,
  () => act(async () => { await api("DELETE", "/api/profiles/" + encodeURIComponent(p.name)); go("/profiles"); }, t("deleted", { name: p.name })), { always: true });
function deleteBtn(p, small) {
  return h("button", { class: "btn btn-danger" + (small ? " btn-small" : ""), type: "button", disabled: S.busy, onclick: () => askDeleteProfile(p) }, icon("trash", 16), t("delete"));
}

/* ---------- страницы ---------- */
function segWin(pfx) {
  const win = String(S.monWin || 900);
  return h("div", { class: "period", role: "group", "aria-label": t("ovPeriod") }, [["300", t("win5")], ["900", t("win15")], ["3600", t("win60")]]
    .map(([v, l]) => h("button", { type: "button", id: pfx + v, "aria-pressed": String(v === win), onclick: () => { S.monWin = +v; loadMonitor(); renderMain(); } }, l)));
}
function statusStrip(sum, facts) {
  return h("section", { class: "hero", "data-level": sum.level, "aria-label": t("statusTitle") },
    h("span", { class: "hero-mark" }, h("i", {})),
    h("div", { class: "hero-body" }, h("div", { class: "hero-head" }, sum.level === "ok" ? t("heroOk") : t("level_" + sum.level)), h("div", { class: "hero-sub" }, sum.level === "ok" ? sum.detail : sum.head + ". " + sum.detail)),
    h("div", { class: "hero-facts" }, facts.map(([l, v]) => h("div", {}, h("span", { class: "eb" }, l), h("b", {}, v)))),
    h("div", { class: "hero-ctl" }, segWin("hw"), h("span", { class: "hero-live" + (S.missed >= 3 ? " off" : "") }, h("i", {}), t(S.missed >= 3 ? "heroStale" : "heroLive"))));
}
// Плитка ресурса: заливка поднимается до текущей доли, цвет — уровень (как в панели).
function kpi(label, pcts, value, note, lim) {
  const v = pcts.length ? pcts[pcts.length - 1] : 0, lv = v >= lim[1] ? "crit" : v >= lim[0] ? "warn" : "ok";
  const stale = S.missed >= 3; // по старым цифрам «норму» не показываем
  const n = pcts.length, W = 300, H = 100, y = (q) => (H - Math.min(100, Math.max(0, q)) * 0.62 - 1).toFixed(1);
  const pts = (n > 1 ? pcts : [v, v]).map((q, i, a) => (i ? "L" : "M") + ((i / (a.length - 1)) * W).toFixed(1) + " " + y(q)).join(" ");
  const svg = svgEl("svg", { viewBox: "0 0 " + W + " " + H, preserveAspectRatio: "none", class: "kpi-svg", "aria-hidden": "true" });
  svg.append(svgEl("path", { d: pts + " L" + W + " " + H + " L0 " + H + " Z", class: "area" }), svgEl("path", { d: pts, class: "line" }));
  return h("div", { class: "kpi", "data-level": stale ? null : lv }, svg,
    h("div", { class: "kpi-top" }, h("span", { class: "eb" }, label), stale ? null : h("span", { class: "kpi-pill" }, lv === "ok" ? t("lvOk") : lv === "warn" ? t("lvWarn") : t("lvCrit"))),
    h("div", { class: "kpi-v" }, value), h("div", { class: "kpi-n" }, note));
}
function kpiRow() {
  const m = S.mon; if (!m) return h("div", { class: "loading" }, t("loading"));
  const ld = m.load || [], p = ld[ld.length - 1] || {}, hs = m.host || {}, r = hs.router;
  const used = (hs.disk_total || 0) - (hs.disk_free || 0), dp = hs.disk_total ? (100 * used) / hs.disk_total : 0, f1 = (x) => x.toFixed(1) + "%";
  return h("div", { class: "kpi-grid" },
    kpi(t("kpiCpu"), ld.map((x) => x.cpu), f1(p.cpu || 0), r ? t("kpiRouter") + r.model : t("kpiHost"), [70, 90]),
    kpi(r ? t("kpiMemR") : t("kpiMem"), ld.map((x) => memPct(x, "mem_used")), f1(memPct(p, "mem_used")), fmtBytes(p.mem_used || 0) + " / " + fmtBytes(p.mem_total || 0), [80, 92]),
    kpi(t("kpiCt"), ld.map((x) => memPct(x, "ct_mem")), fmtBytes(p.ct_mem || 0), f1(memPct(p, "ct_mem")) + t("kpiOfMem"), [40, 70]),
    kpi(t("kpiDisk"), [dp, dp], f1(dp), fmtBytes(used) + " / " + fmtBytes(hs.disk_total || 0), [75, 90]));
}
function factStrip(items) { return h("div", { class: "fact-strip" }, items.map(([l, v]) => h("div", {}, h("span", {}, l), h("b", {}, v)))); }

// Новая версия: только сообщение и команды, сам контейнер себя не обновляет.
const UP_HIDE = "awg31_update_hidden";
function updateBanner() {
  const u = S.data && S.data.update;
  if (!u || !u.available || !/^[0-9.]+$/.test(u.latest)) return null;
  let hidden = ""; try { hidden = localStorage.getItem(UP_HIDE) || ""; } catch (_) { /* хранилище закрыто */ }
  if (hidden === u.latest || S.upHidden === u.latest) return null;
  const ros = ":global AWG31UPGRADE true\n/tool/fetch url=\"https://raw.githubusercontent.com/stepm65/awg31-docker/v" + u.latest + "/routeros/install-container.rsc\" dst-path=install-container.rsc check-certificate=yes-without-crl; /import install-container.rsc\n:global AWG31UPGRADE false";
  const cmd = (label, text) => h("div", {}, h("div", { class: "eb" }, label), h("pre", { class: "code" }, text));
  return h("section", { class: "card up-card", "aria-label": t("upCard") },
    h("div", { class: "heading-row" }, h("div", {}, h("h2", {}, t("upTitle", { v: u.latest })), h("p", { class: "hint" }, t("upNow", { v: u.current }))),
      h("div", { class: "actions" }, h("a", { class: "btn btn-secondary", href: u.url, target: "_blank", rel: "noopener noreferrer" }, t("upNotes")),
        h("button", { class: "icon-btn", type: "button", title: t("upHide"), "aria-label": t("upHide"), onclick: () => { S.upHidden = u.latest; try { localStorage.setItem(UP_HIDE, u.latest); } catch (_) { /* хранилище закрыто */ } renderMain(); } }, icon("x", 16)))),
    h("details", { open: !!S.upOpen, ontoggle: (e) => { S.upOpen = e.target.open; } }, h("summary", {}, t("upHow")), cmd(t("upMikrotik"), ros), cmd(t("upDocker"), "git pull\ndocker compose up -d --build")));
}
function pageOverview() {
  if (!S.mon) loadMonitor(true); // и без профилей: нагрузка и сведения о роутере нужны сразу
  const list = profiles(), c = fleet(list), up = c.live + c.wait;
  const hs = list.reduce((q, p) => Math.max(q, agg(p).hs || 0), 0);
  const sum = summary(list, c);
  announce(t("level_" + sum.level) + ": " + sum.head);
  const sysm = (S.mon && S.mon.host) || {}, rt = sysm.router, net0 = (S.data && S.data.network) || {};
  const upt = (S.mon && S.mon.system && S.mon.system.uptime) || 0;
  return h("div", { class: "stack" },
    heading(t("console"), t("overviewTitle")),
    updateBanner(),
    statusStrip(sum, [[t("statTunnels"), up + t("ofWord") + list.length], [t("primary"), (S.data && S.data.primary) || "—"], ["Kill switch", net0.gateway && net0.kill_switch ? t("netOn") : t("netOff")], [t("statHandshake"), hs ? fmtAgo(hs) : "—"]]),
    !list.length && startPanel(),
    kpiRow(),
    factStrip([rt ? [t("ovModel"), rt.model || "—"] : [t("ovArch"), sysm.goarch || "—"], ["RouterOS", rt ? String(rt.version || "—").split(" ")[0] : t("ovRosOff")], [t("ovAppVer"), sysm.version || "—"], [t("factUptime"), fmtDur(upt)]]),
    list.length ? overviewCards(list) : null);
}
// Пустой контейнер: вместо пустых карточек — мастер настройки.
function startPanel() {
  return panel({ title: t("startTitle"), hint: t("wzLead"), actions: [h("a", { class: "btn btn-secondary", href: "#/new" }, t("wzManual")), h("a", { class: "btn btn-primary", href: "#/start" }, icon("arrow", 16), t("wzOpen"))] });
}

// «Обзор»: трафик, туннели и группы, правила и устройства по соединениям.
function overviewCards(list) {
  if (!S.flows) loadFlows(true);
  if (!S.grp) loadGroups(true);
  const f = S.flows, m = S.mon, outConns = {};
  for (const o of (f && f.outs) || []) outConns[o.id] = o.conns;
  const link = (href, label) => h("a", { class: "card-link", href }, label + " →");
  const groups = (S.grp && S.grp.groups) || [], gst = (n) => ((S.grp && S.grp.status) || []).find((x) => x.name === n);
  const conns = (n) => (f && f.source !== "none" ? String(outConns["out:" + n] || 0) : "—");
  const anySub = list.some((p) => p.subscription && p.subscription.usage);
  const tunRow = (p) => {
    const a = agg(p), u = p.subscription && p.subscription.usage, i = u && subUsageInfo(u);
    return h("tr", {},
      h("td", {}, h("a", { class: "name", href: "#/p/" + encodeURIComponent(p.name) }, icon("server", 18), p.name)),
      h("td", { "data-label": t("colState") }, h("div", { class: "actions" }, pill(p), primaryBadge(p))),
      h("td", { "data-label": t("handshake") }, a.hs ? fmtAgo(a.hs) : t("never")),
      h("td", { class: "num", "data-label": t("colTraffic") }, "↓ " + fmtBytes(a.rx) + "  ↑ " + fmtBytes(a.tx)),
      h("td", { class: "num", "data-label": t("monStatConns") }, conns(p.name)),
      anySub && h("td", { "data-label": t("ovSubs") }, i ? h("a", { class: "lim", href: "#/p/" + encodeURIComponent(p.name) + "/sub", title: i.left }, h("span", { class: i.state === "ok" ? null : "bad" }, i.traffic), i.pct != null && h("span", { class: "sub-bar" }, h("span", { class: "sub-bar-fill w-" + Math.round(i.pct / 5) * 5 })), h("small", {}, i.left)) : "—"),
      h("td", {}, h("div", { class: "row-actions" }, toggleBtn(p, true))));
  };
  const grpRow = (g) => {
    const s2 = gst(g.name);
    return h("tr", {}, h("td", {}, h("a", { class: "name", href: "#/groups" }, icon("merge", 18), g.name)),
      h("td", { "data-label": t("colState") }, h("div", { class: "actions" }, s2 && h("span", { class: "pill " + (s2.active && !s2.error ? "pill-on" : "pill-off") }, s2.error ? t("grpRouteErr") : t("grpActiveOf", { a: s2.active, n: (s2.members || []).length })), s2 && s2.primary && h("span", { class: "pill pill-warn" }, t("primary")))),
      h("td", { class: "muted", colspan: "2" }, t(g.mode === "balance" ? "ovBalance" : "ovOrdered") + ": " + g.members.map((x) => x.name).join(", ")),
      h("td", { class: "num", "data-label": t("monStatConns") }, conns(g.name)), anySub && h("td", {}), h("td", {}));
  };
  const sorted = list.slice().sort((a, b) => (b.primary ? 1 : 0) - (a.primary ? 1 : 0) || (b.up ? 1 : 0) - (a.up ? 1 : 0));
  // правила: самые нагруженные и куда идут
  const ruleOut = {};
  for (const p of (f && f.paths) || []) { const r = ruleOut[p.rule] || (ruleOut[p.rule] = {}); r[p.out] = (r[p.out] || 0) + p.conns; }
  const outLabel = (id) => { const o = ((f && f.outs) || []).find((x) => x.id === id) || {}; return o.kind === "direct" ? [t("monDirect"), "direct"] : o.kind === "drop" ? [t("monDrop"), "drop"] : [o.name === "vpn" ? t("monVpnOut") : (o.name || "—"), "proxy"]; };
  const rules = ((f && f.rules) || []).filter((r) => r.id !== "rule:default").slice(0, 5), devs = ((f && f.devices) || []).slice(0, 5);
  return [
    h("div", { class: "ov-grid" }, h("div", { class: "card" }, m ? ovTraffic(m) : h("div", { class: "loading" }, t("loading"))), ovConnCard()),
    panel({ title: t("ovTunnels"), actions: ovRoute(), cls: "pnl-table" }, h("div", { class: "table-scroll" }, h("table", { class: "ov-tun" },
      h("thead", {}, h("tr", {}, [t("colName"), t("colState"), t("handshake"), t("colTraffic"), t("ovConns"), anySub && t("ovSubs"), ""].filter((x) => x !== false).map((x) => h("th", { scope: "col" }, x)))),
      h("tbody", {}, groups.map(grpRow), sorted.slice(0, 8).map(tunRow)))),
      sorted.length > 8 && h("p", { class: "hint" }, link("#/profiles", t("navAll") + " · " + sorted.length))),
    f && f.source !== "none" && (rules.length > 0 || devs.length > 0) && h("div", { class: "ov-grid ov-half" },
      panel({ title: t("ovRules"), actions: link("#/policy", t("ovAllRules")) }, rules.length ? h("div", { class: "ov-list" }, rules.map((r) => {
        const info = monNodeInfo(r), outs = Object.entries(ruleOut[r.id] || {}).sort((a, b) => b[1] - a[1]), [ol, oc] = outs.length ? outLabel(outs[0][0]) : ["—", ""];
        return h("a", { class: "ov-row ov-rule", href: "#/map", onclick: () => { S.monSel = r.id; } }, info.tile || h("span", { class: "ov-ic" }, info.ico),
          h("span", { class: "ov-name" }, info.label, h("span", { class: "sub mono" }, r.sub || "")), h("span", { class: "rt-hits" }, String(r.conns)), h("span", { class: "ov-dest d-" + oc }, ol));
      })) : h("p", { class: "hint" }, t("ovNoRules"))),
      panel({ title: t("navDevices"), actions: link("#/map", t("tabMap")) }, devs.length ? h("div", { class: "ov-list" }, devs.map((d) => h("a", { class: "ov-row", href: "#/map", onclick: () => { S.monSel = d.id; } },
        h("span", { class: "ov-ic" }, devIcon(d.kind, 15)), h("span", { class: "ov-name" }, d.name, d.sub && d.sub !== d.name && h("span", { class: "sub mono" }, d.sub)),
        h("span", { class: "rt-hits" }, String(d.conns)), f.bytes ? h("span", { class: "ov-chip" }, fmtBytes(d.bytes)) : null))) : h("p", { class: "hint" }, t("monNoFlows")))),
  ];
}

const capFirst = (x) => (x ? x[0].toUpperCase() + x.slice(1) : x);

// «Обзор», трафик: канал (весь, через туннели, один туннель), направление и период.
function ovSeries(pts, ch) {
  if (ch === "all") return pts;
  if (ch === "vpn") return pts.map((p) => ({ t: p.t, down: p.vdown, up: p.vup }));
  return pts.map((p) => { const v = (p.tun && p.tun[ch]) || [0, 0]; return { t: p.t, down: v[0], up: v[1] }; });
}
function ovTraffic(m, full) {
  const names = new Set();
  for (const p of m.traffic || []) for (const k of Object.keys(p.tun || {})) names.add(k);
  for (const p of profiles()) if (p.up) names.add(p.name);
  const ch = S.ovCh === "vpn" || names.has(S.ovCh) ? S.ovCh : "all";
  const pts = ovSeries(m.traffic || [], ch);
  const last = pts[pts.length - 1] || { down: 0, up: 0 }, a2 = profiles().filter((p) => !names.has(ch) || p.name === ch).map(agg), rx = a2.reduce((q, x) => q + x.rx, 0), tx = a2.reduce((q, x) => q + x.tx, 0);
  const peak = pts.length ? Math.max(...pts.map((p) => Math.max(p.down, p.up))) : 0;
  return [
    h("div", { class: "tc-head" }, h("h2", {}, t("tcTitle")),
      h("div", { class: "tc-now" }, h("span", {}, h("i", { class: "legend rx" }), t("tcRx"), h("b", {}, fmtRate(last.down))), h("span", {}, h("i", { class: "legend tx" }), t("tcTx"), h("b", {}, fmtRate(last.up))), full && segWin("mw"))),
    h("div", { class: "tc-ch", role: "group", "aria-label": t("ovChannel") }, [["all", t("ovChAll")], ["vpn", t("ovChVpn")], ...[...names].sort().map((n) => [n, n])].map(([v, l]) => h("button", { type: "button", "aria-pressed": String(v === ch), onclick: () => { S.ovCh = v; renderMain(); } }, l))),
    trafficChart(pts, { compact: !full, vpn: ch === "all" }),
    h("div", { class: "tc-foot" }, [[t("tcGot"), fmtBytes(rx)], [t("tcSent"), fmtBytes(tx)], [t("tcPeak"), fmtRate(peak)]].map(([l, v]) => h("div", {}, h("span", {}, l), h("b", {}, v))))];
}
function ovConnCard() {
  const f = S.flows, bp = (f && f.by_proto) || {}, c = (S.mon && S.mon.counts) || {}, pol = c.policy || {}, ros = c.ros || {}, tot = (bp.tcp || 0) + (bp.udp || 0) || 1;
  const row = (l, v) => h("div", {}, h("span", {}, l), h("b", {}, v));
  return h("div", { class: "card cn" }, h("h2", {}, t("ovConns")),
    h("div", { class: "cn-v" }, f && f.source !== "none" ? String(f.total) : "—"), h("div", { class: "kpi-n" }, f && f.source === "none" ? t("ovConnsNone") : t("cnFrom")),
    h("div", { class: "cn-leg" }, h("span", {}, h("i", { class: "legend tx" }), "TCP ", h("b", {}, String(bp.tcp || 0))), h("span", {}, h("i", { class: "legend rx" }), "UDP ", h("b", {}, String(bp.udp || 0)))),
    h("div", { class: "cn-bar" + (bp.tcp || bp.udp ? "" : " none") }, h("span", { class: "sub-bar-fill w-" + Math.round((100 * (bp.tcp || 0)) / tot / 5) * 5 })),
    h("div", { class: "cn-rows" }, row(t("ovRulesT"), pol.enabled === false ? t("netOff") : String(pol.rules || 0)), row(t("cnRoutes"), String(pol.routes || 0)), row(t("ovLearned"), String(pol.learned || 0)), row(t("ovRos"), ros.mode && ros.mode !== "off" ? String(ros.static + ros.dynamic) : "—")));
}
const MON_WINDOWS = () => [["300", t("ovWin5")], ["900", t("monWin15")], ["1800", t("ovWin30")], ["3600", t("monWin60")]];

// «Обзор»: выбор основного маршрута (туннель или группа) без перехода на другие страницы.
function ovRoute() {
  const net = (S.data && S.data.network) || {};
  if (!net.gateway || !net.lan_iface) return null;
  const ups = profiles().filter((p) => p.up).map((p) => p.name);
  const groups = ((S.grp && S.grp.groups) || []).map((g) => g.name);
  if (!ups.length && !groups.length) return h("span", { class: "hint" }, t("ovRouteNone"));
  const cur = (S.data && S.data.primary) || "";
  const known = groups.includes(cur) || ups.includes(cur);
  const sel = h("select", { id: "ov-route", "data-nodirty": "", disabled: S.busy, onchange: (e) => {
    const v = e.target.value, name = v.slice(2);
    if (v.startsWith("g:")) doGroupPrimary(name); else doPrimary(name);
  } },
  known ? null : h("option", { value: "", selected: true, disabled: true }, cur || "—"),
  groups.length ? h("optgroup", { label: t("navGroups") }, groups.map((n) => h("option", { value: "g:" + n, selected: n === cur }, n))) : null,
  ups.length ? h("optgroup", { label: t("tabProfiles") }, ups.map((n) => h("option", { value: "p:" + n, selected: n === cur }, n))) : null);
  return h("label", { class: "inline-field", title: t("ovRouteHint") }, h("span", {}, t("ovRoute")), sel);
}

const memPct = (p, k) => (p.mem_total ? (100 * p[k]) / p.mem_total : 0);
function loadHead(pts) {
  const p = pts.length ? pts[pts.length - 1] : null;
  return h("div", { class: "tchart-head" },
    h("span", { class: "rate-chip lc" }, t("ovCpu") + " " + (p ? Math.round(p.cpu) + "%" : "—")),
    h("span", { class: "rate-chip lm" }, t("ovMemSys") + " " + (p && p.mem_total ? fmtBytes(p.mem_used) + " / " + fmtBytes(p.mem_total) : "—")),
    h("span", { class: "rate-chip lt" }, t("ovMemCt") + " " + (p && p.ct_mem ? fmtBytes(p.ct_mem) : "—")));
}
function loadChart(pts) {
  const box = h("div", { class: "tchart compact" });
  if (!pts || pts.length < 2) { box.append(h("p", { class: "hint" }, t("monNoData"))); return box; }
  const W = 1000, H = 150, n = pts.length;
  const x = (i) => (i / (n - 1)) * W, y = (v) => H - 4 - (Math.min(100, Math.max(0, v)) / 100) * (H - 14);
  const line = (f) => pts.map((p, i) => (i ? "L" : "M") + x(i).toFixed(1) + " " + y(f(p)).toFixed(1)).join(" ");
  const svg = svgEl("svg", { viewBox: "0 0 " + W + " " + H, preserveAspectRatio: "none", class: "tchart-svg", "aria-hidden": "true" });
  for (const fr of [0.25, 0.5, 0.75]) svg.append(svgEl("line", { x1: 0, x2: W, y1: (H * fr).toFixed(1), y2: (H * fr).toFixed(1), class: "grid" }));
  svg.append(svgEl("path", { d: line((p) => memPct(p, "mem_used")), class: "l-mem" }), svgEl("path", { d: line((p) => memPct(p, "ct_mem")), class: "l-ct" }),
    svgEl("path", { d: line((p) => p.cpu), class: "l-cpu" }));
  const cursor = svgEl("line", { x1: 0, x2: 0, y1: 0, y2: H, class: "cursor", visibility: "hidden" });
  svg.append(cursor);
  const tip = h("div", { class: "tchart-tip", hidden: true });
  const wrap = h("div", { class: "tchart-plot" }, svg, tip, h("span", { class: "tchart-max" }, "100%"));
  wrap.addEventListener("mousemove", (e) => {
    const r = wrap.getBoundingClientRect(), fx = Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)), i = Math.round(fx * (n - 1)), p = pts[i];
    S.monHover = true;
    cursor.setAttribute("x1", x(i)); cursor.setAttribute("x2", x(i)); cursor.setAttribute("visibility", "visible");
    tip.hidden = false;
    tip.replaceChildren(h("b", {}, fmtClock(p.t)), h("span", { class: "lc" }, t("ovCpu") + " " + Math.round(p.cpu) + "%"),
      h("span", { class: "lm" }, t("ovMemSys") + " " + (p.mem_total ? fmtBytes(p.mem_used) : "—")), h("span", { class: "lt" }, t("ovMemCt") + " " + (p.ct_mem ? fmtBytes(p.ct_mem) : "—")));
    const step = Math.round(fx * 20);
    tip.className = "tchart-tip " + (step > 13 ? "r-" + (20 - step) : "l-" + step);
  });
  wrap.addEventListener("mouseleave", () => { S.monHover = false; tip.hidden = true; cursor.setAttribute("visibility", "hidden"); });
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((f) => h("span", {}, fmtClock(pts[Math.round(f * (n - 1))].t)));
  box.append(wrap, h("div", { class: "tchart-x" }, ticks));
  return box;
}
// Подписки (панель 1.3+, Subscription-Userinfo): трафик за период, лимит и срок.
function subUsageInfo(u) {
  const used = (u.upload || 0) + (u.download || 0), now = Date.now() / 1000;
  const state = u.expire && u.expire <= now ? "expired" : u.total && used >= u.total ? "quota" : "ok";
  const date = u.expire ? new Date(u.expire * 1000).toLocaleDateString(lang === "en" ? "en-GB" : "ru-RU") : "";
  const days = u.expire ? Math.floor((u.expire - now) / 86400) : 0;
  return {
    used, state, pct: u.total ? Math.min(100, Math.round((100 * used) / u.total)) : null,
    traffic: u.total ? t("ovSubOf", { used: fmtBytes(used), total: fmtBytes(u.total) }) : t("ovSubUnlim", { used: fmtBytes(used) }),
    left: !u.expire ? t("ovSubForever") : state === "expired" ? t("ovSubExpired") + " · " + date : days < 1 ? t("ovSubToday", { date }) : t("ovSubDays", { d: days, date }),
  };
}
function subUsageBlock(name, u) {
  const i = subUsageInfo(u);
  return h("div", { class: "sub-usage", "data-level": i.state === "ok" ? null : "crit" },
    h("div", { class: "sub-usage-head" }, h("b", {}, name, u.title && u.title !== name ? h("span", { class: "muted" }, " · " + u.title) : null), i.state !== "ok" ? h("span", { class: "pill pill-off" }, t(i.state === "expired" ? "ovSubExpired" : "ovSubQuota")) : null),
    h("div", { class: "sub-usage-row" }, h("span", { class: "sys-l" }, t("ovSubTraffic")), h("span", { class: "sys-v" }, i.traffic)),
    i.pct != null ? h("div", { class: "sub-bar", role: "img", "aria-label": i.pct + "%" }, h("span", { class: "sub-bar-fill w-" + Math.round(i.pct / 5) * 5 })) : null,
    h("div", { class: "sub-usage-row" }, h("span", { class: "sys-l" }, t("ovSubLeft")), h("span", { class: "sys-v" }, i.left)),
    h("div", { class: "sub-usage-note" }, t("ovSubUpDown", { up: fmtBytes(u.upload || 0), down: fmtBytes(u.download || 0) })));
}
function emptyState() {
  return h("div", { class: "empty" }, icon("server", 32), h("strong", {}, t("noProfiles")), h("p", {}, t("noProfilesHint")),
    h("a", { class: "btn btn-primary", href: "#/new" }, icon("plus", 16), t("addProfile")));
}

// Меню строки: «⋯» открывает второстепенные действия. Удаление спрашивает подтверждение.
function rowMenu(p) {
  const net = (S.data && S.data.network) || {};
  const del = h("button", { type: "button", class: "is-danger", disabled: S.busy, onclick: (e) => { e.currentTarget.closest("details").open = false; askDeleteProfile(p); } }, icon("trash", 16), t("delete"));
  const canPrimary = p.up && !p.primary && net.gateway && net.lan_iface;
  return h("details", { class: "row-menu" },
    h("summary", { class: "icon-btn", title: t("moreActions"), "aria-label": t("moreActions") + ": " + p.name }, icon("more", 18)),
    h("div", { class: "row-menu-list" },
      h("a", { href: "#/p/" + encodeURIComponent(p.name) }, icon("settings", 16), t("manage")),
      canPrimary && h("button", { type: "button", disabled: S.busy, onclick: () => doPrimary(p.name) }, icon("star", 16), t("makePrimary")),
      del));
}

function pageProfiles() {
  const list = profiles(), c = fleet(list), flt = S.pfFilter;
  const tests = { all: () => true, live: (p) => liveness(p) === "live", wait: (p) => liveness(p) === "wait", stopped: (p) => !p.up, bad: hasProblem };
  const shown = list.filter(tests[flt] || tests.all);
  const chip = (key, n) => (n || key === "all" || flt === key) && h("button", { class: "filter-chip", type: "button", "aria-pressed": String(flt === key),
    onclick: () => { S.pfFilter = key; renderMain(); announce(t("shownOf", { n: list.filter(tests[key]).length, m: list.length }) + (key === "all" ? "" : " · " + t("flt" + key[0].toUpperCase() + key.slice(1)))); } },
    t("flt" + key[0].toUpperCase() + key.slice(1)), h("b", {}, String(n)));
  const cols = ["colName", "colAddress", "colState", "colTraffic", "colSub", "colActions"];
  if (!list.length) return h("div", {}, sectionHead("profiles"), panel({}, emptyState()));
  return h("div", {}, sectionHead("profiles"),
    panel({ cls: "pnl-table" },
      h("div", { class: "toolbar" }, h("div", { class: "filter-chips", role: "group", "aria-label": t("fltLabel") }, chip("all", c.all), chip("live", c.live), chip("wait", c.wait), chip("stopped", c.stopped), chip("bad", c.bad)),
        h("a", { class: "btn btn-primary", href: "#/new" }, icon("plus", 16), t("addProfile"))),
      !shown.length ? h("div", { class: "empty" }, h("strong", {}, t("noMatch")), h("button", { class: "btn btn-secondary", type: "button", onclick: () => { S.pfFilter = "all"; renderMain(); } }, t("showAll")))
        : h("div", { class: "table-scroll has-menu" }, h("table", {},
          h("thead", {}, h("tr", {}, cols.map((k) => h("th", { scope: "col" }, t(k))))),
          h("tbody", {}, shown.map((p) => {
            const a = agg(p), sub = p.subscription;
            return h("tr", {},
              h("td", {}, h("a", { class: "name", href: "#/p/" + encodeURIComponent(p.name) }, icon("server", 18), p.name)),
              h("td", { "data-label": t("colAddress") }, h("span", { class: "ip-pill" }, addrOf(p))),
              h("td", { "data-label": t("colState") }, h("div", {}, h("div", { class: "actions" }, pill(p), primaryBadge(p)), h("div", { class: "sub" }, t("handshake") + ": " + (a.hs ? fmtAgo(a.hs) : t("never"))))),
              h("td", { class: "num", "data-label": t("colTraffic") }, h("span", {}, "↓ " + fmtBytes(a.rx), h("br"), "↑ " + fmtBytes(a.tx))),
              h("td", { "data-label": t("colSub") }, h("span", {}, sub ? fmtInterval(sub.interval_min) : t("subNone"),
                sub && sub.last_error && h("div", { class: "sub" }, h("span", { class: "pill pill-off" }, t("subLastError"))))),
              h("td", {}, h("div", { class: "row-actions" }, toggleBtn(p, true), rowMenu(p))));
          }))))));
}

function pageProfile(r) {
  const p = profiles().find((x) => x.name === r.name);
  if (!p) return h("div", {}, heading(t("console") + " / " + t("secTunnels"), t("profileMissing")), h("a", { class: "btn btn-secondary", href: "#/profiles" }, t("back")));
  const base = "#/p/" + encodeURIComponent(p.name);
  const sub = (p.summary && [addrOf(p), (p.summary.endpoints || [])[0]].filter((x) => x && x !== "—").join(" · ")) || "";
  return h("div", {},
    heading(t("secTunnels") + " / " + p.name, p.name, sub || t("noConfigYet"), [pill(p), primaryBadge(p), primaryBtn(p), toggleBtn(p),
      dots(t("moreActions"), h("button", { type: "button", class: "is-danger", disabled: S.busy, onclick: (e) => { e.currentTarget.closest("details").open = false; askDeleteProfile(p); } }, icon("trash", 16), t("delete")))]),
    tabBar([[base, t("tabOverview"), r.tab === "overview"], [base + "/config", t("tabConfig"), r.tab === "config"], [base + "/sub", t("tabSub"), r.tab === "sub"]], p.name),
    r.tab === "config" ? tabConfig(p) : r.tab === "sub" ? tabSub(p) : tabOverview(p));
}

function tabOverview(p) {
  const a = agg(p), s = p.summary, sub = p.subscription;
  return h("div", { class: "stack" },
    sub && sub.notice && note("warn", sub.notice), p.error && note("error", p.error),
    factStrip([[t("handshake"), a.hs ? fmtAgo(a.hs) : t("never")], [t("rx"), fmtBytes(a.rx)], [t("tx"), fmtBytes(a.tx)], [t("autostartL"), p.autostart ? t("netOn") : t("netOff")]]),
    panel({ title: t("cfgSummary") }, s ? defs([t("cfgAddresses"), (s.addresses || []).join(", ") || "—"], [t("cfgEndpoints"), (s.endpoints || []).join(", ") || "—"],
      [t("cfgObf"), s.obfuscation ? t("on") : t("off")], [t("cfgPsk"), s.has_psk ? t("present") : t("absent")]) : h("p", { class: "hint" }, t("noConfigYet"))),
    inboundPanel(p),
    a.peers.length ? panel({ title: t("peersT"), cls: "pnl-table" }, h("div", { class: "table-scroll" }, h("table", {},
      h("thead", {}, h("tr", {}, ["peerKey", "peerEndpoint", "peerHandshake", "peerTraffic", "peerAllowed"].map((k) => h("th", { scope: "col" }, t(k))))),
      h("tbody", {}, a.peers.map((x) => h("tr", {},
        h("td", { class: "mono", "data-label": t("peerKey") }, shortKey(x.public_key)), h("td", { class: "mono", "data-label": t("peerEndpoint") }, x.endpoint || "—"),
        h("td", { "data-label": t("peerHandshake") }, x.latest_handshake ? fmtAgo(x.latest_handshake) : t("never")),
        h("td", { class: "num", "data-label": t("peerTraffic") }, "↓ " + fmtBytes(x.rx_bytes) + "  ↑ " + fmtBytes(x.tx_bytes)),
        h("td", { class: "mono", "data-label": t("peerAllowed") }, (x.allowed_ips || []).join(", ") || "—"))))))) : null);
}

// Что открыто тем, кто приходит из туннеля: у каждого клиентского туннеля своё.
function inboundPanel(p) {
  const n = (S.data && S.data.network) || {};
  if (!n.gateway || p.server || !p.summary) return null;
  // Пока запрос идёт, переключатели закрыты: второй щелчок подряд потерялся бы.
  const put = (what, on) => {
    const done = act(() => api("PUT", "/api/profiles/" + encodeURIComponent(p.name) + "/inbound", { allowed: p.inbound, console: p.inbound_console, internet: p.inbound_net, ...what }), t(on ? "netInOn" : "netInOff", { name: p.name }));
    for (const x of document.querySelectorAll("#pf-in,#pf-con,#pf-inet")) x.disabled = true;
    done.then(() => { if (onPage("profile")) renderMain(); });
  };
  const o = { "data-nodirty": "", disabled: n.inbound_locked || S.busy };
  return panel({ title: t("netInTitle"), hint: t("netInLead") },
    p.inbound_error && note("warn", t("sumInFail") + ": " + p.inbound_error), n.inbound_locked && note("info", t("netInLocked")),
    rows(null, row("pf-in", t("netInbound"), t("netInHint"), sw("pf-in", p.inbound, (on) => put(on ? { allowed: true } : { allowed: false, internet: false }, on), o)),
      row("pf-con", t("netCon"), t("netConHint"), sw("pf-con", p.inbound_console, (on) => put({ console: on }, on), o)),
      row("pf-inet", t("netInet"), t("netInetHint"), sw("pf-inet", p.inbound_net, (on) => put({ internet: on }, on), { ...o, disabled: o.disabled || !p.inbound }))));
}

function tabConfig(p) {
  const ta = h("textarea", { id: "cfg", name: "content", spellcheck: "false", autocomplete: "off", placeholder: t("cfgPlaceholder") });
  return h("form", { onsubmit: (e) => {
    e.preventDefault();
    if (!ta.value.trim()) { say("error", t("cfgEmpty")); renderFlash(); return; }
    act(() => api("PUT", "/api/profiles/" + encodeURIComponent(p.name), { content: ta.value }).then((r) => { ta.value = ""; return r; }),
      (r) => (r.restart_required ? t("cfgSavedRestart") : t("cfgSaved")));
  } }, panel({ title: t("cfgTitle"), hint: t("cfgHint") },
    h("div", { class: "field" }, h("label", { for: "cfg" }, ".conf"), ta, h("span", { class: "hint" }, t("cfgHooks"))),
    h("div", { class: "actions form-actions" }, h("button", { class: "btn btn-primary", type: "submit", disabled: S.busy }, icon("check", 16), t("save")))));
}

function intervalSelect(current) {
  const base = [0, 5, 15, 30, 60, 360, 1440];
  const vals = base.includes(current) ? base : [...base, current].sort((a, b) => a - b);
  return h("select", { id: "sub-int", name: "interval" }, vals.map((v) => h("option", { value: String(v), selected: v === current }, v === 0 ? t("subIntervalOff") : fmtInterval(v))));
}

function tabSub(p) {
  const sub = p.subscription;
  const url = h("input", { id: "sub-url", name: "url", type: "url", autocomplete: "off", spellcheck: "false", placeholder: sub && sub.url ? sub.url : t("subUrlNew") });
  const token = h("input", { id: "sub-token", name: "token", type: "password", autocomplete: "off", placeholder: sub && sub.token_set ? t("subTokenSet") : "" });
  const clear = sw("sub-clear", false, () => {});
  const pin = h("input", { id: "sub-pin", name: "pin", type: "text", autocomplete: "off", spellcheck: "false", class: "mono", value: (sub && sub.pin_sha256) || "", placeholder: "sha256//…" });
  const insecure = sw("sub-insecure", !!(sub && sub.insecure_tls), () => {});
  const interval = intervalSelect(sub ? sub.interval_min : 15);
  const save = () => act(() => api("PUT", "/api/subscriptions/" + encodeURIComponent(p.name), {
    url: url.value.trim(), token: token.value.trim(), clear_token: clear.checked, pin_sha256: pin.value.trim(),
    insecure_tls: insecure.checked, interval_min: parseInt(interval.value, 10) || 0 }), t("subSaved"));
  const sync = () => act(() => api("POST", "/api/subscriptions/" + encodeURIComponent(p.name) + "/sync"), (r) => (r.changed ? t("subSynced") : t("subSyncedSame")));
  const u = sub && sub.usage;
  return h("form", { class: "stack", onsubmit: (e) => { e.preventDefault(); save(); } },
    sub && sub.notice && note("warn", sub.notice), sub && sub.last_error && note("error", sub.last_error),
    u && panel({ title: t("ovSubTraffic"), hint: t("ovSubAt", { at: fmtDate(u.at) }) }, subUsageBlock(p.name, u)),
    panel({ title: t("subTitle"), hint: sub ? t("subLast") + ": " + fmtDate(sub.last_sync) : t("subHint"), actions: sub && [h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy, onclick: sync }, icon("restart", 16), t("subSync")),
      dots(t("moreActions"), h("button", { type: "button", class: "is-danger", disabled: S.busy, onclick: () => act(() => api("DELETE", "/api/subscriptions/" + encodeURIComponent(p.name)), t("subRemoved")) }, icon("trash", 16), t("subRemove")))] },
      rows(null, row("sub-url", t("subUrl"), sub ? t("subUrlKeep") : t("subBindShort"), url),
        row("sub-int", t("subInterval"), null, interval)),
      more("sub", t("moreSecurity"), t("subPin") + ", " + t("subToken").toLowerCase(), rows(null,
        row("sub-token", t("subToken"), null, token), sub && sub.token_set && row("sub-clear", t("subClearToken"), null, clear),
        row("sub-pin", t("subPin"), t("subPinHint"), pin), row("sub-insecure", t("subInsecure"), t("subInsecureHint"), insecure)),
      h("p", { class: "info-line" }, icon("lock", 16), h("span", {}, t("subBind")))),
      !sub && h("div", { class: "actions form-actions" }, h("button", { class: "btn btn-primary", type: "submit", disabled: S.busy }, icon("check", 16), t("subSave")))),
    sub && savebar(save, revertPage(() => {})));
}

function pageNew() {
  const name = h("input", { id: "new-name", name: "name", maxlength: "15", autocomplete: "off", spellcheck: "false", class: "mono", placeholder: "awg0",
    value: S.newName, oninput: (e) => { S.newName = e.target.value; } });
  const conf = h("textarea", { id: "new-conf", name: "content", spellcheck: "false", autocomplete: "off", placeholder: t("cfgPlaceholder") });
  const url = h("input", { id: "new-url", name: "url", type: "url", autocomplete: "off", spellcheck: "false", placeholder: t("subUrlNew") });
  const pin = h("input", { id: "new-pin", name: "pin", autocomplete: "off", spellcheck: "false", class: "mono", placeholder: "sha256//…" });
  const submit = (e) => {
    e.preventDefault();
    const n = name.value.trim();
    if (!n) { say("error", t("needName")); renderFlash(); return; }
    const enc = encodeURIComponent(n);
    act(async () => {
      if (S.newMode === "conf") {
        if (!conf.value.trim()) throw new Error(t("cfgEmpty"));
        await api("PUT", "/api/profiles/" + enc, { content: conf.value });
      } else {
        await api("PUT", "/api/subscriptions/" + enc, { url: url.value.trim(), pin_sha256: pin.value.trim(), interval_min: 15 });
        await api("POST", "/api/subscriptions/" + enc + "/sync");
      }
      S.newName = "";
      go("/p/" + enc);
    }, t("created"));
  };
  const mode = (id, ico, label, hint) => h("button", { type: "button", class: "pick", "aria-pressed": String(S.newMode === id), onclick: () => { S.newMode = id; S.dirty = false; renderMain(); } }, icon(ico, 20), h("span", {}, h("b", {}, label), h("small", {}, hint)));
  return h("div", {}, heading(t("console") + " / " + t("secTunnels"), t("newTitle")),
    h("form", { onsubmit: submit }, panel({},
      h("div", { class: "picks", role: "group", "aria-label": t("newSub") }, mode("conf", "file", t("modeConf"), t("modeConfH")), mode("sub", "link", t("modeSub"), t("modeSubH"))),
      rows(null, row("new-name", t("profileName"), t("nameHint"), name),
        S.newMode === "sub" && [row("new-url", t("subUrl"), null, url), row("new-pin", t("subPin"), t("subPinHint"), pin)]),
      S.newMode === "conf" && h("div", { class: "field" }, h("label", { for: "new-conf" }, ".conf"), conf, h("span", { class: "hint" }, t("cfgHooks"))),
      h("div", { class: "actions form-actions" }, h("a", { class: "btn btn-secondary", href: "#/profiles" }, t("rtCancel")), h("button", { class: "btn btn-primary", type: "submit", disabled: S.busy }, icon("plus", 16), t("create"))))));
}

/* Отчёт для разбора собирается в браузере из того, что консоль и так показывает: ключей и паролей в этих
   ответах нет. Поверх этого вырезается всё, что похоже на секрет, а при включённом «Скрыть» — адреса и сайты. */
const REP_KEEP = /(^|\.)(github\.com|githubusercontent\.com|ghcr\.io|opencck\.org|antifilter\.(download|network)|antifilter-download|cloudflare-dns\.com|dns\.google|quad9\.net|adguard-dns\.com|dot\.dns\.yandex\.net)$/;
const REP_FILE = /\.(rsc|dat|cats|cache|conf|json|js|css|go|log|txt|tmp|key|npk|tar|yaml)$/;
function reportClean(text, servers, hide) {
  text = text.replace(/\b\d{5,}:[A-Za-z0-9_-]{20,}/g, "[token]").replace(/sha256(\/\/|:)[A-Za-z0-9+\/=]{20,}/g, "[fingerprint]")
    .replace(/(https?:\/\/)([^\s"'<>\/?#]+)[^\s"'<>]*/g, (_, p, host) => p + host.replace(/^.*@/, "") + "/…")
    .replace(/[A-Za-z0-9+\/]{42,}={0,2}/g, "[key]").replace(/\b[0-9a-f]{32,}\b/gi, "[hex]").replace(/((?:password|token|pass|secret)["']?\s*[=:]\s*)("[^"]*"|\S+)/gi, "$1[hidden]");
  if (!hide) return text;
  const seen = {}, count = {};
  const label = (kind, v) => seen[kind + v] || (seen[kind + v] = t("rep_" + kind) + "-" + (count[kind] = (count[kind] || 0) + 1));
  const isServer = (v) => servers.includes(v.toLowerCase());
  const local = (v) => /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|169\.254\.|f[cd])/i.test(v);
  return text.replace(/(?<![\w.:])(?:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4}(?:%\w+)?(?:\/\d{1,3})?(?![\w:])/gi, (v) => (/^\d{1,2}:\d\d:\d\d$/.test(v) || !/::|(:.*){5}/.test(v) || /^::1?(\/\d+)?$/.test(v) ? v : isServer(v) ? label("server", v) : label(local(v) ? "net" : "addr", v)))
    .replace(/(?<![\w.])(\d{1,3}(?:\.\d{1,3}){3})(\/\d{1,2})?(?![\w.]*\w)/g, (v, ip) => (/^(0\.0\.0\.0|127\.)/.test(ip) ? v : isServer(ip) ? label("server", ip) : label(local(ip) ? "net" : "addr", v)))
    .replace(/(?<![\w.-])(?:[a-zа-я0-9_](?:[a-zа-я0-9_-]*[a-zа-я0-9_])?\.)+[a-zа-я][a-zа-я0-9-]*[a-zа-я0-9](?![\w-])/gi, (v) => { const x = v.toLowerCase(); return REP_KEEP.test(x) || REP_FILE.test(x) ? v : isServer(x) ? label("server", x) : label("site", x); });
}
async function reportText(hide) {
  const get = (u) => api("GET", u).catch((e) => ({ failed: e.message }));
  const [st, pol, ros, mon, log, fo] = await Promise.all(["/api/status", "/api/policy", "/api/router", "/api/monitor?window=300", "/api/log?limit=5000", "/api/failover"].map(get));
  const out = [], sec = (k) => out.push("", "[" + t("repS_" + k) + "]"), line = (...x) => out.push(x.filter((v) => v != null && v !== "" && v !== false).join("    ")), servers = [];
  const host = mon.host || {}, rt = host.router, net = st.network || {}, yes = (v) => t(v ? "netOn" : "netOff"), bad = (x) => x && x.failed && line(t("repFail") + ": " + x.failed);
  line("awg31 " + (st.version || "?") + ", " + (host.goarch || "?") + (rt ? ", RouterOS " + rt.version + ", " + (rt.model || "") : ""), new Date().toISOString());
  line((navigator.userAgent.match(/(Firefox|Edg|Chrome|Version)\/\d+/) || [""])[0], lang);
  sec("net"); bad(st); line(t("netGateway") + ": " + yes(net.gateway), "LAN: " + (net.lan_iface || "—"), "kill switch: " + yes(net.kill_switch), "IPv6: " + yes(net.ipv6), net.error);
  sec("tun");
  for (const p of st.profiles || []) {
    const a = agg(p), h1 = ((fo.tunnels || (fo.status || {}).tunnels || []).find((x) => x.name === p.name)) || {}, eps = (p.summary && p.summary.endpoints) || [];
    for (const e of eps.concat(a.peers.map((x) => x.endpoint || ""))) { const m = /^\[?(.+?)\]?:\d+$/.exec(e); if (m) servers.push(m[1].toLowerCase()); }
    line(p.name, t(p.up ? "repUp" : "repDown"), p.primary && t("primary"), p.server && t("repServer"), eps.join(", "), p.up && (a.hs ? t("peerHandshake") + ": " + fmtAgo(a.hs) : t("repNoHs")), p.ping_ms ? p.ping_ms + " ms" : null, h1.state && h1.state !== "healthy" && h1.state + " " + (h1.reason || ""), p.error, p.inbound_error,
      "in: " + (["inbound", "inbound_console", "inbound_net"].filter((k) => p[k]).map((k) => k.slice(8) || "home").join("+").replace(/_/g, "") || "—"), p.subscription && (p.subscription.last_error || "sub ok"));
  }
  sec("rules"); bad(pol);
  if (pol.settings) {
    const s = pol.settings, x = pol.stats || {};
    line(yes(s.enabled), t("polDefault") + ": " + s.default_action, t("ovRulesT") + ": " + (x.rules || 0), t("cnRoutes") + ": " + (x.routes || 0), t("polLearned") + ": " + (x.learned || 0), "DNS: " + yes(pol.dns), x.last_error);
    out.push(...(s.rules || "").trim().split("\n"));
    line("DNS VPN: " + s.proxy_dns, "DNS direct: " + s.direct_dns);
    for (const k of ["proxy", "direct"]) for (const u of (pol.dns_status || {})[k] || []) line("  " + k, u.server, u.ok ? u.ms + " ms" : u.error || "—");
    for (const g of pol.geo_sources || []) if (g.used || g.error) line(geoName(g.tag), t("geoUsed") + ": " + (g.used || 0), g.busy && "busy", g.error);
  }
  sec("ros"); bad(ros);
  if (ros.settings) { const s = ros.settings, x = ros.status || {}; line(t("rosMode_" + s.mode), "list=" + s.address_list, "limit=" + s.static_limit, "static=" + (x.static || 0), "dynamic=" + (x.dynamic || 0), "dropped=" + (x.dropped || 0), x.fill && "fill=" + x.fill.done + "/" + x.fill.total, "BGP=" + ((x.bgp || {}).state || "—"), x.last_error); }
  sec("log"); bad(log);
  out.push(...(log.entries || []).slice(-300).map((e) => new Date(e.t || e.time || 0).toISOString().slice(5, 19) + " " + (e.level || "") + " " + e.text));
  return reportClean(out.join("\n"), servers, hide) + "\n";
}
function reportPanel() {
  const R = S.rep || (S.rep = { hide: true, text: "", open: false });
  const make = async () => { S.busy = true; try { R.text = await reportText(R.hide); } finally { S.busy = false; } };
  const show = async () => { if (R.open) R.open = false; else { await make(); R.open = true; } renderMain(); };
  const get = async () => { await make(); saveFile("awg31-report-" + stamp() + ".txt", R.text, "text/plain"); say("ok", t("repDone")); renderMain(); };
  return panel({ id: "report", title: t("repTitle"), hint: t("repHint"), actions: [h("button", { class: "btn btn-secondary", type: "button", id: "rep-show", disabled: S.busy, onclick: show }, icon("file", 16), t(R.open ? "repClose" : "repShow")), h("button", { class: "btn btn-primary", type: "button", id: "rep-get", disabled: S.busy, onclick: get }, icon("download", 16), t("repGet"))] },
    rows(null, row("rep-hide", t("repHide"), t("repHideHint"), sw("rep-hide", R.hide, async (on) => { R.hide = on; if (R.open) { await make(); renderMain(); } }, { "data-nodirty": "" }))),
    defs([t("repIn"), t("repInV")], [t("repLog"), t("repLogV")], [t("repNever"), t("repNeverV")]),
    R.open && h("pre", { class: "code rep-text", id: "rep-text", tabindex: "0" }, R.text));
}
function pageMaintenance() {
  const n = (S.data && S.data.network) || {}, u = S.data && S.data.update, hs = (S.mon && S.mon.host) || {}, rt = hs.router;
  const onOff = (v) => (v ? t("netOn") : t("netOff"));
  return h("div", { class: "stack" }, sectionHead("maintenance"),
    updateBanner(),
    panel({ title: t("aboutTitle"), actions: u && h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy || !u.enabled,
      onclick: () => act(() => api("POST", "/api/update/check"), (x) => t("upChecked", { v: x.latest })) }, icon("restart", 16), t("upCheck")) },
      defs([t("version"), "v" + ((S.data && S.data.version) || "—")], u && [t("upLatest"), u.latest ? "v" + u.latest : "—", u.checked_at ? fmtDate(u.checked_at) : null],
        rt && rt.ct_size ? [t("ovCtSize"), fmtBytes(rt.ct_size)] : null, hs.disk_total ? [t("ovDisk"), t("ovDiskFree", { free: fmtBytes(hs.disk_free), total: fmtBytes(hs.disk_total) })] : null),
      u && rows(null, row("up-on", t("upToggle"), u.locked ? t("upLocked") : t("upToggleHint"), sw("up-on", u.enabled, (on) => act(() => api("PUT", "/api/update", { enabled: on }), t("upSaved")), { "data-nodirty": "", disabled: u.locked || S.busy })))),
    panel({ title: t("netTitle"), hint: t("netHint"), actions: h("a", { class: "btn btn-secondary", href: "#/start" }, icon("wrench", 16), t("wzOpen")) }, defs([t("netGateway"), onOff(n.gateway)], [t("netLan"), n.lan_iface || "—"], [t("netKill"), n.error ? t("netKillErr") + ": " + n.error : onOff(n.kill_switch)],
      n.gateway && [t("netInbound"), ((x) => n.inbound_locked ? t(!x.length ? "netInNone" : n.inbound_all ? "netInFree" : "netInAll") : x.join(", ") || t("netInNone"))(profiles().filter((p) => p.inbound && !p.server).map((p) => p.name + (p.inbound_net && !n.inbound_locked ? " " + t("netInetToo") : "")))],
      [t("netIPv6"), onOff(n.ipv6)], [t("netTable"), n.gateway && n.lan_iface ? String(n.table) : "—"])), reportPanel());
}
// Когда: «сегодня в 14:02», «вчера в 21:40», раньше — дата целиком.
function fmtWhen(iso) {
  const d = new Date(iso), day = (x) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime(), n = Math.round((day(d) - day(new Date())) / 864e5);
  if (isNaN(d) || n > 0 || n < -1) return fmtDate(iso);
  return t("dayAt", { day: new Intl.RelativeTimeFormat(lang, { numeric: "auto" }).format(n, "day"), time: fmtClock(d / 1000) });
}
// Строка списка: значок, название, пояснение и действие справа.
const listLine = (ico, title, text, action, cls) => h("li", { class: cls || null }, h("span", { class: "wz-ico" }, icon(ico, 16)), h("div", {}, h("b", {}, title), h("p", { class: "hint" }, text)), action);
async function loadSessions(quiet) {
  try { S.sess = (await api("GET", "/api/sessions")).sessions; } catch (e) { if (!quiet) { say("error", e.message); renderFlash(); } }
  if (onPage("access") && !S.dirty && !S.busy && !interacting()) renderMain();
}
function sessionsPanel() {
  const list = S.sess || [], end = (id, ok) => act(async () => { S.sess = (await api("DELETE", "/api/sessions" + (id ? "/" + id : ""))).sessions; }, ok);
  const name = (x) => (x.current ? t("ssHere") : x.tunnel ? t("ssVia", { name: x.tunnel }) : /Android|iOS|iPadOS/.test(x.agent) ? t("ssMobile") : /Windows|macOS|Linux|ChromeOS/.test(x.agent) ? t("ssPC") : t("ssOther"));
  return panel({ title: t("ssTitle"), hint: t("ssHint"), actions: list.length > 1 && h("button", { class: "btn btn-secondary", id: "ss-others", type: "button", disabled: S.busy, onclick: () => end("", t("ssEndedAll")) }, icon("logout", 16), t("ssOthers")) },
    h("ul", { class: "wz-checks", id: "ss-list" }, list.map((x) => listLine(x.current ? "check" : "info", name(x),
      [x.agent, x.ip, t("ssIn", { at: fmtWhen(x.created) }), !x.current && t("ssSeen", { ago: fmtAgo(new Date(x.seen) / 1000) })].filter(Boolean).join(" · "),
      !x.current && h("button", { class: "btn btn-secondary btn-small", type: "button", disabled: S.busy, "aria-label": t("ssEnd") + ": " + name(x) + ", " + x.ip, onclick: () => end(x.id, t("ssEnded")) }, t("ssEnd"))))));
}
function pageAccess() {
  const cur = h("input", { id: "pw-cur", type: "password", autocomplete: "current-password" });
  const nw = h("input", { id: "pw-new", type: "password", autocomplete: "new-password" });
  const rep = h("input", { id: "pw-rep", type: "password", autocomplete: "new-password" });
  return h("div", { class: "stack" }, sectionHead("access"),
    sessionsPanel(),
    h("form", { onsubmit: (e) => {
      e.preventDefault();
      if (nw.value !== rep.value) { say("error", t("passwordsDiffer")); renderFlash(); return; }
      act(async () => { await api("POST", "/api/auth/password", { current_password: cur.value, new_password: nw.value }); cur.value = nw.value = rep.value = ""; }, t("pwChanged"));
    } }, panel({ title: t("pwTitle") }, rows(null, row("pw-cur", t("pwCurrent"), null, cur), row("pw-new", t("pwNew"), null, nw), row("pw-rep", t("pwRepeat"), null, rep)),
      h("div", { class: "actions form-actions" }, h("button", { class: "btn btn-primary", type: "submit", disabled: S.busy }, icon("key", 16), t("pwChange"))))),
    panel({ title: t("accSession") }, defs([t("aboutUser"), (S.data && S.data.user) || "—"], [t("aboutTls"), location.protocol === "https:" ? t("tlsOk") : t("tlsNo")])));
}
async function loadCopies(quiet) {
  try { S.copies = (await api("GET", "/api/copies")).copies; } catch (e) { if (!quiet) { say("error", e.message); renderFlash(); } }
  if (onPage("backup") && !S.dirty && !S.busy && !interacting()) renderMain();
}
// Настройки сменились целиком: всё загруженное раньше устарело.
function forgetAll() {
  S.bk = S.tr = null; S.pol = S.polEdit = S.dev = S.devEdit = S.grp = S.grpEdit = S.fo = S.foEdit = S.ros = S.rosEdit = S.nt = S.ntEdit = S.bgp = S.bgpEdit = null;
  loadCopies(true); loadPolicy(true);
}
function askCopy(c) {
  const dlg = h("dialog", { class: "rt-dialog del-dialog", "aria-labelledby": "cp-title" });
  dlg.addEventListener("close", () => dlg.remove());
  dlg.append(h("form", { onsubmit: (e) => { e.preventDefault(); dlg.close(); act(async () => { await api("POST", "/api/copies/" + c.id + "/restore"); forgetAll(); }, t("cpDone")); } },
    h("h2", { id: "cp-title" }, t("cpAsk")), h("p", { class: "hint" }, t("cpAskText", { at: fmtWhen(c.at) })),
    h("div", { class: "actions form-actions" }, h("button", { type: "button", class: "btn btn-secondary", autofocus: true, onclick: () => dlg.close() }, t("rtCancel")), h("button", { type: "submit", class: "btn btn-primary" }, icon("restart", 16), t("cpBack")))));
  document.body.append(dlg); dlg.showModal();
}
function copiesPanel() {
  const list = S.copies || [], line = (c) => listLine("clock", t("cp_" + c.kind, { name: c.name || "" }), capFirst(fmtWhen(c.at)) + " · " + t("cpMeta", { r: c.rules, t: c.tunnels }),
    h("button", { class: "btn btn-secondary btn-small", type: "button", disabled: S.busy, "aria-label": t("cpBack") + ": " + t("cp_" + c.kind, { name: c.name || "" }), onclick: () => askCopy(c) }, icon("restart", 16), t("cpBack")));
  return panel({ id: "copies", title: t("cpTitle"), hint: t("cpHint") }, list.length ? h("ul", { class: "wz-checks" }, list.slice(0, 3).map(line)) : h("p", { class: "hint" }, t("cpNone")),
    list.length > 3 && more("copies", t("cpMore", { n: list.length - 3 }), null, h("ul", { class: "wz-checks" }, list.slice(3).map(line))));
}
const trState = () => S.tr || (S.tr = { rules: true, lists: true, devices: false, file: null, name: "", plan: null, tunnels: {}, devs: {} });
function transferPanel() {
  const T = trState(), nd = { "data-nodirty": "" }, n = S.pol ? RULES.blocks(RULES.parse(S.pol.settings.rules)).length : 0;
  const sws = (id, key) => sw(id, T[key], (on) => { T[key] = on; renderMain(); }, nd);
  const get = () => act(async () => {
    const d = await api("POST", "/api/transfer/export", { rules: T.rules, lists: T.lists, devices: T.devices });
    saveFile("awg31-settings-" + stamp().slice(0, 8) + ".json", JSON.stringify(d, null, 1), "application/json");
  }, t("mvSaved"));
  const file = h("input", { type: "file", accept: ".json,application/json", id: "tr-file", hidden: true, ...nd, onchange: (e) => {
    const f = e.target.files[0]; if (!f) return;
    act(async () => {
      let x = null;
      try { x = JSON.parse(await f.text()); } catch (_) { /* не JSON */ }
      if (!x || x.format !== "awg31-settings") throw new Error(t("mvNotFile"));
      T.plan = await api("POST", "/api/transfer/check", { file: x });
      T.file = x; T.name = f.name; T.tunnels = {}; T.devs = {};
      if (!S.dev) S.dev = await api("GET", "/api/devices");
      S.flash = null; window.scrollTo(0, 0);
    });
    e.target.value = "";
  } });
  return panel({ id: "transfer", title: t("mvTitle"), hint: t("mvHint") },
    rows(null, row("tr-rules", t("mvRules"), t("mvRulesHint", { n }), sws("tr-rules", "rules")), row("tr-lists", t("mvLists"), t("mvListsHint"), sws("tr-lists", "lists")), row("tr-devs", t("mvDevs"), t("mvDevsHint"), sws("tr-devs", "devices"))),
    h("div", { class: "actions form-actions" }, file, h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy, onclick: () => file.click() }, icon("upload", 16), t("mvLoad")),
      h("button", { class: "btn btn-primary", id: "tr-get", type: "button", disabled: S.busy || !(T.rules || T.lists || T.devices), onclick: get }, icon("download", 16), t("mvGet"))));
}
// Что изменит файл с другого роутера: до «Применить» ничего не меняется.
function transferView(T) {
  const p = T.plan, r = p.rules, l = p.lists, provs = (S.pol && S.pol.dns_providers) || [];
  const servers = (str) => dnsList(str).map((x) => { const q = provs.find((v) => [v.doh, v.dot, v.plain, v.plain + ":53"].includes(x)); return q ? dnsName(q) : dnsHost(x) || x; }).join(", ") || "—";
  const pick = (id, label, opts, set) => h("div", { class: "row-c" }, h("select", { id, "aria-label": label, "data-nodirty": "", onchange: (e) => set(e.target.value) }, opts));
  const opt = (cur) => (v, text) => h("option", { value: v, selected: (cur || "") === v }, text);
  const tunnels = profiles().filter((x) => !x.server).map((x) => x.name).concat(((S.grp && S.grp.groups) || []).map((x) => x.name));
  const cancel = () => { S.tr = null; renderMain(); };
  const apply = () => act(async () => { await api("POST", "/api/transfer/apply", { file: T.file, tunnels: T.tunnels, devices: T.devs }); forgetAll(); window.scrollTo(0, 0); }, t("mvDone"));
  return h("div", { class: "stack" }, sectionHead("backup"),
    panel({ id: "tr-plan", title: t("mvFrom"), hint: t("mvFile", { name: T.name, at: fmtWhen(p.created) }) }, h("ul", { class: "wz-checks" },
      r && listLine("check", t("mvRules"), [r.now ? t("mvRulesNew", { n: r.new, m: r.now }) : t("mvRulesFirst", { n: r.new }), t("mvRest", { to: t("mvRest_" + r.default_new) }), !r.enabled_new && t("mvOff")].filter(Boolean).join(" ")),
      l && listLine("check", t("mvLists"), [t("mvDns", { a: servers(l.proxy_dns), b: servers(l.direct_dns) }), l.extra.length > 0 && t("mvExtra", { l: l.extra.join(", ") }), l.bgp.length > 0 && t("mvBgp", { l: l.bgp.join(", ") })].filter(Boolean).join(" ")),
      p.devices && listLine("check", t("mvDevs"), t("mvDevsNew", { n: p.devices.added, m: p.devices.new })),
      p.tunnels.map((x) => { const o = opt(T.tunnels[x.id]); return listLine("alert", t("mvTun", { name: x.name }), t("mvTunText", { n: x.rules }), pick("tr-t-" + x.id, t("mvTun", { name: x.name }), [o("", t("rtDestProxy")), tunnels.map((n) => o(n, n))], (v) => { T.tunnels[x.id] = v; }), "is-warn"); }),
      p.missing_devices.map((x) => { const o = opt(T.devs[x.id]); return listLine("alert", t("mvDev", { name: x.name }), t("mvDevText", { n: x.rules }), pick("tr-d-" + x.id, t("mvDev", { name: x.name }), [o("", t("mvDevOff")), ((S.dev && S.dev.devices) || []).map((d) => o(d.id, d.name))], (v) => { T.devs[x.id] = v; }), "is-warn"); }),
      p.missing_sources.map((x) => listLine("alert", t("mvSrc", { name: x.name }), t("mvSrcText", { n: x.rules }), null, "is-warn")),
      l && l.need_password.map((x) => listLine("alert", t("mvPass", { name: x }), t("mvPassText"), null, "is-warn")))),
    note("info", t("mvNote")),
    h("div", { class: "actions form-actions" }, h("button", { class: "btn btn-secondary", type: "button", onclick: cancel }, t("rtCancel")), h("button", { class: "btn btn-primary", id: "tr-apply", type: "button", disabled: S.busy, onclick: apply }, icon("check", 16), t("mvApply"))));
}
function pageBackup() {
  if (trState().plan) return transferView(S.tr);
  const B = S.bk || (S.bk = { p1: "", p2: "", me: "", rp: "", rme: "", file: null, info: null }), nd = { "data-nodirty": "" };
  const pw = (id, key, auto) => h("input", { type: "password", id, value: B[key], autocomplete: auto || "new-password", ...nd, oninput: (e) => { B[key] = e.target.value; } });
  const save = () => act(async () => {
    if (B.p1.length < 10) throw new Error(t("bkShort"));
    if (B.p1 !== B.p2) throw new Error(t("passwordsDiffer"));
    const data = await api("POST", "/api/backup", { password: B.me, backup_password: B.p1 });
    saveFile("awg31-backup-" + stamp() + ".json", JSON.stringify(data, null, 1), "application/json");
    B.p1 = B.p2 = B.me = "";
  }, t("toolBackupDone"));
  const file = h("input", { type: "file", accept: ".json,application/json", id: "bk-file", hidden: true, ...nd, onchange: async (e) => {
    const f = e.target.files[0]; if (!f) return;
    B.file = f.name; B.info = null;
    try { const b = JSON.parse(await f.text()); if (b.format === "awg31-backup") B.info = b; } catch (_) { /* не JSON: скажем ниже */ }
    if (!B.info) { B.file = null; say("error", t("toolNotBackup")); }
    renderMain();
  } });
  const restore = () => act(async () => {
    const r = await api("POST", "/api/backup/restore", { password: B.rme, backup_password: B.rp, backup: B.info });
    forgetAll();
    return r;
  }, t("toolRestored"));
  const i = B.info;
  return h("div", { class: "stack" }, sectionHead("backup"), copiesPanel(),
    h("form", { ...nd, onsubmit: (e) => { e.preventDefault(); save(); } }, panel({ title: t("bkMake"), hint: t("toolBackupWarn") },
      rows(null, row("bk-p1", t("bkPass"), t("bkPassHint"), pw("bk-p1", "p1")), row("bk-p2", t("bkPass2"), null, pw("bk-p2", "p2")), row("bk-me", t("bkMe"), t("bkMeHint"), pw("bk-me", "me", "current-password"))),
      h("div", { class: "actions form-actions" }, h("button", { class: "btn btn-primary", type: "submit", disabled: S.busy }, icon("download", 16), t("toolBackupGet"))))),
    h("form", { ...nd, onsubmit: (e) => { e.preventDefault(); restore(); } }, panel({ title: t("toolRestoreTitle"), hint: t("toolRestoreSub") },
      rows(null, row(null, t("toolRestoreFile"), i ? t(i.encrypted ? "bkSealed" : "bkOpen", { at: fmtDate(i.created), v: i.version }) : t("bkAny"),
        h("div", { class: "actions" }, B.file && h("span", { class: "mono bk-name" }, B.file), file, h("button", { class: "btn btn-secondary btn-small", type: "button", onclick: () => file.click() }, icon("upload", 16), t(B.file ? "bkOther" : "wzFile")))),
        i && i.encrypted && row("bk-rp", t("bkPass"), null, pw("bk-rp", "rp", "off")), i && row("bk-rme", t("bkMe"), null, pw("bk-rme", "rme", "current-password"))),
      h("div", { class: "actions form-actions" }, h("button", { class: "btn btn-danger", type: "submit", disabled: !i || S.busy }, icon("restart", 16), t("toolRestore"))))), transferPanel());
}
const stamp = () => new Date().toISOString().slice(0, 16).replace(/[-:]/g, "").replace("T", "-");
function saveFile(name, text, type) {
  const url = URL.createObjectURL(new Blob([text], { type })), a = h("a", { href: url, download: name });
  document.body.append(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60000);
}

/* ---------- резервирование (Multi-Tunnel + failover) ---------- */
async function loadFailover(quiet) {
  try {
    S.fo = await api("GET", "/api/failover");
    if (!keepDraft(S.foEdit)) S.foEdit = { settings: { ...S.fo.settings }, order: [...(S.fo.order || [])] };
  } catch (e) {
    if (!quiet) { say("error", e.message); renderFlash(); }
  }
  if (onPage("failover") && !S.dirty && !S.busy && !interacting()) renderMain();
}

function foStatePill(hh) {
  const cls = { healthy: "pill-on", unhealthy: "pill-off", failing: "pill-warn", cooldown: "pill-warn", starting: "pill-idle", down: "pill-idle", excluded: "pill-idle" }[hh.state] || "pill-idle";
  return h("span", { class: "pill " + cls }, t("foState_" + hh.state));
}

function pageFailover() {
  if (!S.fo || !S.foEdit) { loadFailover(); return loadingPage("failover"); }
  const fo = S.fo, ed = S.foEdit, st = ed.settings;
  const markDirty = () => { S.dirty = true; };
  const num = (id, key, min, max) => h("input", { id, type: "number", min: String(min), max: String(max), value: String(st[key]),
    oninput: (e) => { st[key] = parseInt(e.target.value, 10) || 0; markDirty(); } });
  const sel = (id, key, opts) => h("select", { id, onchange: (e) => { st[key] = e.target.value; markDirty(); renderMain(); } },
    opts.map((o) => h("option", { value: o, selected: st[key] === o }, t("fo_" + key + "_" + o))));
  const health = {};
  for (const x of fo.tunnels || []) health[x.name] = x;
  const all = profiles().map((p) => p.name);
  const excluded = all.filter((n) => !ed.order.includes(n));
  const move = (i, d) => { const o = ed.order; [o[i], o[i + d]] = [o[i + d], o[i]]; S.dirty = true; renderMain(); };
  const reset = () => { S.foEdit = { settings: { ...S.fo.settings }, order: [...(S.fo.order || [])] }; };
  const save = () => act(async () => { S.fo = await api("PUT", "/api/failover", { settings: st, priority: ed.order }); reset(); }, t("foSaved"));
  const check = () => act(async () => { S.fo = await api("POST", "/api/failover/check"); reset(); }, t("foChecked"));
  const line = (name, i) => {
    const hh = health[name] || { name, state: "down", handshake_age: -1 };
    const p = profiles().find((x) => x.name === name) || { name };
    return h("tr", {},
      h("td", { class: "num" }, i >= 0 ? String(i + 1) : "—"),
      h("td", {}, h("div", { class: "actions" }, h("a", { class: "name", href: "#/p/" + encodeURIComponent(name) }, icon("server", 18), name), primaryBadge(p))),
      h("td", { "data-label": t("colState") }, h("div", {}, foStatePill(hh), hh.reason && h("div", { class: "sub" }, foReason(hh.reason)), hh.cooldown_left > 0 && h("div", { class: "sub" }, t("foCooldownLeft", { n: hh.cooldown_left })))),
      h("td", { "data-label": t("foColCheck") }, h("div", {}, hh.handshake_age >= 0 ? fmtAgo(Math.floor(Date.now() / 1000) - hh.handshake_age) : "—",
        hh.probe_ok != null && h("div", { class: "sub" }, hh.probe_ok ? t("foProbeOk", { ms: hh.probe_ms, via: hh.probe_via || "" }) : t("foProbeFail")))),
      h("td", {}, h("div", { class: "row-actions" },
        i >= 0 && h("button", { class: "icon-btn", type: "button", title: t("foUp"), "aria-label": t("foUp"), disabled: i === 0, onclick: () => move(i, -1) }, icon("arrowUp", 16)),
        i >= 0 && h("button", { class: "icon-btn", type: "button", title: t("foDown"), "aria-label": t("foDown"), disabled: i === ed.order.length - 1, onclick: () => move(i, 1) }, icon("arrowDown", 16)),
        i >= 0 ? h("button", { class: "btn btn-secondary btn-small", type: "button", onclick: () => { ed.order.splice(i, 1); S.dirty = true; renderMain(); } }, t("foExclude"))
          : h("button", { class: "btn btn-secondary btn-small", type: "button", onclick: () => { ed.order.push(name); S.dirty = true; renderMain(); } }, icon("plus", 16), t("foInclude")),
        p.up && primaryBtn(p, true))));
  };
  const last = fo.last_check && new Date(fo.last_check).getFullYear() > 2000 ? fmtAgo(Math.floor(new Date(fo.last_check).getTime() / 1000)) : "—";
  return h("div", { class: "stack" }, sectionHead("failover"),
    !fo.gateway && note("warn", t("foNoGateway")), fo.note && note("warn", t("foNoteGroup", { name: fo.primary })),
    factStrip([[t("primary"), fo.primary || "—"], [t("foSwitches"), String(fo.switches || 0)], [t("foLastCheck"), last], [t("foInterval1"), t("foEvery", { n: fo.settings.interval_sec })]]),
    fo.last_switch_reason && note("info", foReason(fo.last_switch_reason)),
    !all.length ? panel({}, emptyState()) : panel({ title: t("foPriority"), hint: t("foPrioritySub"), cls: "pnl-table", actions: h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy, onclick: check }, icon("activity", 16), t("foCheckNow")) },
      h("div", { class: "table-scroll" }, h("table", {},
        h("thead", {}, h("tr", {}, ["foColRank", "colName", "colState", "foColCheck", "colActions"].map((k) => h("th", { scope: "col" }, t(k))))),
        h("tbody", {}, ed.order.map((n, i) => line(n, i)), excluded.map((n) => line(n, -1)))))),
    h("form", { onsubmit: (e) => { e.preventDefault(); save(); } }, panel({ title: t("foSettings") },
      rows(null, row("fo-mode", t("foMode"), t("foModeNote_" + st.mode), sel("fo-mode", "mode", ["off", "standby", "switch"])),
        row("fo-trigger", t("foTrigger"), null, sel("fo-trigger", "trigger", ["hybrid", "handshake", "probe"])),
        st.trigger !== "handshake" && row("fo-probe", t("foProbe"), t("foProbeHint"), h("input", { id: "fo-probe", type: "text", class: "mono", value: st.probe_target, spellcheck: "false", oninput: (e) => { st.probe_target = e.target.value.trim(); markDirty(); } })),
        row("fo-fb", t("foFailback"), t("foFailbackHint"), sw("fo-fb", st.failback, (on) => { st.failback = on; markDirty(); }))),
      more("fo", t("moreTuning"), t("foTuneSum", { a: st.interval_sec, b: st.threshold, c: st.cooldown_sec }), rows(null,
        row("fo-int", t("foInterval"), null, num("fo-int", "interval_sec", 5, 3600)), row("fo-thr", t("foThreshold"), null, num("fo-thr", "threshold", 1, 20)),
        row("fo-cd", t("foCooldown"), null, num("fo-cd", "cooldown_sec", 0, 86400)), row("fo-hs", t("foHsMax"), null, num("fo-hs", "handshake_max_age", 130, 3600)),
        row("fo-grace", t("foGrace"), null, num("fo-grace", "grace_sec", 5, 600)))))),
    savebar(save, revertPage(reset)));
}

/* ---------- группы туннелей ---------- */
const cloneGroups = (gs) => (gs || []).map((g) => ({ name: g.name, mode: g.mode, affinity: g.affinity || "", members: (g.members || []).map((m) => ({ name: m.name, weight: m.weight || 1 })) }));

async function loadGroups(quiet) {
  try {
    S.grp = await api("GET", "/api/groups");
    if (!keepDraft(S.grpEdit)) S.grpEdit = { groups: cloneGroups(S.grp.groups) };
  } catch (e) {
    if (!quiet) { say("error", e.message); renderFlash(); }
  }
  if (onPage("groups") && !S.dirty && !S.busy && !interacting()) renderMain();
}

const doGroupPrimary = (name) => act(async () => {
  await api("POST", "/api/groups/" + encodeURIComponent(name) + "/primary");
  S.grp = await api("GET", "/api/groups");
  S.grpEdit = { groups: cloneGroups(S.grp.groups) };
}, t("primaryDone", { name }));

function pageGroups() {
  if (!S.grp || !S.grpEdit) { loadGroups(); return loadingPage("groups"); }
  const v = S.grp, groups = S.grpEdit.groups, health = v.health || {};
  const dirty = () => { S.dirty = true; };
  const statusOf = (name) => (v.status || []).find((x) => x.name === name);
  const taken = (n) => groups.some((g) => g.name === n) || profiles().some((p) => p.name === n);
  const addGroup = () => {
    let i = 1;
    while (taken("group" + i)) i++;
    groups.push({ name: "group" + i, mode: "balance", members: [] });
    dirty(); renderMain();
  };
  const save = () => act(async () => {
    const body = groups.map((g) => ({ name: g.name.trim(), mode: g.mode, affinity: g.mode === "balance" ? (g.affinity || "") : "", members: g.members.map((m) => ({ name: m.name, weight: m.weight || 1 })) }));
    const r = await api("PUT", "/api/groups", { groups: body });
    S.grp = r.view;
    S.grpEdit = { groups: cloneGroups(S.grp.groups) };
    return r.warnings || [];
  }, (bad) => (bad.length ? { kind: "warn", text: t("grpSavedWarn") + ": " + bad.join("; ") } : t("grpSaved")));
  const balanced = (v.groups || []).filter((g) => g.mode === "balance" && (g.members || []).length > 1);
  const wantClient = balanced.some((g) => g.affinity === "client");
  // нужный хеш: по портам (политика 1) или по клиенту (политика 3, на старом ядре — 0)
  const needHash = balanced.length > 0 && (wantClient ? !["0", "3"].includes(v.hash_policy) : v.hash_policy !== "1");
  const hashLabel = v.hash_mode === "client" ? t("grpHashClient") : v.hash_mode === "client-pair" ? t("grpHashClientPair")
    : v.hash_policy === "1" ? t("grpHashPorts") : v.hash_policy === "3" && v.hash_fields === "1" ? t("grpHashClient") : v.hash_policy ? t("grpHashAddr") : t("grpHashUnknown");

  const memberState = (ms, hh) => {
    if (!ms) return h("span", { class: "pill pill-idle" }, t("grpNotSaved"));
    if (!ms.up) return h("span", { class: "pill pill-idle" }, t("foState_down"));
    return hh ? h("span", {}, foStatePill(hh), hh.reason && h("div", { class: "sub" }, foReason(hh.reason))) : h("span", { class: "pill pill-idle" }, t("foState_starting"));
  };

  const groupCard = (g, gi) => {
    const st = statusOf(g.name);
    const free = (v.profiles || []).filter((n) => !g.members.some((m) => m.name === n));
    const move = (i, d) => { const o = g.members; [o[i], o[i + d]] = [o[i + d], o[i]]; dirty(); renderMain(); };
    const bal = g.mode === "balance";
    const addMember = () => {
      const el = document.getElementById("grp-add-" + gi);
      if (!el || !el.value) return;
      g.members.push({ name: el.value, weight: 1 });
      dirty(); renderMain();
    };
    const line = (m, i) => {
      const ms = st && (st.members || []).find((x) => x.name === m.name);
      return h("tr", {},
        !bal && h("td", { class: "mono" }, String(i + 1)),
        h("td", {}, h("a", { class: "name", href: "#/p/" + encodeURIComponent(m.name) }, icon("server", 18), m.name)),
        bal && h("td", {}, h("input", { type: "number", min: "1", max: "100", class: "mono cell-input", "aria-label": t("grpColWeight") + " " + m.name, value: String(m.weight),
          oninput: (e) => { m.weight = parseInt(e.target.value, 10) || 1; dirty(); } })),
        h("td", { "data-label": t("colState") }, h("div", { class: "actions" }, memberState(ms, health[m.name]), ms && ms.active && h("span", { class: "sub" }, t("grpInRoute")))),
        h("td", {}, h("div", { class: "row-actions" },
          !bal && h("button", { class: "icon-btn", type: "button", title: t("foUp"), "aria-label": t("foUp"), disabled: i === 0, onclick: () => move(i, -1) }, icon("arrowUp", 16)),
          !bal && h("button", { class: "icon-btn", type: "button", title: t("foDown"), "aria-label": t("foDown"), disabled: i === g.members.length - 1, onclick: () => move(i, 1) }, icon("arrowDown", 16)),
          h("button", { class: "btn btn-secondary btn-small", type: "button", onclick: () => { g.members.splice(i, 1); dirty(); renderMain(); } }, t("grpRemove")))));
    };
    const cols = [!bal && "foColRank", "grpColMember", bal && "grpColWeight", "colState", "colActions"].filter(Boolean);
    const grpPill = st && h("span", { class: "pill " + (st.active && !st.error ? "pill-on" : "pill-off") }, st.error ? t("grpRouteErr") : t("grpActiveOf", { a: st.active, n: (st.members || []).length }));
    return h("section", { class: "card pnl", "data-group": g.name },
      h("div", { class: "pnl-head" }, h("div", { class: "pnl-t" }, h("h2", {}, g.name || "—"), h("div", { class: "actions" }, grpPill, st && st.primary && h("span", { class: "pill pill-warn", title: t("primaryHint") }, t("primary")))),
        h("div", { class: "actions" },
          st && !st.primary && v.gateway && h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy || S.dirty, onclick: () => doGroupPrimary(g.name) }, icon("star", 16), t("grpMakePrimary")),
          dots(t("moreActions"), h("button", { type: "button", class: "is-danger", disabled: S.busy, onclick: () => askDelete("group", st ? g.name : "", g.name || "—", () => { const k = groups.indexOf(g); if (k >= 0) groups.splice(k, 1); dirty(); renderMain(); }, { always: true, later: true }) }, icon("trash", 16), t("grpDeleteGroup"))))),
      rows(null,
        row("grp-name-" + gi, t("grpName"), t("grpNameHint", { name: g.name || "vps" }), h("input", { id: "grp-name-" + gi, type: "text", class: "mono", value: g.name, maxlength: "32", spellcheck: "false", autocomplete: "off", oninput: (e) => { g.name = e.target.value; dirty(); } })),
        row("grp-mode-" + gi, t("grpMode"), t("grpModeNote_" + g.mode), h("select", { id: "grp-mode-" + gi, onchange: (e) => { g.mode = e.target.value; dirty(); renderMain(); } },
          ["balance", "ordered"].map((o) => h("option", { value: o, selected: g.mode === o }, t("grp_mode_" + o))))),
        bal && row("grp-aff-" + gi, t("grpAffinity"), t("grpAffinityNote_" + (g.affinity || "")), h("select", { id: "grp-aff-" + gi, onchange: (e) => { g.affinity = e.target.value; dirty(); renderMain(); } },
          ["", "client"].map((o) => h("option", { value: o, selected: (g.affinity || "") === o }, t("grpAffinity_" + o)))))),
      h("div", { class: "sub-head" }, h("h3", {}, t("grpMembers")), free.length ? h("div", { class: "actions" },
        h("select", { id: "grp-add-" + gi, class: "cell-input", "data-nodirty": "", "aria-label": t("grpAddMember") }, free.map((n) => h("option", { value: n }, n))),
        h("button", { class: "btn btn-secondary", type: "button", onclick: addMember }, icon("plus", 16), t("grpAddBtn"))) : h("span", { class: "hint" }, t("grpNoFree"))),
      g.members.length ? h("div", { class: "table-scroll" }, h("table", {},
        h("thead", {}, h("tr", {}, cols.map((k) => h("th", { scope: "col" }, t(k))))),
        h("tbody", {}, g.members.map(line)))) : h("p", { class: "hint" }, t("grpNoMembers")),
      st && st.error && note("error", t("grpRouteErr") + ": " + st.error),
      st && st.members && st.members.length > 0 && st.active === 0 && h("p", { class: "info-line" }, icon("alert", 16), h("span", {}, t("grpEmpty"))),
      st && st.route && h("p", { class: "hint mono" }, st.route + " · " + t("grpTable", { n: st.table })));
  };

  const reset = () => { S.grpEdit = { groups: cloneGroups(S.grp.groups) }; };
  return h("div", { class: "stack" }, sectionHead("groups"),
    !v.gateway && note("warn", t("grpNoGateway")),
    needHash && note("warn", t("grpHashWarn", { v: v.hash_policy || "?" })),
    v.ipv6_mode === "fallback" && note("warn", t("grpV6Fallback")),
    groups.length === 0 ? panel({}, h("div", { class: "empty" }, icon("merge", 32), h("strong", {}, t("grpNone")), h("p", {}, t("grpNoneHint")),
      h("button", { class: "btn btn-primary", type: "button", onclick: addGroup }, icon("plus", 16), t("grpAdd"))))
      : [h("div", { class: "toolbar bare" }, h("p", { class: "hint" }, t("grpSub") + " " + t("grpHashNow", { v: hashLabel }) + (v.hash_mode === "client-pair" ? " " + t("grpHashPairNote") : "")),
        h("button", { class: "btn btn-primary", type: "button", disabled: S.busy, onclick: addGroup }, icon("plus", 16), t("grpAdd"))),
      h("form", { class: "stack", onsubmit: (e) => { e.preventDefault(); save(); } }, groups.map(groupCard))],
    savebar(save, revertPage(reset)));
}

/* ---------- маршрутизация по правилам и DNS ---------- */
// Редактор правил: блоки-сервисы поверх того же текста правил. Модель текст <-> блоки лежит в
// static/rules.js, каталог и значки — в static/services.js (Simple Icons, CC0). Хранилище одно: текст.
const RULES = window.AWG_RULES, SVC = window.AWG_SERVICES, GT = window.AWG_TOPICS;
// Встроенные источники списков. Они независимы: источник записан в самом условии
// (geosite:runetfreedom:ru-blocked). Тег без имени относится к источнику по умолчанию.
const GEO_SRC = {
  iplist: { name: "IPList", url: "https://iplist.opencck.org", tags: "geosite:iplist:youtube.com", files: ["https://iplist.opencck.org/?format=geosite&data=domains", "https://iplist.opencck.org/?format=geoip&data=cidr4"] },
  loyalsoldier: { name: "Loyalsoldier", url: "https://github.com/Loyalsoldier/v2ray-rules-dat", tags: "geosite:loyalsoldier:youtube",
    files: ["https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat", "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat"] },
  runetfreedom: { name: "runetfreedom", url: "https://github.com/runetfreedom/russia-v2ray-rules-dat", tags: "geosite:runetfreedom:ru-blocked",
    files: ["https://raw.githubusercontent.com/runetfreedom/russia-v2ray-rules-dat/release/geosite.dat", "https://raw.githubusercontent.com/runetfreedom/russia-v2ray-rules-dat/release/geoip.dat"] },
};
const geoSettings = () => S.polEdit || (S.pol && S.pol.settings) || {};
// Источник тегов без имени: "" — свои ссылки.
const geoDefault = () => Object.keys(GEO_SRC).find((k) => geoSettings().geosite_url === GEO_SRC[k].files[0]) || "";
// Разбирает значение условия: "runetfreedom:ru-blocked" или "ru-blocked".
function geoTag(v) {
  const i = v.indexOf(":"), src = i > 0 ? v.slice(0, i) : "";
  if (src && (src === "bgp" || GEO_SRC[src] || (geoSettings().geo_extra || []).some((x) => x.tag === src))) return { src, tag: v.slice(i + 1) };
  return { src: geoDefault(), tag: v };
}
// Условие "geosite:тег" для источника src. Имя встроенного источника пишется всегда: тогда смена
// источника по умолчанию правила не задевает. У своих ссылок имени нет.
const geoCond = (cond, src) => { const i = cond.indexOf(":"); return !src ? cond : cond.slice(0, i + 1) + src + ":" + cond.slice(i + 1); };
const geoName = (src) => (src === "bgp" ? "BGP" : GEO_SRC[src] ? GEO_SRC[src].name : src || t("geoCustom"));
// У IPList теги называются иначе: это имя портала (telegram.org) или группы (messengers), а не
// «telegram» как у Loyalsoldier. Для IPList каталог подставляет его имена. Сервисов,
// которых в IPList нет (Google, Apple, Steam и др.), здесь нет, для них остаются обычные теги.
const SVC_IPLIST = {
  youtube: ["geosite:youtube.com", "geoip:youtube.com"],
  telegram: ["geosite:telegram.org", "geoip:telegram.org"],
  openai: ["geosite:chatgpt.com", "geoip:chatgpt.com"],
  anthropic: ["geosite:claude.ai", "geoip:claude.ai"],
  netflix: ["geosite:netflix.com", "geoip:netflix.com"],
  instagram: ["geosite:instagram.com", "geoip:instagram.com"],
  facebook: ["geosite:facebook.com", "geoip:facebook.com"],
  twitter: ["geosite:x.com", "geoip:x.com"],
  tiktok: ["geosite:tiktok.com", "geoip:tiktok.com"],
  spotify: ["geosite:spotify.com", "geoip:spotify.com"],
  discord: ["geosite:discord", "geoip:discord"],
  whatsapp: ["geosite:whatsapp.com", "geoip:whatsapp.com"],
  signal: ["geosite:signal.org", "geoip:signal.org"],
  linkedin: ["geosite:linkedin.com", "geoip:linkedin.com"],
};
// Условия записи каталога для источника src.
const svcConds = (s, src) => ((src === "iplist" && SVC_IPLIST[s.id]) || s.conds).map((c) => geoCond(c, src));
// Источник — список сайтов по темам (IPList или своя ссылка того же вида).
const iplistLike = (src) => src === "iplist" || (src === "" && /[?&]format=geosite\b/.test(geoSettings().geosite_url || ""));
// Смена источника по умолчанию: теги без имени получают имя прежнего источника и продолжают работать.
function nameTags(src) {
  if (!S.rt || !S.rt.model) return 0;
  let n = 0;
  RULES.blocks(S.rt.model).forEach((b) => b.lines.forEach((l) => {
    if ((l.kind !== "geosite" && l.kind !== "geoip") || l.value.includes(":")) return;
    l.value = src + ":" + l.value; l.raw = null; n++;
  }));
  if (n) S.polEdit.rules = RULES.serialize(S.rt.model);
  return n;
}
const iconUrl = (tag) => "/api/geo/icon?site=" + encodeURIComponent(tag);
// Значок сайта IPList отдаёт контейнер; его просят только для тегов, похожих на имя сайта.
const isSiteTag = (v) => /^[a-z0-9][a-z0-9-]*(\.[a-z0-9-]+)+$/.test(v);
const regionNames = () => { try { return new Intl.DisplayNames([lang === "en" ? "en" : "ru"], { type: "region" }); } catch (_) { return null; } };
// Темы IPList: тег темы и сайты в ней (SVC.topics). Сайт, которого в карте нет, показывается в «Других».
const TOPIC_OF = {};
for (const [k, list] of Object.entries(SVC.topics)) for (const site of list) TOPIC_OF[site] = k;
const topicName = (k) => (k === "discord" ? "Discord" : k === "youtube" ? "YouTube" : k === "jetbrains" ? "JetBrains" : t("tp_" + k));
// Темы категорий Loyalsoldier и runetfreedom (static/topics.js): тег → тема и входит ли он в «Всю тему».
const GT_OF = {}, GT_WHOLE = {}, words = (s) => (s ? s.split(" ") : []);
for (const [k, [a, b]] of Object.entries(GT.tags)) { words(a).forEach((x) => { GT_OF[x] = [k, true]; }); words(b).forEach((x) => { GT_OF[x] = [k, false]; }); }
for (const [k, x] of Object.entries(GT.whole)) GT_WHOLE[x] = k;
const gtTopic = Object.fromEntries(GT.topics.map((x) => [x[0], x])), gtName = (k) => gtTopic[k][lang === "en" ? 2 : 1];
// Перечень категорий источника, который ещё не скачан: [geosite, geoip] или null (свои ссылки).
function bundled(src) {
  if (src === "iplist") { const all = Object.keys(SVC.topics).concat(...Object.values(SVC.topics)); return [all, all]; }
  if (!GT.only[src]) return null;
  const other = Object.keys(GT.only).filter((x) => x !== src).flatMap((x) => words(GT.only[x]));
  return [Object.keys(GT_OF).concat(Object.keys(GT_WHOLE)).filter((x) => !other.includes(x)), words(GT.ip.both).concat(words(GT.ip[src]))];
}
// Тема и подпись категории источника без своих тем.
function gtEntry(tag, isSite, name) {
  const whole = GT_WHOLE[tag] || "", nm = GT.names[tag], of = GT_OF[tag] || (GT.manual[tag] ? [GT.manual[tag], false] : null), en = lang === "en";
  const sec = whole || (!isSite && /^[a-z]{2}$/.test(tag) ? "countries" : of ? of[0] : nm ? "russia" : /^(category|geolocation|tld)-/.test(tag) || tag === "private" ? "cats" : "other");
  const n = nm && nm[4] ? t("pkDomains", { n: (nm[4] >= 1000 ? "≈ " : "") + fmtNum(nm[4]) }) : "";
  return { sec, topic: whole, inWhole: !!(of && of[1]), name: whole ? gtName(whole) : nm ? nm[en ? 1 : 0] : name, sub: nm ? [nm[en ? 3 : 2], n || t("pkOnlyIp")].filter(Boolean).join(" · ") : "" };
}
// Понятное имя категории: тема или подборка, иначе сам тег.
const tagName = (g) => (g.src === "bgp" ? bgpTagName(g.tag) : iplistLike(g.src) ? (SVC.topics[g.tag] ? topicName(g.tag) : g.tag) : GT_WHOLE[g.tag] || GT.names[g.tag] ? gtEntry(g.tag, true, g.tag).name : g.tag);
const gtOrder = Object.keys(GT.names);
// Весь список из скачанной базы: теги geosite и geoip одним списком, разложенные по разделам окна выбора.
// Известным сервисам достаются название и значок каталога, прочим — знак из SVC.marks, значок сайта
// (IPList) или буква. Условия: geosite и, если у тега есть адреса, geoip.
function fullEntries(sites, ips, src) {
  const known = {}, sset = new Set(sites), iset = new Set(ips), ipl = iplistLike(src), regions = regionNames();
  SVC.catalog.forEach((s) => ((src === "iplist" && SVC_IPLIST[s.id]) || s.conds).forEach((c) => { known[c.replace(/^geo(?:site|ip):/, "")] = s; }));
  return Array.from(new Set(sites.concat(ips))).sort().map((tag) => {
    const s = known[tag], two = /^[a-z]{2}$/.test(tag), topic = ipl && SVC.topics[tag] ? tag : "";
    let name = topic ? topicName(topic) : s ? svcName(s) : tag;
    if (!s && !sset.has(tag) && two && regions) { try { const r = regions.of(tag.toUpperCase()); if (r && r.toLowerCase() !== tag) name = r; } catch (_) { /* не код страны */ } }
    const g = ipl ? { sec: topic || TOPIC_OF[tag] || "other", topic, inWhole: true, name, sub: "" } : gtEntry(tag, sset.has(tag), name);
    name = g.name;
    return { key: src + ":" + tag, tag, id: s && !topic ? s.id : "", name, sec: g.sec, topic: g.topic, inWhole: g.inWhole, sub: g.sub, tile: g.topic && !ipl ? { topic: g.topic, name } : tagTile(tag, name, s, src),
      conds: (sset.has(tag) ? ["geosite:" + tag] : []).concat(iset.has(tag) ? ["geoip:" + tag] : []).map((c) => geoCond(c, src)),
      n: (tag + " " + name + (g.topic ? " " + g.topic : "")).toLowerCase() };
  });
}
// Чем подписать тег источника src: знак сервиса, значок темы IPList, значок сайта или первая буква.
function tagTile(tag, name, s, src) {
  const ipl = iplistLike(src), slug = s && s.icon ? s.icon : SVC.marks[tag] || (SVC.icons[tag] ? tag : null);
  const topic = ipl && SVC.topics[tag] && !slug ? tag : "";
  return { slug, id: s ? s.id : "", name, topic, ico: ipl && !slug && !topic && isSiteTag(tag) ? iconUrl(tag) : "" };
}
const SVG_NS = "http://www.w3.org/2000/svg";
const fmtNum = (n) => Number(n).toLocaleString(lang === "en" ? "en-US" : "ru-RU");
const rtEls = {};      // живые узлы текущей страницы: chips, list, notes
let rtSayTimer = 0;

function rtReset() {
  const old = S.rt || {};
  S.rt = { model: RULES.parse((S.polEdit && S.polEdit.rules) || ""), filter: old.filter || "all", q: old.q || "", adv: !!old.adv, uid: old.uid || 0, drag: null };
}
const rtUid = (b) => b.uid || (b.uid = ++S.rt.uid);
// Пока человек работает с полем, фоновое обновление её не перерисовывает.
function rtTyping() {
  const a = document.activeElement;
  return !!(!onPage("overview", "monitor", "map") && a && mainEl && mainEl.contains(a) && !/^(checkbox|file)$/.test(a.type) && /^(SELECT|INPUT|TEXTAREA)$/.test(a.tagName));
}

// Человек что-то делает на странице: поле или список в фокусе, открыто меню или диалог, строку тащат.
const interacting = () => rtTyping() || rtDialogOpen() || !!document.querySelector(".row-menu[open]") || !!(S.rt && S.rt.drag);
// Фоновое обновление не подменяет черновик настроек: поля на экране держат ссылки на него, и выбор,
// сделанный в уже открытом списке, попал бы в выброшенную копию.
const keepDraft = (draft) => !!draft && (S.dirty || interacting());

// Названия каталога на языке интерфейса (у большинства сервисов это бренд, он не переводится).
const svcName = (s) => (s.id === "ru" ? t("svcRu") : s.id === "private" ? t("svcPrivate") : s.name);

// Название, значок и условия блока для показа.
// Насколько точно контейнер знает адреса правила: "ip" — есть готовый список, "self" — узнаёт сам,
// "dns" — видит запросы устройств, "part" — часть адресов пройдёт мимо (why — почему).
function rtCover(b, info) {
  const d = RULES.dest(b), v = S.pol || {}, st = v.stats || {}, conds = info.conds.filter((c) => !c.off);
  if (!conds.length || d === "DROP" || (d === "DIRECT" && (S.polEdit || {}).default_action !== "proxy")) return null;
  const nets = new Set(conds.filter((c) => c.kind === "geoip").map((c) => c.value));
  const names = conds.filter((c) => c.kind !== "geoip" && c.kind !== "cidr" && !(c.kind === "geosite" && nets.has(c.value)));
  if (!names.length) return { kind: "ip" };
  if (st.client_dns) return { kind: "dns" };
  if (!v.dns || !(st.resolve || {}).on) return { kind: "part", why: t("covWhyOff") };
  const hard = v.hard_names || [], cover = v.cover || {};
  let all = 0, taken = 0, open = false;
  for (const c of names) {
    if (c.kind === "keyword") return { kind: "part", why: t("covWhyKeyword") };
    const x = c.kind === "geosite" ? cover[c.value] : null;
    open = open || (x ? x.hard : hard.includes(c.value));
    if (x) { all += x.names; taken += x.taken; }
  }
  if (all > taken) return { kind: "part", why: t("covWhyMany", { all: fmtNum(all), n: fmtNum(taken) }) };
  return open ? { kind: "part", why: t("covWhyHard") } : { kind: "self" };
}
// Такой же сервис в IPList: там у сайтов есть списки IP.
function rtIplistTwin(info) {
  const s = info.svc && SVC_IPLIST[info.svc.id] ? info.svc : null;
  return s && !info.conds.some((c) => /^geo(site|ip):iplist:/.test(c.key)) ? svcConds(s, "iplist") : null;
}
function rtToIplist(b, conds) {
  conds.forEach((c) => RULES.addCond(b, c));
  for (let i = RULES.conds(b).length - 1; i >= 0; i--) if (!conds.includes(RULES.conds(b)[i].key)) RULES.removeCond(b, i);
  rtChanged(); announce(t("covMoved"));
}
function rtInfo(b) {
  const conds = RULES.conds(b), geos = conds.filter((c) => c.kind === "geosite" || c.kind === "geoip").map((c) => geoTag(c.value));
  const plain = { ...b, lines: b.lines.map((l) => (l.kind === "geosite" || l.kind === "geoip" ? { ...l, value: geoTag(l.value).tag } : l)) }; // каталог имён источников не знает
  const svc = RULES.service(plain, SVC.catalog), one = geos.length === conds.length && geos.length > 0 && geos.every((x) => x.tag === geos[0].tag && x.src === geos[0].src) ? geos[0] : null;
  let name = b.name;
  if (!name && svc) name = svcName(svc);
  if (!name && one && iplistLike(one.src) && SVC.topics[one.tag]) name = topicName(one.tag);
  if (!name && one) name = one.tag;
  if (!name) name = conds.length === 1 ? conds[0].value : conds.length ? t("rtCustom", { n: conds.length }) : t("rtEmpty");
  const slug = svc ? svc.icon : (b.icon && SVC.icons[b.icon] ? b.icon : null);
  const geo = !slug && geos[0], tl = geo ? tagTile(geo.tag, name, null, geo.src) : null;
  return { svc, name, slug: slug || (tl && tl.slug), id: svc ? svc.id : "", conds, ico: tl ? tl.ico : "", topic: tl ? tl.topic : "" };
}
function rtTile(info, size) {
  const tile = h("span", { class: "svc-tile" + (size === "lg" ? " lg" : "") + (info.topic ? " is-topic" : "") });
  if (info.slug && SVC.icons[info.slug]) {
    const s = document.createElementNS(SVG_NS, "svg");
    s.setAttribute("viewBox", "0 0 24 24"); s.setAttribute("aria-hidden", "true"); s.setAttribute("class", "svc-mark");
    const p = document.createElementNS(SVG_NS, "path");
    p.setAttribute("d", SVC.icons[info.slug]); p.setAttribute("fill", SVC.colors[info.slug] || "currentColor");
    s.append(p); tile.append(s);
    return tile;
  }
  if (info.topic) { tile.append(ICONS["tp_" + info.topic] ? icon("tp_" + info.topic, size === "lg" ? 24 : 19) : h("span", { "aria-hidden": "true" }, info.topic === "porn" ? "18+" : "•")); return tile; }
  if (info.id === "private") { tile.classList.add("hue-0"); tile.append(icon("lock", size === "lg" ? 22 : 18)); return tile; }
  let sum = 0;
  for (const ch of info.name) sum = (sum * 31 + ch.codePointAt(0)) % 997;
  tile.classList.add("hue-" + (sum % 8));
  tile.append(h("span", { "aria-hidden": "true" }, info.id === "ru" ? "RU" : (Array.from(info.name)[0] || "?").toUpperCase()));
  if (info.ico) {
    // Значок сайта ложится поверх буквы, а если его нет или это пустой пиксель, остаётся буква.
    const img = h("img", { class: "svc-ico", alt: "", loading: "lazy", decoding: "async", src: info.ico,
      onload: () => { if (img.naturalWidth > 1) tile.classList.add("has-ico"); else img.remove(); }, onerror: () => img.remove() });
    tile.append(img);
  }
  return tile;
}

function rtDestOptions(cur) {
  const tunnels = profiles().map((p) => p.name), groups = ((S.grp && S.grp.groups) || []).map((x) => x.name);
  const known = new Set(tunnels.concat(groups));
  const opt = (value, label, extra) => h("option", { value, selected: cur === value, ...(extra || {}) }, label);
  const out = [];
  if (cur === "mixed") out.push(opt("mixed", t("rtMixed"), { disabled: true }));
  out.push(opt("PROXY", t("rtDestProxy")));
  if (tunnels.length) out.push(h("optgroup", { label: t("rtTunnels") }, tunnels.map((n) => opt("PROXY@" + n, n))));
  if (groups.length) out.push(h("optgroup", { label: t("rtGroups") }, groups.map((n) => opt("PROXY@" + n, n))));
  if (cur.startsWith("PROXY@") && !known.has(cur.slice(6))) out.push(opt(cur, cur.slice(6) + " — " + t("rtGone")));
  out.push(opt("DIRECT", t("rtDestDirect")), opt("DROP", t("rtDestDrop")));
  return out;
}
const rtDestClass = (d) => (d === "DIRECT" ? "direct" : d === "DROP" ? "drop" : d === "mixed" ? "mixed" : "proxy");

// Устройства из справочника по ссылкам правила (@id); сырые адреса — как есть.
function devByRef(ref) {
  const id = String(ref).replace(/^@/, "");
  return ((S.dev && S.dev.devices) || []).find((d) => d.id === id) || null;
}
function scopeDevs(sc) {
  return (sc ? sc.src : []).map((r) => { const d = r.charAt(0) === "@" ? devByRef(r) : null; return d ? { name: d.name, addr: d.addr, kind: d.kind } : { name: r.charAt(0) === "@" ? r : r, addr: r.charAt(0) === "@" ? "?" : r, kind: "other", missing: r.charAt(0) === "@" }; });
}
function rtDevicesCell(b, info) {
  const sc = RULES.scope(b);
  if (!sc || !sc.src.length) return h("span", { class: "rt-alldev" }, icon("devices", 15), t("rtAllDevices"));
  const list = scopeDevs(sc);
  return h("details", { class: "rt-devpop" },
    h("summary", { title: list.map((d) => d.name).join(", "), "aria-label": t("rtDevicesOf", { name: info.name }) }, icon("devices", 15), h("span", {}, list.length === 1 ? list[0].name : t("rtNDevices", { n: list.length })), icon("chevron", 14)),
    h("div", { class: "rt-devpop-list" }, h("b", {}, t("rtColDevices") + " · " + list.length),
      list.map((d) => h("div", { class: "rt-devpop-item" + (d.missing ? " is-missing" : "") }, devIcon(d.kind, 15), h("span", {}, d.name), h("span", { class: "mono" }, d.addr)))));
}
function rtScopeChips(b) {
  const sc = RULES.scope(b);
  if (!sc) return [];
  const out = [];
  if (sc.ports.length) out.push(h("span", { class: "rt-chip k-port" }, h("i", {}, "port"), sc.ports.join(", ")));
  if (sc.net.length) out.push(h("span", { class: "rt-chip k-net" }, h("i", {}, "net"), sc.net.join(",")));
  return out;
}

// Счётчик соединений правила из мониторинга (только когда текст сохранён: номера строк те же).
function rtHits(b) {
  const by = S.flows && S.flows.by_line;
  if (!by || S.dirty || S.flows.source === "none") return null;
  let n = 0;
  for (const l of b.lines) if (l.ln && by[l.ln]) n += by[l.ln];
  return h("span", { class: "rt-hits" + (n ? "" : " zero"), title: t("rtHits", { n }) }, String(n));
}

// Пара geosite и geoip с одним тегом показывается одной меткой: для человека это один сайт или тема.
function rtCondPairs(conds) {
  const out = [];
  for (const c of conds) {
    const k = c.kind === "geosite" ? "geoip" : c.kind === "geoip" ? "geosite" : "", i = k ? out.findIndex((x) => x.kind === k && x.value === c.value && !x.pair && !!x.off === !!c.off) : -1;
    if (i >= 0) out[i] = { ...out[i], pair: c }; else out.push(c);
  }
  return out;
}
function rtCondChip(c, g) {
  if (c.pair) {
    const gt = geoTag(c.value), name = tagName(gt), miss2 = [c, c.pair].some((x) => (g.missing || []).includes(x.key));
    const num = (g.site_loaded || {})[c.value], nip = (g.ip_loaded || {})[c.value];
    return h("span", { class: "rt-chip k-geosite" + (c.off ? " is-off" : "") + (miss2 ? " is-missing" : ""), title: c.key + ", " + c.pair.key + (num != null || nip != null ? " (" + fmtNum(num || 0) + " / " + fmtNum(nip || 0) + ")" : "") },
      h("i", {}, geoName(gt.src)), name, miss2 && icon("alert", 13),
      (c.off || miss2) && h("span", { class: "sr-only" }, " (" + [c.off && t("rtOffCond"), miss2 && t("rtMissing")].filter(Boolean).join(", ") + ")"));
  }
  const loaded = c.kind === "geosite" ? (g.site_loaded || {})[c.value] : c.kind === "geoip" ? (g.ip_loaded || {})[c.value] : undefined;
  const miss = (g.missing || []).includes(c.key), gt = c.kind === "geosite" || c.kind === "geoip" ? geoTag(c.value) : null;
  return h("span", { title: gt ? c.key : null, class: "rt-chip k-" + c.kind + (c.off ? " is-off" : "") + (miss ? " is-missing" : "") },
    h("i", {}, gt ? geoName(gt.src) + (c.kind === "geoip" && gt.src !== "bgp" ? " ip" : "") : c.kind === "cidr" ? "net" : c.kind), gt ? tagName(gt) : c.value,
    loaded != null && h("b", {}, fmtNum(loaded)),
    miss && icon("alert", 13),
    (c.off || miss) && h("span", { class: "sr-only" }, " (" + [c.off && t("rtOffCond"), miss && t("rtMissing")].filter(Boolean).join(", ") + ")"));
}

// Одно изменение в редакторе: текст правил пересобирается, страница помечается несохранённой.
function rtChanged(fk) {
  S.polEdit.rules = RULES.serialize(S.rt.model);
  const ta = document.getElementById("pol-rules");
  if (ta && ta.value !== S.polEdit.rules) ta.value = S.polEdit.rules;
  rtDirty();
  rtDraw(fk);
}
function rtDirty() {
  if (!S.dirty) { S.dirty = true; announce(t("rtUnsaved")); }
}
const rtRevert = () => {
  S.dirty = false; S.polEdit = { ...S.pol.settings }; rtReset(); renderMain(); announce(t("rtReverted"));
};
const rtSave = () => act(async () => {
  const ed = S.polEdit;
  polGen++;
  try {
    S.pol = await api("PUT", "/api/policy", { ...ed, geo_update_hours: parseInt(ed.geo_update_hours, 10) || 0 });
  } catch (e) {
    throw new Error(e.data && e.data.errors ? e.data.errors.join(" · ") : e.message);
  }
  S.polEdit = { ...S.pol.settings }; rtReset();
  if (S.pol.errors && S.pol.errors.length) { S.dirty = false; throw new Error(t("polSavedWarn") + " " + S.pol.errors.join("; ")); }
}, t("polSaved"));

function rtMenu(b, pos, total, locked) {
  const m = S.rt.model, uid = rtUid(b);
  const item = (ic, label, fn, o) => h("button", { type: "button", class: o && o.danger ? "is-danger" : "", disabled: !!(o && o.disabled), onclick: (e) => { const d = e.currentTarget.closest("details"); if (d) d.open = false; fn(); } }, icon(ic, 16), label);
  return h("details", { class: "row-menu" },
    h("summary", { class: "icon-btn", "data-fk": uid + ":menu", title: t("moreActions"), "aria-label": t("moreActions") + ": " + rtInfo(b).name }, icon("more", 18)),
    h("div", { class: "row-menu-list" },
      item("settings", t("rtEdit"), () => rtDialog(b)),
      item("layers", t("rtDup"), () => {
        const c = RULES.clone(b), i = rtInfo(b);
        c.name = t("rtCopy", { name: i.name }); c.icon = i.svc ? i.svc.id : b.icon;
        RULES.add(m, c, m.items.indexOf(b) + 1);
        rtChanged(rtUid(c) + ":menu");
      }),
      item("arrowUp", t("rtUp"), () => { RULES.step(m, b, -1); rtChanged(uid + ":menu"); announce(t("rtMoved", { name: rtInfo(b).name, n: RULES.blocks(m).indexOf(b) + 1, m: total })); }, { disabled: locked || pos === 0 }),
      item("arrowDown", t("rtDown"), () => { RULES.step(m, b, 1); rtChanged(uid + ":menu"); announce(t("rtMoved", { name: rtInfo(b).name, n: RULES.blocks(m).indexOf(b) + 1, m: total })); }, { disabled: locked || pos === total - 1 }),
      item("trash", t("delete"), () => { RULES.remove(m, b); rtChanged(); }, { danger: true })));
}

function rtRow(b, pos, total, locked, g) {
  const m = S.rt.model, info = rtInfo(b), uid = rtUid(b), d = RULES.dest(b), off = RULES.isOff(b);
  const li = h("li", { class: "rt-row" + (off ? " is-off" : ""), "data-uid": String(uid) });
  const move = (dir) => {
    RULES.step(m, b, dir);
    rtChanged(uid + ":grip");
    announce(t("rtMoved", { name: info.name, n: RULES.blocks(m).indexOf(b) + 1, m: total }));
  };
  const grip = h("button", { type: "button", class: "rt-grip", "data-fk": uid + ":grip", disabled: locked,
    title: locked ? t("rtGripLocked") : "", "aria-label": locked ? t("rtGripLocked") : t("rtGrip", { name: info.name, n: pos + 1, m: total }),
    onkeydown: (e) => {
      if (e.key === "ArrowUp" && pos > 0) { e.preventDefault(); move(-1); }
      else if (e.key === "ArrowDown" && pos < total - 1) { e.preventDefault(); move(1); }
    } }, icon("grip", 18));
  // Перетаскивание мышью: строка становится draggable только пока нажата ручка.
  grip.addEventListener("pointerdown", (e) => { if (!locked && e.pointerType !== "touch") li.setAttribute("draggable", "true"); });
  const unarm = () => li.removeAttribute("draggable");
  grip.addEventListener("pointerup", unarm); grip.addEventListener("pointercancel", unarm);
  li.addEventListener("dragstart", (e) => {
    if (e.target !== li) return;
    S.rt.drag = b; li.classList.add("is-dragging");
    e.dataTransfer.effectAllowed = "move"; e.dataTransfer.setData("text/plain", info.name);
  });
  li.addEventListener("dragend", () => { S.rt.drag = null; unarm(); rtEls.list && rtEls.list.querySelectorAll(".is-dragging,.drop-before,.drop-after").forEach((x) => x.classList.remove("is-dragging", "drop-before", "drop-after")); });
  const after = (e) => { const r = li.getBoundingClientRect(); return e.clientY > r.top + r.height / 2; };
  li.addEventListener("dragover", (e) => {
    if (!S.rt.drag || S.rt.drag === b) return;
    e.preventDefault(); e.dataTransfer.dropEffect = "move";
    const a = after(e); li.classList.toggle("drop-after", a); li.classList.toggle("drop-before", !a);
  });
  li.addEventListener("dragleave", (e) => { if (!li.contains(e.relatedTarget)) li.classList.remove("drop-before", "drop-after"); });
  li.addEventListener("drop", (e) => {
    const src = S.rt.drag;
    if (!src || src === b) return;
    e.preventDefault();
    const list = RULES.blocks(m);
    RULES.move(m, src, after(e) ? (list[list.indexOf(b) + 1] || null) : b);
    S.rt.drag = null;
    rtChanged(rtUid(src) + ":grip");
    announce(t("rtMoved", { name: rtInfo(src).name, n: RULES.blocks(m).indexOf(src) + 1, m: total }));
  });

  const sel = h("select", { class: "rt-dest dest-" + rtDestClass(d), "data-fk": uid + ":dest", "data-keep": "",
    "aria-label": t("rtDestOf", { name: info.name }),
    onchange: (e) => { RULES.setDest(b, e.target.value); rtChanged(uid + ":dest"); } }, rtDestOptions(d));
  const sw = h("button", { type: "button", class: "rt-switch", role: "switch", "aria-checked": String(!off), "data-fk": uid + ":tog",
    "aria-label": off ? t("rtToggleOn", { name: info.name }) : t("rtToggleOff", { name: info.name }),
    onclick: () => { RULES.setOff(b, !off); rtChanged(uid + ":tog"); announce(info.name + ": " + (off ? t("rtStateOn") : t("rtStateOff"))); } },
  h("span", { class: "rt-knob" }), h("span", { class: "sr-only" }, off ? t("rtStateOff") : t("rtStateOn")));

  const MAX = 4, conds = rtCondPairs(info.conds), cov = off ? null : rtCover(b, info);
  li.append(
    grip,
    h("div", { class: "rt-svc" }, rtTile(info), h("div", { class: "rt-name" }, h("b", {}, info.name), cov ? h("span", { class: "rt-cov cov-" + cov.kind }, t("cov_" + cov.kind)) : h("span", {}, conds.length ? t("rtColConds") + ": " + conds.length : t("rtNoCond"))),
      rtHits(b)),
    h("div", { class: "rt-conds" }, conds.slice(0, MAX).map((c) => rtCondChip(c, g)),
      conds.length > MAX && h("button", { type: "button", class: "rt-chip rt-more", onclick: () => rtDialog(b) }, t("rtMore", { n: conds.length - MAX })),
      rtScopeChips(b)),
    h("div", { class: "rt-dev" }, rtDevicesCell(b, info)),
    h("div", { class: "rt-to" }, sel),
    h("div", { class: "rt-on" }, sw),
    h("div", { class: "rt-menu" }, rtMenu(b, pos, total, locked)));
  return li;
}

function rtDraw(fk) {
  const R = S.rt, m = R.model, all = RULES.blocks(m), g = (S.pol && S.pol.geo) || {};
  RULES.lineNos(m);
  if (!rtEls.list) return;
  const q = R.q.trim().toLowerCase();
  const tests = { all: () => true, proxy: (b) => rtDestClass(RULES.dest(b)) === "proxy", direct: (b) => RULES.dest(b) === "DIRECT", drop: (b) => RULES.dest(b) === "DROP",
    devs: (b) => { const sc = RULES.scope(b); return !sc || sc.src.length > 0; }, extra: (b) => { const sc = RULES.scope(b); return !sc || sc.ports.length > 0 || sc.net.length > 0; }, off: (b) => RULES.isOff(b) };
  const match = (b) => { if (!q) return true; const i = rtInfo(b); return i.name.toLowerCase().includes(q) || i.conds.some((c) => c.key.includes(q)); };
  const shown = all.filter((b) => tests[R.filter](b) && match(b));
  const locked = R.filter !== "all" || q !== "";

  rtEls.chips.replaceChildren(...["all", "proxy", "direct", "drop", "devs", "extra", "off"].map((k) => [k, all.filter(tests[k]).length]).filter(([k, n]) => k === "all" || n || R.filter === k).map(([k, n]) => h("button", { class: "filter-chip", type: "button", "aria-pressed": String(R.filter === k),
    onclick: () => { R.filter = k; rtDraw(); announce(t("shownOf", { n: all.filter((b) => tests[k](b) && match(b)).length, m: all.length }) + (k === "all" ? "" : " · " + t("rtFlt" + k[0].toUpperCase() + k.slice(1)))); } },
  t("rtFlt" + k[0].toUpperCase() + k.slice(1)), h("b", {}, String(n)))));

  const bad = RULES.bad(m);
  rtEls.notes.replaceChildren(...(bad.length ? [h("div", { class: "flash warn rt-bad", role: "status" }, icon("alert", 18),
    h("div", { class: "msg" }, t("rtBadLines", { n: bad.length }),
      h("ul", {}, bad.slice(0, 3).map((x) => h("li", {}, h("code", {}, x.text.trim()))), bad.length > 3 && h("li", {}, t("rtMore", { n: bad.length - 3 }))),
      h("div", { class: "actions" },
        h("button", { class: "btn btn-secondary btn-small", type: "button", onclick: () => {
          R.adv = true;
          const d = document.querySelector(".rt-adv"), ta = document.getElementById("pol-rules");
          if (d) d.open = true;
          if (ta) { ta.scrollIntoView({ block: "center" }); ta.focus(); }
        } }, icon("file", 16), t("rtBadShow")),
        h("button", { class: "btn btn-secondary btn-small", type: "button", onclick: () => { m.items = m.items.filter((it) => !it.bad); rtChanged(); } }, icon("trash", 16), t("rtBadDrop")))))] : []));
  const weak = all.filter((b) => !RULES.isOff(b)).map((b) => { const info = rtInfo(b); return { b, info, cov: rtCover(b, info) }; }).filter((x) => x.cov && x.cov.kind === "part");
  rtEls.cover.replaceChildren(...weak.slice(0, 4).map(({ b, info, cov }) => {
    const twin = rtIplistTwin(info);
    return h("div", { class: "flash warn cov-note", role: "status" }, icon("alert", 18), h("div", { class: "msg" }, h("b", {}, info.name + ": "), cov.why + (twin ? " " + t("covTwin") : "")),
      twin && h("button", { type: "button", class: "btn btn-secondary btn-small", onclick: () => rtToIplist(b, twin) }, t("covTake")));
  }), ...(weak.length > 4 ? [h("p", { class: "hint" }, t("covMore", { n: weak.length - 4 }))] : []));

  if (!all.length) {
    rtEls.list.replaceChildren(h("li", { class: "rt-empty" }, icon("route", 26), h("b", {}, t("rtNoRules")), h("span", {}, t("rtNoRulesHint")),
      h("button", { class: "btn btn-primary", type: "button", onclick: () => rtDialog(null) }, icon("plus", 16), t("rtAdd"))));
  } else if (!shown.length) {
    rtEls.list.replaceChildren(h("li", { class: "rt-empty" }, icon("info", 26), h("b", {}, t("rtNoMatch")), h("span", {}, t("rtNoMatchHint"))));
  } else {
    rtEls.list.replaceChildren(...shown.map((b) => rtRow(b, all.indexOf(b), all.length, locked, g)));
  }
  if (fk) { const el = rtEls.list.querySelector('[data-fk="' + fk + '"]'); if (el && !el.disabled) el.focus(); }
}

/* Диалог «Добавить сервис / Изменить»: правки идут в черновик и попадают в правила только по «Готово». */
function rtDialog(b) {
  const isNew = !b, info = b ? rtInfo(b) : null;
  const draft = { t: "block", head: true, name: b ? info.name : "", icon: b ? (info.svc ? info.svc.id : b.icon) : "", hraw: b ? b.hraw : null,
    pre: b ? b.pre : [], trail: b ? b.trail : 1, lines: b ? b.lines.map((l) => ({ ...l, pre: l.pre.slice() })) : [] };
  const ui = { dest: b ? RULES.dest(b) : "PROXY", touched: !!b, picks: [], auto: !b };
  const g = (S.pol && S.pol.geo) || {};

  const dlg = h("dialog", { class: "rt-dialog", "aria-labelledby": "rt-dlg-title" });
  const err = h("p", { class: "rt-err", role: "alert", hidden: true });
  const showErr = (s) => { err.textContent = s || ""; err.hidden = !s; };
  const close = () => { if (dlg.open) dlg.close(); };
  dlg.addEventListener("close", () => {
    dlg.remove();
    setTimeout(() => {
      if (document.activeElement && document.activeElement !== document.body) return;
      const el = b ? rtEls.list && rtEls.list.querySelector('[data-fk="' + rtUid(b) + ':menu"]') : document.getElementById("rt-add-btn");
      if (el) el.focus();
    });
  });
  dlg.addEventListener("click", (e) => { if (e.target === dlg) close(); });

  const nameInp = h("input", { id: "rt-name", type: "text", value: draft.name, maxlength: "60", autocomplete: "off",
    oninput: (e) => { draft.name = e.target.value; ui.auto = !e.target.value; } });
  const tileSlot = h("span", { class: "rt-dlg-tile" });
  const drawTile = () => tileSlot.replaceChildren(rtTile(draft.name || draft.icon || draft.lines.length ? rtInfo(draft) : { slug: null, id: "", name: "+" }, "lg"));

  // Выбор: слева темы, в середине сайты выбранной темы, справа — что получится. Отмечать можно
  // несколько; повторное нажатие снимает отметку. Пока база источника не скачана, показан перечень из topics.js.
  const grid = h("div", { class: "pk-list", role: "group", "aria-label": t("rtCatalog") });
  const nav = h("div", { class: "pk-nav", role: "group", "aria-label": t("pkTopics") });
  const cat = { all: [], pop: [], secs: [], sec: "pop", shown: 0, full: false, state: "" };
  // Источник, из которого сейчас выбирают. Отмеченное в других источниках остаётся.
  const firstGeo = b && RULES.conds(b).map((c) => (c.kind === "geosite" || c.kind === "geoip" ? geoTag(c.value).src : null)).find((x) => x != null);
  ui.src = firstGeo != null && (firstGeo === "" || firstGeo === "bgp" || GEO_SRC[firstGeo]) ? firstGeo : S.pkSrc != null ? S.pkSrc : geoDefault();
  const srcBar = h("div", { class: "pk-srcs", role: "radiogroup", "aria-label": t("rtPresetLabel") });
  const drawSrcs = () => srcBar.replaceChildren(...Object.keys(GEO_SRC).concat(geoDefault() === "" ? [""] : [], S.bgp && S.bgp.feeds.length ? ["bgp"] : []).map((k) => h("button", { type: "button", class: "pk-src", role: "radio", "aria-checked": String(ui.src === k), title: t("geoAbout_" + (k || "custom")),
    onclick: () => { if (ui.src === k) return; ui.src = S.pkSrc = k; cat.sec = "pop"; find.value = ""; openSource(); const el = srcBar.querySelector('[aria-checked="true"]'); if (el) el.focus(); } }, geoName(k))));
  const PAGE = 120;
  const find = h("input", { type: "search", id: "rt-find", "aria-label": t("rtCatalogSearch"), placeholder: t("rtCatalogSearch"), autocomplete: "off", oninput: () => { clearTimeout(cat.timer); cat.timer = setTimeout(() => { cat.shown = PAGE; drawCatalog(); }, 120); } });
  const inUse = new Set();
  RULES.blocks(S.rt.model).forEach((x) => { if (x !== b) RULES.conds(x).forEach((c) => inUse.add(c.key)); });
  const picked = (e) => e.conds.length > 0 && e.conds.every((c) => RULES.hasCond(draft, c));
  const toggle = (e) => {
    if (picked(e)) {
      e.conds.forEach((c) => { const i = RULES.conds(draft).findIndex((x) => x.key === c); if (i >= 0) RULES.removeCond(draft, i); });
      ui.picks = ui.picks.filter((x) => x.key !== e.key);
    } else {
      if (e.topic) cat.all.filter((x) => x.sec === e.topic && x.inWhole && x !== e && picked(x)).forEach(toggle); // сайты темы уже внутри неё
      e.conds.forEach((c) => RULES.addCond(draft, c));
      ui.picks.push(e);
    }
    autoName(); showErr(""); drawConds(); drawTile(); drawCatalog();
  };
  // Имя собирается из отмеченного, пока человек не ввёл своё.
  function autoName() {
    if (!ui.auto) return;
    const n = ui.picks.map((e) => e.name);
    draft.name = (n.length > 2 ? t("pkMany", { a: n[0], n: n.length - 1 }) : n.join(", ")).slice(0, 60);
    draft.icon = ui.picks.length === 1 ? ui.picks[0].id : "";
    nameInp.value = draft.name;
  }
  function drawCatalog() {
    const top = grid.scrollTop, q = find.value.trim().toLowerCase();
    let list = q ? cat.all.filter((e) => e.n.includes(q)) : cat.sec === "pop" ? cat.pop : cat.all.filter((e) => e.sec === cat.sec && !e.topic);
    if (q) list = list.map((e) => [(e.tag || "").startsWith(q) || e.name.toLowerCase().startsWith(q) ? 0 : 1, e]).sort((x, y) => x[0] - y[0]).map((x) => x[1]);
    const wide = !q && (cat.sec === "russia" || ui.src === "bgp"), order = (e) => (gtOrder.includes(e.tag) ? gtOrder.indexOf(e.tag) : 99);
    if (wide && ui.src !== "bgp") list = list.slice().sort((x, y) => order(x) - order(y));
    grid.classList.toggle("is-wide", wide);
    const whole = !q && cat.all.find((e) => e.topic === cat.sec), wholeOn = whole && picked(whole);
    const secName = (e) => (cat.secs.find((x) => x[0] === e.sec) || [])[1] || "";
    const el = (e) => {
      const on = picked(e), inTopic = !on && !e.topic && e.inWhole && cat.all.some((x) => x.topic === e.sec && picked(x));
      const note = inTopic ? t("pkInTopic") : !on && e.conds.some((c) => inUse.has(c)) ? t("pkInRules") : q && e.topic ? t("pkTopic") : (wide || e.feed) && e.sub ? e.sub : q ? secName(e) : "";
      return h("button", { type: "button", class: "pk-item", "aria-pressed": String(on), disabled: inTopic, title: e.tag || e.name, "data-key": e.key, onclick: () => { toggle(e); const f = grid.querySelector('[data-key="' + CSS.escape(e.key) + '"]'); if (f) f.focus({ preventScroll: true }); } },
        rtTile(e.tile), h("span", { class: "pk-name" }, h("span", {}, e.name), note && h("small", {}, note)), h("span", { class: "pk-mark" }, (on || inTopic) && icon("check", 14)));
    };
    grid.replaceChildren(...[
      !cat.full && !q && cat.note && h("div", { class: "flash pk-more " + (cat.state === "error" ? "warn" : "info"), role: "status" }, icon(cat.state === "error" ? "alert" : "info", 18), h("div", { class: "msg" }, cat.note)),
      whole && h("button", { type: "button", class: "pk-item pk-whole", "aria-pressed": String(wholeOn), "data-key": whole.key, onclick: () => toggle(whole) },
        rtTile(whole.tile), h("span", { class: "pk-name" }, h("span", {}, t("pkWhole", { name: whole.name })), h("small", {}, t("pkWholeHint", { n: list.filter((e) => e.inWhole).length }))), h("span", { class: "pk-mark" }, wholeOn && icon("check", 14))),
      ...list.slice(0, cat.shown).map(el),
      list.length > cat.shown && h("button", { type: "button", class: "btn btn-secondary pk-more", onclick: () => { cat.shown += PAGE * 2; drawCatalog(); } }, t("pkShowMore", { n: fmtNum(list.length - cat.shown) })),
      !list.length && h("p", { class: "hint pk-more" }, t("rtCatNone")),
    ].filter(Boolean));
    grid.scrollTop = top;
    nav.replaceChildren(...cat.secs.map(([k, name, n, tile]) => h("button", { type: "button", class: "pk-sec", "aria-pressed": String(!q && cat.sec === k), onclick: () => { cat.sec = k; cat.shown = PAGE; find.value = ""; drawCatalog(); grid.scrollTop = 0; } },
      tile, h("span", {}, name), h("small", {}, fmtNum(n)))));
  }
  function setCatalog(sites, ips, full) {
    if (sites) sites = sites.filter((x) => !GT.hidden.includes(x)); // слишком велики для контейнера
    const src = ui.src, pop = SVC.catalog.map((s) => ({ key: src + "|" + s.id, id: s.id, name: svcName(s), sec: "pop", tile: tagTile(s.id, svcName(s), s, src), conds: svcConds(s, src), n: (svcName(s) + " " + s.name + " " + s.id).toLowerCase() }));
    if (sites) {
      const have = new Set(sites.map((x) => "geosite:" + x).concat(ips.map((x) => "geoip:" + x)).map((c) => geoCond(c, src)));
      cat.full = !!full; cat.all = fullEntries(sites, ips, src);
      cat.pop = pop.map((e) => ({ ...e, conds: e.conds.filter((c) => have.has(c)) })).filter((e) => e.conds.length);
    } else { cat.full = false; cat.all = cat.pop = pop; }
    const count = (k) => cat.all.filter((e) => e.sec === k && !e.topic).length, ipl = iplistLike(src), order = ipl ? Object.keys(SVC.topics).concat("other") : GT.topics.map((x) => x[0]);
    const ico = (k) => (!ipl && k !== "pop" ? (/^tp_|^porn$/.test(gtTopic[k][3]) ? rtTile({ topic: k, name: "" }) : h("span", { class: "svc-tile is-topic" }, icon(gtTopic[k][3], 18))) : SVC.topics[k] ? rtTile(tagTile(k, topicName(k), SVC.icons[k] ? { icon: k, id: "" } : null, src)) : h("span", { class: "svc-tile is-topic" }, icon({ pop: "star", other: "more" }[k], 18)));
    cat.secs = [["pop", t("pkPop"), cat.pop.length, ico("pop")]];
    if (sites) for (const k of order) { const n = count(k); if (n) cat.secs.push([k, !ipl ? gtName(k) : SVC.topics[k] ? topicName(k) : t("rtSec_other"), n, ico(k)]); }
    const cur = !isNew && sites && cat.all.find(picked); // правка: сразу открыта тема того, что выбрано
    drawConds();
    if (cur && !cat.pop.some(picked) && cat.secs.some((x) => x[0] === cur.sec)) cat.sec = cur.sec;
    cat.shown = PAGE;
    drawCatalog();
  }
  // Списки BGP-серверов: слева серверы, в середине их списки.
  function setFeeds() {
    const st = (S.bgp && S.bgp.bgp_status) || [];
    cat.full = true; cat.state = ""; cat.note = ""; cat.pop = [];
    cat.all = ((S.bgp && S.bgp.feeds) || []).flatMap((f) => ((st.find((x) => x.id === f.id) || {}).lists || []).map((l) => {
      const tag = f.id + ":" + l.tag, name = bgpListName(l.tag);
      return { key: "bgp:" + tag, tag, id: "", feed: true, name: l.tag === "all" ? f.name + ": " + name : name, sec: f.id, topic: "", inWhole: false, sub: t("pkNets", { n: fmtNum(l.count) }), tile: { slug: null, id: "", name }, conds: ["geoip:bgp:" + tag], n: (f.name + " " + name + " " + l.tag).toLowerCase() };
    }));
    cat.secs = ((S.bgp && S.bgp.feeds) || []).map((f) => [f.id, f.name, cat.all.filter((e) => e.sec === f.id).length, h("span", { class: "svc-tile is-topic" }, icon("route", 18))]);
    const cur = cat.all.find(picked);
    if (!cat.secs.some((x) => x[0] === cat.sec)) cat.sec = cur ? cur.sec : (cat.secs[0] || [""])[0];
    drawConds(); cat.shown = PAGE; drawCatalog();
  }
  // Каталог источника. Скачанный показывается как есть; пока его нет — перечень из topics.js, а сам
  // список контейнер скачает, когда его категория попадёт в сохранённое правило.
  let srcSeq = 0;
  async function openSource() {
    const src = ui.src, seq = ++srcSeq, alive = () => seq === srcSeq && dlg.isConnected, known = bundled(src);
    if (src === "bgp") { drawSrcs(); setFeeds(); await loadBGP(true); if (alive() && ui.src === "bgp") setFeeds(); return; }
    const load = () => Promise.all(["geosite", "geoip"].map((k) => api("GET", "/api/geo/categories?kind=" + k + "&all=1&source=" + src).then((r) => r.items || []).catch(() => [])));
    cat.state = cat.note = ""; drawSrcs(); setCatalog(...(known || [null]));
    for (;;) {
      const [sites, ips] = await load();
      if (!alive()) return;
      if (sites.length) { cat.state = cat.note = ""; return setCatalog(sites, ips, true); }
      let st;
      try { st = ((await api("GET", "/api/policy")).geo_sources || []).find((x) => x.tag === src) || {}; } catch (_) { st = {}; }
      if (!alive()) return;
      cat.state = st.busy ? "busy" : st.error ? "error" : "";
      cat.note = !known ? t("pkNoOwn") : (st.busy ? t("pkNoteBusy", { p: geoProgress(st) }) : st.error ? t("pkNoteFail", { err: st.error }) : t("pkNoteSave")) + " " + t("pkNoteAnyway");
      drawCatalog();
      if (!st.busy && !st.retry_at) return;
      await new Promise((ok) => setTimeout(ok, 3000));
      if (!alive()) return;
    }
  }

  // условия
  const list = h("ul", { class: "rt-cond-list" });
  function drawConds() {
    // Одна строка на сайт или тему: домены (geosite) и адреса (geoip) одного тега показаны вместе.
    const items = [];
    for (const c of RULES.conds(draft)) {
      const geo = c.kind === "geosite" || c.kind === "geoip", same = geo && items.find((x) => x.geo && x.value === c.value);
      if (same) same.conds.push(c); else items.push({ geo, value: c.value, conds: [c] });
    }
    list.replaceChildren(...(items.length ? items.map((x) => {
      const gt = x.geo ? geoTag(x.value) : null, e = x.geo && cat.all.find((y) => y.conds.some((k) => k === x.conds[0].key)), was = x.geo && !e && ui.picks.find((y) => y.conds.includes(x.conds[0].key));
      const name = e ? e.name : was ? was.name : gt ? tagName(gt) : x.value;
      const kind = x.conds.length > 1 ? t("pkBoth") : x.geo ? t(x.conds[0].kind === "geosite" ? "geoWhatSite" : "geoWhatIp") : t("rtKind" + { domain: "Domain", full: "Full", keyword: "Keyword", cidr: "Cidr" }[x.conds[0].kind]);
      return h("li", { class: x.conds.every((c) => c.off) ? "is-off" : "", title: x.conds.map((c) => c.key).join(", ") },
        x.geo ? rtTile(e ? e.tile : was ? was.tile : tagTile(gt.tag, gt.tag, null, gt.src)) : null, h("span", { class: "pk-name" }, h("span", {}, name), h("small", {}, (gt ? geoName(gt.src) + " · " : "") + kind)),
        h("button", { type: "button", class: "icon-btn", "aria-label": t("rtCondRemove", { v: x.value }), onclick: () => {
          for (const c of x.conds) { const n = RULES.conds(draft).findIndex((y) => y.key === c.key); if (n >= 0) RULES.removeCond(draft, n); }
          ui.picks = ui.picks.filter(picked); autoName(); drawConds(); drawTile(); drawCatalog(); showErr("");
        } }, icon("x", 16)));
    }) : [h("li", { class: "rt-cond-none" }, t("rtCondNone"))]));
  }
  const kinds = [["auto", t("rtKindAuto")], ["domain", t("rtKindDomain")], ["full", t("rtKindFull")], ["keyword", t("rtKindKeyword")], ["cidr", t("rtKindCidr")], ["geosite", "geosite"], ["geoip", "geoip"]];
  const kindSel = h("select", { id: "rt-kind", "aria-label": t("rtKind"), onchange: () => suggest() }, kinds.map(([v, l]) => h("option", { value: v }, l)));
  const dl = h("datalist", { id: "rt-cats" });
  const valInp = h("input", { id: "rt-val", type: "text", class: "mono", list: "rt-cats", autocomplete: "off", spellcheck: "false", placeholder: "example.com, 10.0.0.0/8, geosite:youtube",
    oninput: () => { suggest(); showErr(""); },
    onkeydown: (e) => { if (e.key === "Enter") { e.preventDefault(); addConds(); } } });
  const reCat = /^[a-z0-9!@_.:-]{1,64}$/, reHost = /^[a-z0-9_]([a-z0-9_-]{0,62}\.)*[a-z0-9_-]{0,63}$/, reNet = /^[0-9a-f:.]+(\/\d{1,3})?$/i;
  function addConds() {
    const toks = valInp.value.split(/[\s,;]+/).filter(Boolean), bad = [], dup = [];
    let added = 0;
    for (const tok of toks) {
      const k = kindSel.value;
      const hasPrefix = /^(domain|suffix|domain-suffix|full|keyword|domain-keyword|geosite|geoip|cidr|ip-cidr|ip):/i.test(tok);
      const cond = k !== "auto" && !hasPrefix ? k + ":" + tok : tok;
      const c = RULES.parseCond(cond);
      const ok = c.kind === "geosite" || c.kind === "geoip" ? reCat.test(c.value) : c.kind === "cidr" ? reNet.test(c.value) : c.kind === "keyword" ? c.value.length > 0 && c.value.length <= 64 : reHost.test(c.value);
      if (!ok) { bad.push(tok); continue; }
      if (RULES.hasCond(draft, c.kind + ":" + c.value)) { dup.push(tok); continue; }
      RULES.addCond(draft, c.kind + ":" + c.value); added++;
    }
    if (added) { drawConds(); drawTile(); drawCatalog(); }
    valInp.value = bad.join(" ");
    showErr(bad.length ? t("rtCondBad", { v: bad.join(", ") }) : dup.length ? t("rtCondDup", { v: dup.join(", ") }) : "");
    dl.replaceChildren();
    if (!added || bad.length) valInp.focus();
  }
  // подсказки категорий: только для geosite/geoip и только когда базы загружены
  let sugTimer = 0, sugSeq = 0;
  function suggest() {
    clearTimeout(sugTimer);
    sugTimer = setTimeout(async () => {
      const raw = valInp.value, at = raw.search(/[^\s,;]*$/), head = raw.slice(0, at);
      let tail = raw.slice(at), kind = kindSel.value, pre = "";
      const mm = /^(geosite|geoip):(.*)$/i.exec(tail);
      if (mm) { kind = mm[1].toLowerCase(); tail = mm[2]; pre = kind + ":"; } else if (kind === "geosite" || kind === "geoip") pre = "";
      if ((kind !== "geosite" && kind !== "geoip") || (!mm && kindSel.value === "auto") || tail.length < 2) { dl.replaceChildren(); return; }
      const seq = ++sugSeq;
      try {
        const r = await api("GET", "/api/geo/categories?kind=" + kind + "&q=" + encodeURIComponent(tail));
        if (seq !== sugSeq) return;
        dl.replaceChildren(...(r.items || []).map((x) => h("option", { value: head + pre + x })));
      } catch (_) { dl.replaceChildren(); }
    }, 200);
  }

  const destSel = h("select", { id: "rt-dest", onchange: (e) => { ui.dest = e.target.value; } }, rtDestOptions(ui.dest));

  // сужение: устройства, порты, протокол (одно на всё правило)
  const sc0 = b ? RULES.scope(b) : { src: [], ports: [], net: [] };
  const scMixed = !sc0;
  const sc = sc0 || (b && b.lines[0] ? { src: b.lines[0].src.slice(), ports: b.lines[0].ports.slice(), net: b.lines[0].net.slice() } : { src: [], ports: [], net: [] });
  ui.scope = { src: sc.src.slice(), ports: sc.ports.slice(), net: sc.net.slice() };
  ui.allDevs = !ui.scope.src.length;
  const devs = (S.dev && S.dev.devices) || [];
  const devBox = h("div", { class: "rt-scope-devs" });
  const devFind = h("input", { type: "search", "aria-label": t("rtScopeSearch"), placeholder: t("rtScopeSearch"), autocomplete: "off", oninput: () => drawDevs() });
  const allSw = h("button", { type: "button", class: "rt-switch", role: "switch", "aria-checked": String(ui.allDevs), "aria-label": t("rtScopeAll"),
    onclick: () => { ui.allDevs = !ui.allDevs; allSw.setAttribute("aria-checked", String(ui.allDevs)); if (ui.allDevs) ui.scope.src = []; drawDevs(); showErr(""); } },
  h("span", { class: "rt-knob" }));
  function drawDevs() {
    if (ui.allDevs) { devBox.replaceChildren(); devBox.hidden = true; return; }
    devBox.hidden = false;
    if (!devs.length && !ui.scope.src.length) {
      devBox.replaceChildren(h("p", { class: "hint" }, t("rtScopeNoDevices"), " ", h("a", { href: "#/devices", onclick: () => close() }, t("rtScopeGoDevices"))));
      return;
    }
    const q = devFind.value.trim().toLowerCase();
    const raw = ui.scope.src.filter((r) => r.charAt(0) !== "@" || !devByRef(r));
    const items = devs.map((d) => ({ ref: "@" + d.id, name: d.name, addr: d.addr, kind: d.kind })).concat(raw.map((r) => ({ ref: r, name: r, addr: r.charAt(0) === "@" ? "?" : "", kind: "other" })));
    const toggle = (ref, on) => { ui.scope.src = ui.scope.src.filter((x) => x !== ref); if (on) ui.scope.src.push(ref); drawDevs(); showErr(""); };
    const chosen = ui.scope.src.map((r) => items.find((i) => i.ref === r)).filter(Boolean);
    devBox.replaceChildren(
      chosen.length ? h("div", { class: "rt-scope-chosen" }, chosen.map((i) => h("span", { class: "rt-chip rt-devchip" }, devIcon(i.kind, 14), i.name,
        h("button", { type: "button", class: "chip-x", "aria-label": t("devRemove", { name: i.name }), onclick: () => toggle(i.ref, false) }, icon("x", 12))))) : null,
      h("div", { class: "rt-scope-grid" },
        h("div", {}, h("div", { class: "field" }, devFind),
          h("ul", { class: "rt-scope-list" }, items.filter((i) => !q || (i.name + " " + i.addr).toLowerCase().includes(q)).map((i) => {
            const on = ui.scope.src.includes(i.ref);
            return h("li", {}, h("label", { class: on ? "is-on" : "" },
              h("input", { type: "checkbox", checked: on, onchange: (e) => toggle(i.ref, e.target.checked) }),
              devIcon(i.kind, 16), h("span", { class: "nm" }, i.name), h("span", { class: "mono ad" }, i.addr)));
          }))),
        h("p", { class: "hint rt-scope-count" }, t("rtScopeChosen", { n: ui.scope.src.length }), " · ",
          h("button", { type: "button", class: "linklike", onclick: () => { ui.scope.src = []; drawDevs(); } }, t("rtScopeReset")))));
  }
  const portsInp = h("input", { id: "rt-ports", type: "text", class: "mono", value: ui.scope.ports.join(", "), placeholder: "443, 27000-27100", autocomplete: "off", spellcheck: "false",
    oninput: () => showErr("") });
  const netKey = (n) => (n.length === 2 ? "both" : n[0] || "any");
  const netSel = h("select", { id: "rt-net" }, ["any", "tcp", "udp", "both"].map((k) => h("option", { value: k, selected: netKey(ui.scope.net) === k }, t("rtNet" + k[0].toUpperCase() + k.slice(1)))));
  const readScope = () => {
    const ports = portsInp.value.split(/[\s,;]+/).filter(Boolean);
    for (const p of ports) {
      const m = /^(\d{1,5})(?:-(\d{1,5}))?$/.exec(p);
      if (!m || +m[1] < 1 || +(m[2] || m[1]) > 65535 || +m[1] > +(m[2] || m[1])) { showErr(t("rtPortsBad")); portsInp.focus(); return null; }
    }
    if (!ui.allDevs && !ui.scope.src.length) { showErr(t("rtScopeEmpty")); return null; }
    const nv = netSel.value;
    return { src: ui.allDevs ? [] : ui.scope.src.slice(), ports, net: nv === "any" ? [] : nv === "both" ? ["tcp", "udp"] : [nv] };
  };

  const commit = () => {
    if (valInp.value.trim()) { addConds(); if (!err.hidden) return; }
    if (!RULES.conds(draft).length) { showErr(t("rtCondNeed")); find.focus(); return; }
    const nsc = readScope();
    if (!nsc) return;
    if (ui.dest !== "mixed" && (isNew || ui.dest !== RULES.dest(b))) RULES.setDest(draft, ui.dest);
    const tmp = { lines: [{ src: nsc.src, ports: nsc.ports, net: nsc.net }] };
    if (scMixed || RULES.modsText(tmp.lines[0]) !== RULES.modsText(sc)) RULES.setScope(draft, nsc);
    const name = draft.name.trim() || rtInfo({ ...draft, name: "" }).name;
    let target;
    if (isNew) {
      target = Object.assign(draft, { name, hraw: null });
      RULES.add(S.rt.model, target);
    } else {
      const changed = name !== info.name || draft.icon !== (info.svc ? info.svc.id : b.icon);
      target = Object.assign(b, { name: changed ? name : b.name, icon: draft.icon, lines: draft.lines, head: b.head || changed, hraw: changed ? null : b.hraw });
    }
    close();
    rtChanged(rtUid(target) + ":grip");
    if (isNew) { announce(t("rtAdded", { name })); const row = rtEls.list.querySelector('[data-uid="' + rtUid(target) + '"]'); if (row) row.scrollIntoView({ block: "nearest" }); }
  };

  const manual = !isNew && RULES.conds(draft).some((c) => c.kind !== "geosite" && c.kind !== "geoip"), narrowed = scMixed || !ui.allDevs || ui.scope.ports.length > 0 || ui.scope.net.length > 0;
  dlg.append(h("form", { class: "rt-dlg", novalidate: true, onsubmit: (e) => { e.preventDefault(); commit(); } },
    h("header", {}, h("h2", { id: "rt-dlg-title" }, isNew ? t("rtDlgAdd") : t("rtDlgEdit", { name: info.name })),
      h("button", { type: "button", class: "icon-btn", "aria-label": t("close"), onclick: close }, icon("x", 18))),
    h("div", { class: "rt-dlg-body" },
      h("section", { class: "pk" }, srcBar, h("label", { class: "search" }, icon("search", 16), find), nav, grid),
      h("section", { class: "pk-form" },
        h("div", { class: "rt-name-row" }, tileSlot, h("div", { class: "field" }, h("label", { for: "rt-name" }, t("rtName")), nameInp)),
        h("div", { class: "field" }, h("label", { for: "rt-dest" }, t("rtDest")), destSel),
        h("div", { class: "field" }, h("span", { class: "lbl" }, t("rtConds")), list),
        err,
        h("details", { class: "more", open: manual }, moreHead(t("pkManual"), t("pkManualHint")),
          h("div", { class: "rt-add" },
            h("div", { class: "field grow" }, h("label", { for: "rt-val" }, t("rtCondValue")), valInp, dl),
            h("div", { class: "field" }, h("label", { for: "rt-kind" }, t("rtKind")), kindSel),
            h("button", { type: "button", class: "btn btn-secondary", onclick: addConds }, icon("plus", 16), t("rtCondAdd")))),
        h("details", { class: "more", open: narrowed }, moreHead(t("pkScope"), t("pkScopeHint")),
          h("div", { class: "rt-scope" },
            scMixed && h("p", { class: "hint" }, t("rtScopeMixed")),
            h("div", { class: "rt-scope-head" }, h("span", { class: "row-t" }, t("rtScopeAll")), allSw),
            devBox,
            h("div", { class: "rt-scope-extra" },
              h("div", { class: "field" }, h("label", { for: "rt-ports" }, t("rtPorts")), portsInp, h("div", { class: "hint" }, t("rtPortsHint"))),
              h("div", { class: "field" }, h("label", { for: "rt-net" }, t("rtNet")), netSel)),
            h("p", { class: "hint" }, t("rtScopeNote")))))),
    h("footer", { class: "actions" },
      h("button", { type: "button", class: "btn btn-secondary", onclick: close }, t("rtCancel")),
      h("button", { type: "submit", class: "btn btn-primary" }, icon("check", 16), t("rtDone")))));
  document.body.append(dlg);
  openSource(); drawTile(); drawDevs();
  dlg.showModal();
  if (window.matchMedia("(pointer: fine)").matches) (isNew ? find : nameInp).focus();
}

// Номер сохранения: ответ фонового GET, начатого до сохранения, устарел и страницу не трогает.
let polGen = 0;
const rtDialogOpen = () => !!document.querySelector("dialog.rt-dialog[open]");

/* ---------- внешние BGP-серверы ---------- */
// Что означают метки (community) известных серверов: по их документации.
const BGP_LISTS = {
  "65432-100": ["Подсети", "Subnets"], "65432-200": ["Отдельные IP, укрупнённые", "Single IPs, summarized"], "65432-400": ["Адреса Google", "Google addresses"], "65432-500": ["Список сообщества", "Community list"],
  "65444-100": ["Заблокировано в России, до /23", "Blocked in Russia, up to /23"], "65444-101": ["Заблокировано в России, до /24", "Blocked in Russia, up to /24"], "65444-102": ["Заблокировано в России, до /25", "Blocked in Russia, up to /25"],
  "65444-103": ["Заблокировано в России, до /26", "Blocked in Russia, up to /26"], "65444-104": ["Заблокировано в России, до /27", "Blocked in Russia, up to /27"], "65444-105": ["Заблокировано в России, до /28", "Blocked in Russia, up to /28"],
  "65444-106": ["Заблокировано в России, до /29", "Blocked in Russia, up to /29"], "65444-107": ["Заблокировано в России, до /30", "Blocked in Russia, up to /30"], "65444-110": ["Заблокировано Роскомнадзором напрямую", "Blocked directly by the regulator"],
  "65444-200": ["Заблокировано в России, без укрупнения", "Blocked in Russia, not summarized"], "65444-210": ["Роскомнадзор напрямую, без укрупнения", "By the regulator, not summarized"], "65444-600": ["Заблокировано в Украине", "Blocked in Ukraine"],
  "65444-700": ["Сети Meta (Instagram, Facebook)", "Meta networks (Instagram, Facebook)"], "65444-710": ["Сети Twitter", "Twitter networks"], "65444-900": ["Сети всех стран", "Networks of all countries"],
};
const bgpListName = (tag) => (tag === "all" ? t("bgpAll") : BGP_LISTS[tag] ? BGP_LISTS[tag][lang === "en" ? 1 : 0] : t("bgpMark", { tag: tag.replace(/-/g, ":") }));
const bgpFeed = (id) => ((S.bgp && S.bgp.feeds) || []).find((x) => x.id === id);
function bgpTagName(v) { const i = v.indexOf(":"), f = bgpFeed(v.slice(0, i)); const l = v.slice(i + 1); return l === "all" ? (f ? f.name : v.slice(0, i)) : bgpListName(l); }
async function loadBGP(quiet) {
  try { S.bgp = await api("GET", "/api/bgp"); } catch (e) { if (!quiet) { say("error", e.message); renderFlash(); } return; }
  if (!keepDraft(S.bgpEdit)) S.bgpEdit = S.bgp.feeds.map((x) => ({ ...x }));
  const tab = onPage("lists") && S.route.tab === "bgp";
  if ((tab || onPage("policy")) && !S.dirty && !S.busy && !interacting()) renderMain();
  if (tab) { clearTimeout(S.bgpTimer); S.bgpTimer = setTimeout(() => { if (onPage("lists") && S.route.tab === "bgp") loadBGP(true); }, 5000); }
}
const bgpBody = (x) => ({ id: x.id, name: x.name, addr: x.addr, remote_as: x.remote_as, local_as: x.local_as, via: x.via, limit: x.limit, off: !!x.off, pass: x.pass || "", drop_pass: !!x.drop_pass });
async function saveBGP() {
  await act(async () => {
    S.bgp = await api("PUT", "/api/bgp", { feeds: S.bgpEdit.map(bgpBody) });
    S.bgpEdit = S.bgp.feeds.map((x) => ({ ...x })); S.bgpCheck = null;
  }, t("bgpSaved"));
  if (!S.dirty) loadBGP(true);
}
function listsBGP() {
  if (!S.bgp || !S.bgpEdit) { loadBGP(); return h("div", { class: "loading" }, t("loading")); }
  const ed = S.bgpEdit, presets = S.bgp.presets || [], stats = S.bgp.bgp_status || [], dirty = () => { S.dirty = true; S.bgpCheck = null; };
  const add = () => {
    const p = presets.find((x) => !ed.some((y) => y.id === x.id)), n = p ? 0 : Array.from({ length: 99 }, (_, i) => i + 1).find((i) => !ed.some((y) => y.id === "bgp" + i));
    ed.push(p ? { id: p.id, name: p.name, addr: p.addr, remote_as: p.remote_as, local_as: 64999, via: "vpn", limit: 50000, fresh: true } : { id: "bgp" + n, name: "", addr: "", remote_as: 0, local_as: 64999, via: "vpn", limit: 50000, fresh: true });
    S.bgpSel = ed.length - 1; dirty(); renderMain();
    const el = document.getElementById("bgp-preset"); if (el) { el.scrollIntoView({ block: "center" }); el.focus({ preventScroll: true }); }
  };
  const addB = h("button", { class: "btn btn-secondary", type: "button", disabled: ed.length >= 8, onclick: add }, icon("plus", 16), t("bgpAdd"));
  const line = (x, i) => {
    const st = (!x.fresh && stats.find((y) => y.id === x.id)) || { state: "idle", lists: [] }, when = (iso) => (iso ? fmtAgo(Math.floor(new Date(iso).getTime() / 1000)) : "—");
    const pill = x.fresh ? ["pill-idle", t("bgpNew")] : x.off ? ["pill-idle", t("bgpOff")] : [{ established: "pill-on", error: "pill-off", connecting: "pill-warn" }[st.state] || "pill-idle", t("rosBgp_" + st.state)];
    const facts = [[t("bgpNets"), fmtNum(st.routes || 0)], [t("bgpLists"), fmtNum((st.lists || []).length)], [t("geoUsed"), fmtNum(x.used || 0)], [t("bgpChanged"), when(st.changed_at)], [t("bgpSince"), when(st.since)]];
    return h("li", { class: "src-row" },
      h("div", { class: "src-main" }, h("div", { class: "src-name" }, h("b", {}, x.name || x.addr || t("dnsOwn")), h("span", { class: "pill " + pill[0] }, pill[1])),
        h("div", { class: "sub mono" }, [x.addr || "—", "AS " + (x.remote_as || "—"), t("bgpVia_" + (st.via && st.state === "established" ? st.via : x.via))].join(" · ")),
        !x.off && st.last_error && h("div", { class: "src-err", role: "alert" }, st.last_error + (st.routes ? ". " + t("bgpKept") : "")),
        !!st.dropped && h("div", { class: "src-err" }, t("bgpDropped", { n: fmtNum(st.dropped) })), !!st.refused && h("div", { class: "sub" }, t("bgpRefused", { n: fmtNum(st.refused) }))),
      !x.fresh && h("dl", { class: "src-facts" }, facts.map(([k, v]) => h("div", {}, h("dt", {}, k), h("dd", {}, v)))),
      h("div", { class: "actions src-act" }, h("button", { type: "button", class: "btn btn-secondary btn-small", "aria-expanded": String(S.bgpSel === i), onclick: () => { S.bgpSel = S.bgpSel === i ? null : i; renderMain(); } }, t(S.bgpSel === i ? "bgpClose" : "bgpEdit")),
        h("button", { type: "button", class: "icon-btn", title: x.used ? t("bgpInRules") : t("delete"), "aria-label": t("delete") + ": " + (x.name || x.addr), disabled: !!x.used, onclick: () => { ed.splice(i, 1); S.bgpSel = null; dirty(); renderMain(); } }, icon("trash", 16))));
  };
  const form = () => {
    const x = ed[S.bgpSel], c = S.bgpCheck || {}, pre = presets.find((p) => p.id === x.id);
    const inp = (id, key, o) => h("input", { id: "bgp-" + id, type: (o && o.type) || "text", class: "mono", value: x[key] == null || x[key] === 0 ? "" : String(x[key]), placeholder: (o && o.ph) || "", spellcheck: "false", autocomplete: "off", inputmode: o && o.num ? "numeric" : null,
      oninput: (e) => { x[key] = o && o.num ? parseInt(e.target.value, 10) || 0 : e.target.value; dirty(); } });
    const check = async () => {
      S.bgpCheck = { busy: true }; renderMain();
      try { S.bgpCheck = await api("POST", "/api/bgp/check", bgpBody(x)); } catch (e) { S.bgpCheck = { error: e.message }; }
      if (onPage("lists")) renderMain();
    };
    return panel({ title: x.name || t("dnsOwn"), hint: t("bgpFormHint"), actions: [c.busy ? h("span", { class: "pill pill-idle" }, t("dnsChecking")) : c.via ? h("span", { class: "pill pill-on" }, t("bgpCheckOK", { via: t("bgpVia_" + c.via) })) : c.error && h("span", { class: "pill pill-warn" }, t("dnsSilent")),
      h("button", { class: "btn btn-secondary", type: "button", disabled: c.busy || !x.addr, onclick: check }, t("dnsCheck"))] },
    c.error && note("warn", c.error),
    rows(null,
      x.fresh && row("bgp-preset", t("dnsServer"), null, h("select", { id: "bgp-preset", onchange: (e) => {
        const p = presets.find((y) => y.id === e.target.value), n = Array.from({ length: 99 }, (_, i) => i + 1).find((i) => !ed.some((y) => y.id === "bgp" + i));
        Object.assign(x, p ? { id: p.id, name: p.name, addr: p.addr, remote_as: p.remote_as } : { id: "bgp" + n, name: "", addr: "", remote_as: 0 }); dirty(); renderMain(); } },
      presets.filter((p) => p.id === x.id || !ed.some((y) => y.id === p.id)).map((p) => h("option", { value: p.id, selected: p.id === x.id }, p.name)), h("option", { value: "own", selected: !pre }, t("dnsOwn")))),
      row("bgp-name", t("rtName"), null, inp("name", "name")),
      row("bgp-addr", t("dnsOwnAddr"), t("bgpAddrHint"), inp("addr", "addr", { ph: "45.154.73.71" })), row("bgp-ras", t("bgpRemoteAS"), null, inp("ras", "remote_as", { num: true })),
      row("bgp-las", t("rosLocalAS"), t("bgpLocalHint"), inp("las", "local_as", { num: true })),
      row("bgp-via", t("bgpVia"), t("bgpViaHint"), h("select", { id: "bgp-via", onchange: (e) => { x.via = e.target.value; dirty(); } }, ["vpn", "direct", "auto"].map((v) => h("option", { value: v, selected: x.via === v }, t("bgpViaOpt_" + v))))),
      row("bgp-pass", t("bgpPass"), t("bgpPassHint"), inp("pass", "pass", { type: "password", ph: x.pass_set ? t("rosPassKept") : t("bgpPassNone") })),
      x.pass_set && row("bgp-drop", t("bgpPassDrop"), null, sw("bgp-drop", x.drop_pass, (on) => { x.drop_pass = on; dirty(); })),
      row("bgp-limit", t("rosLimit"), t("bgpLimitHint"), inp("limit", "limit", { num: true })),
      row("bgp-on", t("bgpOn"), null, sw("bgp-on", !x.off, (on) => { x.off = !on; dirty(); }))));
  };
  return h("div", { class: "stack" }, !(S.pol && S.pol.gateway) && note("warn", t("bgpNoGateway")),
    panel({ title: t("bgpTitle"), hint: t("bgpHint"), actions: ed.length > 0 && addB },
      ed.length ? h("ul", { class: "src-list" }, ed.map(line)) : h("div", { class: "empty" }, icon("route", 28), h("strong", {}, t("bgpEmpty")), h("p", {}, t("bgpEmptyHint")), addB)),
    S.bgpSel != null && ed[S.bgpSel] && form());
}

async function loadPolicy(quiet) {
  const first = !S.polEdit, gen = polGen;
  try {
    const v = await api("GET", "/api/policy");
    if (first || !S.grp) try { S.grp = await api("GET", "/api/groups"); } catch (_) { /* группы нужны только для списка «Куда» */ }
    if (first || !S.dev) try { S.dev = await api("GET", "/api/devices"); } catch (_) { /* устройства нужны только для правил по устройствам */ }
    // дальше без ожиданий: черновик и страница меняются вместе
    if (gen !== polGen) return;
    S.pol = v;
    if (!keepDraft(S.polEdit)) { S.polEdit = { ...S.pol.settings }; rtReset(); }
    if (S.importRules != null && S.route.page === "policy") {
      // правила из файла (меню «⋯» → «Импорт»): в редактор, сохраняет человек
      S.polEdit.rules = S.importRules; S.importRules = null; rtReset(); S.dirty = true;
      say("ok", t("toolImported")); renderMain();
    }
  } catch (e) {
    if (!quiet) { say("error", e.message); renderFlash(); }
  }
  if (onPage("policy", "lists", "start", "backup") && !S.dirty && !S.busy && !interacting()) renderMain();
  if (S.pol && S.pol.geo_busy && onPage("policy", "lists")) { clearTimeout(S.geoTimer); S.geoTimer = setTimeout(() => { if (!S.busy && !S.dirty) loadPolicy(true); }, 1500); }
}

/* ---------- журнал ---------- */
// Записи приходят порциями после последнего номера; список перерисовывается отдельно от
// страницы, чтобы поиск и прокрутка не сбивались при каждом опросе.
const LOG_KEEP = 3000, LOG_SHOW = 800;
function logState() {
  if (!S.log) S.log = { entries: [], last: 0, level: "all", q: "", follow: true, loaded: false };
  return S.log;
}
async function loadLog(quiet) {
  const L = logState();
  if (L.busy) return; // опрос и переход на страницу не должны забрать одну порцию дважды
  L.busy = true;
  let r;
  try { r = await api("GET", "/api/log?after=" + L.last); } catch (e) { if (!quiet) { say("error", e.message); renderFlash(); } return; } finally { L.busy = false; }
  if (r.last < L.last) { L.entries = []; L.last = 0; return loadLog(quiet); } // контейнер перезапустился
  const first = !L.loaded;
  L.loaded = true;
  const fresh = r.entries.filter((e) => e.seq > L.last);
  if (fresh.length) L.entries = L.entries.concat(fresh).slice(-LOG_KEEP);
  L.last = Math.max(L.last, r.last);
  r.entries = fresh;
  if (S.route.page !== "log") return;
  if (first || !document.getElementById("log-list")) renderMain();
  else if (r.entries.length) logDraw();
}
const logMatch = (e, L) => (L.level === "all" || (L.level === "warn" ? e.level !== "info" : e.level === "error")) &&
  (!L.q || e.text.toLowerCase().includes(L.q.toLowerCase()));
function logTimeText(iso) {
  const d = new Date(iso), now = new Date();
  const p = (n) => String(n).padStart(2, "0");
  const time = p(d.getHours()) + ":" + p(d.getMinutes()) + ":" + p(d.getSeconds());
  return d.toDateString() === now.toDateString() ? time : p(d.getDate()) + "." + p(d.getMonth() + 1) + " " + time;
}
function logDraw() {
  const L = logState(), box = document.getElementById("log-list"), cnt = document.getElementById("log-count");
  if (!box) return;
  const all = L.entries.filter((e) => logMatch(e, L));
  const shown = all.slice(-LOG_SHOW);
  const atBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 40;
  box.replaceChildren(...(shown.length ? shown.map((e) => h("div", { class: "log-row lvl-" + e.level },
    h("span", { class: "log-time mono", title: new Date(e.t).toLocaleString() }, logTimeText(e.t)),
    h("span", { class: "log-lvl" }, t("logLevel_" + e.level)),
    h("span", { class: "log-text mono" }, e.text)))
    : [h("p", { class: "hint log-empty" }, t(L.entries.length ? "logNoMatch" : "logEmpty"))]));
  if (cnt) cnt.textContent = all.length > shown.length ? t("logShown", { n: shown.length, all: all.length }) : "";
  if (L.follow && (atBottom || !box.dataset.drawn)) box.scrollTop = box.scrollHeight;
  box.dataset.drawn = "1";
}
function pageLog() {
  const L = logState();
  if (!L.loaded) { loadLog(true); return loadingPage("log"); }
  const chip = (key, label) => h("button", { class: "filter-chip", type: "button", "aria-pressed": String(L.level === key),
    onclick: () => { L.level = key; for (const b of document.querySelectorAll("#log-levels .filter-chip")) b.setAttribute("aria-pressed", String(b.dataset.k === key)); logDraw(); }, "data-k": key }, label);
  const page = h("div", {}, sectionHead("log"),
    panel({ cls: "log-card", hint: t("logSub"), actions: h("a", { class: "btn btn-secondary", href: "/api/log/download", download: "" }, icon("download", 16), t("logDownload")) },
      h("div", { class: "toolbar" },
        h("div", { class: "filter-chips", id: "log-levels", role: "group", "aria-label": t("logLevel") },
          chip("all", t("logAll")), chip("warn", t("logWarn")), chip("error", t("logErr"))),
        h("label", { class: "search" }, icon("search", 16),
          h("input", { type: "search", value: L.q, placeholder: t("logSearch"), "aria-label": t("logSearch"), "data-nodirty": "", spellcheck: "false",
            oninput: (e) => { L.q = e.target.value; logDraw(); } })),
        h("label", { class: "inline-field" }, h("span", {}, t("logFollow")), sw("log-follow", L.follow, (on) => { L.follow = on; if (on) logDraw(); }, { "data-nodirty": "" }))),
      h("div", { class: "log-list", id: "log-list", role: "log", "aria-live": "polite", tabindex: "0" }),
      h("div", { class: "hint log-count", id: "log-count" })));
  setTimeout(logDraw, 0);
  return page;
}

/* ---------- разбор маршрута ---------- */
// Разбор маршрута: действительный выход и шаги к решению (ответ /api/policy/test).
function traceView(r) {
  const x = r.exit || {}, name = x.name || t("exNone");
  const exit = { direct: t("exDirect"), drop: t("exDrop"), tunnel: t("exTunnel", { name }), group: t("exGroup", { name }), blocked: t("exBlocked", { name }), no_tunnel: t("exNoTunnel", { name }) }[x.kind];
  const text = (s2) => ({
    off: () => t("trOff"), name: () => t("trName", { v: s2.by }), skipped: () => t("trSkipped", { n: s2.n }),
    scope: () => (s2.hit ? t("trScopeYes", { scope: s2.scope, by: s2.by }) : t("trScopeNo", { scope: s2.scope })),
    learned: () => t("trLearned", { by: s2.by }), general: () => (s2.hit ? t("trGeneralYes", { by: s2.by }) : t("trGeneralNo", { n: s2.n || 0 })), default: () => t("trDefault"),
  }[s2.kind] || (() => s2.kind))();
  return h("div", { class: "trace" },
    exit && h("p", { class: "trace-exit" + (x.kind === "blocked" || x.kind === "no_tunnel" ? " bad" : "") }, exit, x.primary && x.name ? " (" + t("exPrimary") + ")" : "", x.route ? h("span", { class: "mono muted" }, " " + x.route) : null),
    h("div", { class: "eb" }, t("trTitle")),
    h("ol", {}, (r.steps || []).map((s2) => h("li", { class: s2.hit ? "hit" : null }, text(s2), s2.line ? h("span", { class: "muted" }, " · " + t("trLine", { n: s2.line })) : null))));
}

function pagePolicy() {
  if (!S.pol || !S.polEdit) { loadPolicy(); return loadingPage("policy"); }
  if (!S.rt) rtReset();
  const v = S.pol, st = v.stats || {}, ed = S.polEdit, R = S.rt, dirty = rtDirty;
  const actName = (a) => (a ? t("polAct_" + String(a).toLowerCase()) : "—");
  const search = h("input", { id: "rt-q", type: "search", "data-keep": "", "data-nodirty": "", placeholder: t("rtSearch"), "aria-label": t("rtSearch"), autocomplete: "off", value: R.q,
    oninput: (e) => { R.q = e.target.value; rtDraw(); clearTimeout(rtSayTimer); rtSayTimer = setTimeout(() => announce(t("shownOf", { n: rtEls.list.querySelectorAll(".rt-row").length, m: RULES.blocks(R.model).length })), 500); } });
  rtEls.chips = h("div", { class: "filter-chips", role: "group", "aria-label": t("rtSearch") });
  rtEls.notes = h("div", { class: "rt-notes" });
  rtEls.cover = h("div", { class: "rt-cover" });
  rtEls.list = h("ol", { class: "rt-list", role: "list" });
  const area = h("textarea", { id: "pol-rules", spellcheck: "false", "aria-label": t("rtAdv"), placeholder: "#@ YouTube | youtube\nPROXY geosite:youtube\n\nDIRECT geoip:ru\nPROXY@awg1 domain:example.com\nDROP keyword:ads",
    oninput: (e) => { ed.rules = e.target.value; dirty(); }, onchange: () => { R.model = RULES.parse(ed.rules || ""); rtDraw(); } }, ed.rules || "");
  const file = h("input", { type: "file", accept: ".txt,.list,.conf,text/plain", class: "sr-only", id: "tool-import", "data-nodirty": "",
    onchange: async (e) => {
      const f = e.target.files[0]; if (!f) return;
      if (f.size > 64 * 1024) { say("error", t("toolTooBig")); renderFlash(); return; }
      S.importRules = await f.text(); loadPolicy(true);
    } });
  const some = RULES.blocks(R.model).length > 0;
  const page = h("div", { class: "stack" }, sectionHead("policy"),
    !v.gateway && note("warn", t("polNoGateway")), st.last_error && note("error", st.last_error), v.geo_busy && note("info", t("geoBusyNote")), rosOver(v.router),
    factStrip([[t("ovRulesT"), String(st.rules || 0)], [t("cnRoutes"), String(st.routes || 0)], [t("polLearned"), String(st.learned || 0)], [t("polQueries"), v.dns ? String(st.queries || 0) : t("netOff")]]),
    panel({ hint: t("polSub"), actions: [
      dots(t("moreActions"), [h("a", { href: "/api/policy/export", download: "" }, icon("download", 16), t("toolExport")), h("button", { type: "button", onclick: (e) => { e.currentTarget.closest("details").open = false; file.click(); } }, icon("upload", 16), t("toolImport"))]), file,
      some && h("button", { id: "rt-add-btn", class: "btn btn-primary", type: "button", onclick: () => rtDialog(null) }, icon("plus", 16), t("rtAdd"))] },
      rows(null, row("pol-on", t("polEnable"), t("polEnableHint"), sw("pol-on", ed.enabled, (on) => { ed.enabled = on; dirty(); })),
        row("pol-def", t("polDefault"), t("polDefaultHint"), h("select", { id: "pol-def", "data-keep": "", onchange: (e) => { ed.default_action = e.target.value; dirty(); } },
          ["proxy", "direct"].map((o) => h("option", { value: o, selected: ed.default_action === o }, actName(o)))))),
      some && h("div", { class: "toolbar" }, rtEls.chips, h("label", { class: "search" }, icon("search", 16), search)),
      rtEls.notes,
      some && h("div", { class: "rt-head", "aria-hidden": "true" }, h("span", {}), h("span", {}, t("rtColService")), h("span", {}, t("rtColConds")), h("span", {}, t("rtColDevices")), h("span", {}, t("rtColDest")), h("span", {}, t("rtColOn")), h("span", {})),
      rtEls.list, rtEls.cover,
      some && h("p", { class: "hint" }, t("rtOrderHint")),
      h("details", { class: "more rt-adv", open: R.adv, ontoggle: (e) => { R.adv = e.currentTarget.open; } }, moreHead(t("rtAdv"), t("rtAdvHint")),
        h("div", { class: "field" }, area, h("div", { class: "hint" }, t("polRulesHint"))))),
    savebar(rtSave, rtRevert));
  rtDraw();
  return page;
}

/* ---------- списки и DNS ---------- */
function pageLists(r) {
  if (!S.pol || !S.polEdit) { loadPolicy(); return loadingPage("lists"); }
  if (!S.rt) rtReset();
  const v = S.pol, ed = S.polEdit, g = v.geo || {};
  if (!S.extraEdit) S.extraEdit = (ed.geo_extra || []).map((x) => ({ ...x }));
  const ex = S.extraEdit, dirty = () => { S.dirty = true; };
  const reset = () => { S.polEdit = { ...S.pol.settings }; S.extraEdit = null; rtReset(); };
  // Скачивание идёт в фоне: сохранение его не ждёт, состояние видно у каждого источника.
  const save = () => act(async () => {
    const extra = ex.map((x) => ({ tag: String(x.tag || "").trim().toLowerCase(), url: String(x.url || "").trim(), kind: x.kind }));
    const old = S.pol.settings, urls = old.geosite_url !== ed.geosite_url || old.geoip_url !== ed.geoip_url || !!old.geo_keep_full !== !!ed.geo_keep_full || JSON.stringify((old.geo_extra || []).map((x) => [x.tag, x.url, x.kind])) !== JSON.stringify(extra.map((x) => [x.tag, x.url, x.kind]));
    polGen++;
    try { S.pol = await api("PUT", "/api/policy", { ...ed, geo_extra: extra, geo_update_hours: parseInt(ed.geo_update_hours, 10) || 0 }); } catch (e) { throw new Error(e.data && e.data.errors ? e.data.errors.join(" · ") : e.message); }
    if (urls) S.pol = await api("POST", "/api/geo/update");
    reset();
  }, t(r.tab === "dns" ? "dnsSaved" : "polSaved"));
  const text = (id, key, ph) => h("input", { id, type: "text", class: "mono", value: ed[key] || "", spellcheck: "false", placeholder: ph || "", oninput: (e) => { ed[key] = e.target.value; dirty(); } });
  const body = { geo: () => listsGeo(ed, v, dirty, text), extra: () => listsExtra(ex, v, dirty),
    bgp: () => listsBGP(), dns: () => listsDNS(ed, v, dirty) }[r.tab](), bgp = r.tab === "bgp";
  return h("div", { class: "stack" }, sectionHead("lists"),
    h("form", { onsubmit: (e) => { e.preventDefault(); if (bgp) saveBGP(); else save(); } }, railed(t("tabLists"), [["#/lists/geo", "layers", t("polGeoTitle"), r.tab === "geo", (v.geo_sources || []).some((x) => x.error) || (g.missing && g.missing.length && !v.geo_busy) ? "warn" : ""], ["#/lists/extra", "plus", t("extraNav"), r.tab === "extra"], ["#/lists/bgp", "route", t("bgpTitle"), bgp, ((S.bgp && S.bgp.bgp_status) || []).some((x) => x.state === "error") ? "warn" : ""], ["#/lists/dns", "link", "DNS", r.tab === "dns"]], body)),
    bgp ? savebar(saveBGP, revertPage(() => { S.bgpEdit = null; S.bgpSel = null; S.bgpCheck = null; loadBGP(true); })) : savebar(() => save(), revertPage(reset)));
}
// «34 из 97 МБ» или «34 МБ», если сервер не назвал размер.
const geoProgress = (x) => (x.total ? t("geoGotOf", { a: fmtMB(x.got || 0), b: fmtMB(x.total) }) : t("geoGot", { a: fmtMB(x.got || 0) }));
const fmtMB = (n) => (n < 10485760 ? (n / 1048576).toLocaleString(lang === "en" ? "en-US" : "ru-RU", { maximumFractionDigits: 1 }) : fmtNum(Math.round(n / 1048576)));
// Каждый источник живёт сам по себе: свои файлы, своё состояние, своя кнопка.
function listsGeo(ed, v, dirty, text) {
  const g = v.geo || {}, def = geoDefault(), saved = !S.dirty;
  const upd = (tag) => act(async () => { S.pol = await api("POST", "/api/geo/update", { tag }); }, t("geoStarted"));
  const del = (tag) => act(async () => { S.pol = await api("DELETE", "/api/geo/source/" + tag); }, t("geoRemoved", { name: geoName(tag) }));
  const setDefault = (k) => {
    if (k === def) return;
    if (def) nameTags(def);
    const f = GEO_SRC[k] ? GEO_SRC[k].files : ["", ""];
    ed.geosite_url = f[0]; ed.geoip_url = f[1];
    dirty(); renderMain(); const el = document.getElementById("pol-def-src"); if (el) el.focus();
  };
  const cats = (f) => (!f || !f.present ? "—" : f.compact ? t("geoKept", { kept: f.kept || 0, total: f.total || 0 }) : t("geoWhole"));
  const row1 = (x) => {
    const have = [x.geosite, x.geoip].filter((f) => f && f.present), date = have.map((f) => f.updated).sort()[0], about = GEO_SRC[x.tag];
    const pill = x.busy ? ["pill-warn", "geoBusy"] : x.error ? ["pill-off", "geoFail"] : have.length ? ["pill-on", "geoReady"] : ["pill-idle", "geoIdle"];
    return h("li", { class: "src-row" },
      h("div", { class: "src-main" }, h("div", { class: "src-name" }, h("b", {}, geoName(x.tag)), h("span", { class: "pill " + pill[0] }, t(pill[1])), x.default && h("span", { class: "pill pill-idle" }, t("geoDef"))),
        h("div", { class: "sub" }, t("geoAbout_" + (x.tag || "custom")), about && [" · ", h("a", { href: about.url, target: "_blank", rel: "noreferrer noopener" }, about.url.replace("https://", ""))]),
        x.busy && h("div", { class: "src-load", role: "status" }, x.total > 0 && h("div", { class: "sub-bar" }, h("span", { class: "sub-bar-fill w-" + Math.min(100, Math.floor((100 * (x.got || 0)) / x.total / 5) * 5) })), h("small", {}, t("geoGotLine", { p: geoProgress(x) }))),
        !x.busy && x.error && h("div", { class: "src-err", role: "alert" }, x.error + "." + (x.retry_at ? " " + t("geoRetryAt", { time: new Date(x.retry_at).toLocaleTimeString(lang === "en" ? "en-GB" : "ru-RU", { hour: "2-digit", minute: "2-digit" }) }) : ""))),
      h("dl", { class: "src-facts" }, [[t("geoUsed"), fmtNum(x.used)], [t("geoCatSite"), cats(x.geosite)], [t("geoCatIp"), cats(x.geoip)], [t("polGeoSize"), have.length ? fmtBytes(have.reduce((n, f) => n + f.size, 0)) : "—"], [t("polGeoDate"), date ? fmtDate(date) : "—"]].map(([k, val]) => h("div", {}, h("dt", {}, k), h("dd", {}, val)))),
      h("div", { class: "actions src-act" },
        h("button", { type: "button", class: "btn btn-secondary btn-small", disabled: S.busy || x.busy || !saved, onclick: () => upd(x.tag) }, icon(have.length ? "restart" : "download", 16), t(have.length ? "geoUpd" : "geoGet")),
        have.length > 0 && !x.used && !x.default && h("button", { type: "button", class: "icon-btn", title: t("geoDrop"), "aria-label": t("geoDrop") + ": " + geoName(x.tag), disabled: S.busy || x.busy || !saved, onclick: () => del(x.tag) }, icon("trash", 16))));
  };
  return h("div", { class: "stack" },
    panel({ title: t("rtPresetLabel"), hint: t("geoIndep") },
      g.missing && g.missing.length > 0 && !v.geo_busy && note("warn", t("polGeoMissing") + ": " + g.missing.join(", ")),
      h("ul", { class: "src-list" }, (v.geo_sources || []).map(row1))),
    panel({ title: t("geoOptions") }, rows(null,
      row("pol-upd", t("polGeoEvery1"), t("polGeoEveryHint"), unit(h("input", { id: "pol-upd", type: "number", min: "0", max: "720", value: String(ed.geo_update_hours ?? 24), oninput: (e) => { ed.geo_update_hours = e.target.value; dirty(); } }), t("uHours"))),
      row("pol-full", t("polGeoKeepFull"), t("polGeoKeepFullHint"), sw("pol-full", ed.geo_keep_full, (on) => { ed.geo_keep_full = on; dirty(); })),
      row("pol-def-src", t("geoDefSrc"), t("geoDefSrcHint"), h("select", { id: "pol-def-src", onchange: (e) => setDefault(e.target.value) }, Object.keys(GEO_SRC).concat("").map((k) => h("option", { value: k, selected: k === def }, geoName(k))))),
      def === "" && row("pol-gs", "geosite.dat", t("geoWhatSite"), text("pol-gs", "geosite_url", "https://…/geosite.dat")), def === "" && row("pol-gi", "geoip.dat", t("geoWhatIp"), text("pol-gi", "geoip_url", "https://…/geoip.dat")))));
}
/* DNS: у каждого пути (через VPN, мимо VPN) сервер, шифрование и запасной. На сервере это одна строка
   (proxy_dns, direct_dns); здесь она раскладывается по полям и собирается обратно. */
const dnsForms = new WeakMap(); // правка политики -> поля обеих панелей
const dnsList = (str) => String(str || "").split(/[\s,;]+/).filter(Boolean);
const dnsEnc = (x) => (/^https:/i.test(x) ? "doh" : /^tls:/i.test(x) ? "dot" : "plain");
const dnsHost = (x) => { const m = /^(?:https|tls):\/\/(\[[^\]]+\]|[^/:#?]+)/i.exec(x || ""); return m ? m[1].toLowerCase() : ""; };
const dnsNamed = (host) => !!host && host[0] !== "[" && !/^\d+(\.\d+){3}$/.test(host);
const dnsName = (p) => (p.id === "yandex" && lang === "ru" ? "Яндекс" : p.name);
function dnsParse(str, provs) {
  const of = (x) => provs.find((p) => p[dnsEnc(x)] === x || p.plain + ":53" === x);
  const l = dnsList(str), first = l.length ? of(l[0]) : null, last = l.length > 1 ? of(l[l.length - 1]) : null;
  const back = last && dnsEnc(l[l.length - 1]) === dnsEnc(l[0]) ? last.id : "";
  if (first && (l.length === 1 || (l.length === 2 && back))) return { id: first.id, enc: dnsEnc(l[0]), back, text: "", pin: "" };
  const own = back ? l.slice(0, -1) : l, cut = own.length === 1 ? own[0].split("#sha256=") : [own.join(", "), ""];
  return { id: "own", enc: dnsEnc(own[0] || ""), back, text: cut[0], pin: cut[1] || "" };
}
function dnsCompose(f, provs) {
  const p = provs.find((x) => x.id === f.id), b = provs.find((x) => x.id === f.back), enc = p ? f.enc : dnsEnc(f.text.trim());
  const main = p ? p[enc] : f.text.trim() + (f.pin.trim() && enc !== "plain" ? "#sha256=" + f.pin.replace(/[\s:]/g, "") : "");
  return [main, b && b[enc] !== main ? b[enc] : ""].filter(Boolean).join(", ");
}
function listsDNS(ed, v, dirty) {
  const provs = v.dns_providers || [], hosts = ed.dns_hosts || (ed.dns_hosts = []);
  let forms = dnsForms.get(ed);
  if (!forms) dnsForms.set(ed, forms = { proxy: dnsParse(ed.proxy_dns, provs), direct: dnsParse(ed.direct_dns, provs) });
  const checks = S.dnsCheck || (S.dnsCheck = {}), used = new Map();
  const opt = (value, label, cur) => h("option", { value, selected: value === cur }, label);
  const path = (key, title, hint) => {
    const f = forms[key], id = "dns-" + key, p = provs.find((x) => x.id === f.id), enc = p ? f.enc : dnsEnc(f.text.trim());
    const put = (draw) => { ed[key + "_dns"] = dnsCompose(f, provs); dirty(); if (draw) renderMain(); };
    const servers = dnsList(ed[key + "_dns"]), host = p ? "" : dnsHost(f.text.trim());
    for (const x of servers) { const q = provs.find((y) => y.doh === x || y.dot === x); if (q) used.set(dnsHost(x), q); }
    // последний ответ: проверка кнопкой, если она была для этих же серверов, иначе — из работы
    const c = checks[key] && checks[key].servers === ed[key + "_dns"] ? checks[key] : null, norm = (x) => (dnsEnc(x) === "plain" && !/:\d+$/.test(x) ? x + ":53" : x);
    const st = servers.map((x, i) => (c && c.list ? c.list[i] : ((v.dns_status || {})[key] || []).find((y) => y.server === norm(x))));
    const label = (i) => { const q = provs.find((y) => [y.plain, y.doh, y.dot].includes(servers[i])); return q ? dnsName(q) : servers[i].split("#")[0]; };
    const run = async () => {
      const now = checks[key] = { servers: ed[key + "_dns"], busy: true };
      renderMain();
      try { now.list = (await api("POST", "/api/dns/check", { path: key, servers: now.servers, hosts: hosts.filter((x) => x.name && x.ips) })).dns_status[key]; } catch (e) { now.error = e.message; }
      now.busy = false;
      if (onPage("lists")) renderMain();
    };
    const m = st[0], pill = c && c.busy ? h("span", { class: "pill pill-idle" }, t("dnsChecking")) : m && h("span", { class: "pill " + (m.ok ? "pill-on" : "pill-warn") }, m.ok ? t("dnsAnswers", { ms: m.ms }) : t("dnsSilent"));
    const known = host && (hosts.find((x) => x.name === host) || {}).ips, setIP = (val) => { const e = hosts.find((x) => x.name === host); if (e) e.ips = val; else hosts.push({ name: host, ips: val }); dirty(); };
    return panel({ title, hint, actions: [pill, h("button", { class: "btn btn-secondary", type: "button", disabled: !v.dns || !servers.length || (c && c.busy), onclick: run }, t("dnsCheck"))] },
      c && c.error && note("warn", c.error),
      st.map((x, i) => x && !x.ok && note("warn", h("span", {}, h("b", {}, label(i)), ": " + x.error, x.fingerprint && h("span", { class: "sub mono dns-fp" }, t("dnsFp") + " " + x.fingerprint)))),
      rows(null,
        row(id + "-srv", t("dnsServer"), p ? h("span", { class: "mono" }, p[enc]) : t("dnsOwnHint"), h("select", { id: id + "-srv", onchange: (e) => { f.id = e.target.value; if (f.back === f.id) f.back = ""; if (f.id !== "own" && !p) f.enc = enc; put(true); } },
          provs.map((x) => opt(x.id, dnsName(x) + (DNS_NOTE[x.id] ? " · " + t(DNS_NOTE[x.id]) : ""), f.id)), opt("own", t("dnsOwn"), f.id))),
        !p && row(id + "-own", t("dnsOwnAddr"), null, h("input", { id: id + "-own", type: "text", class: "mono", value: f.text, placeholder: "tls://ns.home", spellcheck: "false", oninput: (e) => { f.text = e.target.value; put(); }, onchange: () => renderMain() })),
        !p && dnsNamed(host) && !provs.some((x) => [dnsHost(x.doh), dnsHost(x.dot)].includes(host)) && row(id + "-ip", t("dnsOwnIP"), t("dnsOwnIPHint", { name: host }), h("input", { id: id + "-ip", type: "text", class: "mono", value: known || "", placeholder: "192.168.88.5", spellcheck: "false", oninput: (e) => setIP(e.target.value), onchange: () => renderMain() })),
        p && row(id + "-enc", t("dnsEnc"), t("dnsEncHint"), h("select", { id: id + "-enc", onchange: (e) => { f.enc = e.target.value; put(true); } }, opt("doh", "HTTPS (DoH)", enc), opt("dot", "TLS (DoT)", enc), opt("plain", t("dnsPlain"), enc))),
        !p && enc !== "plain" && row(id + "-pin", t("dnsPin"), t("dnsPinHint"), h("input", { id: id + "-pin", type: "text", class: "mono", value: f.pin, placeholder: "SHA-256", spellcheck: "false", oninput: (e) => { f.pin = e.target.value; put(); } })),
        row(id + "-back", t("dnsBackup"), t("dnsBackupHint"), h("select", { id: id + "-back", onchange: (e) => { f.back = e.target.value; put(true); } }, opt("", t("dnsNone"), f.back), provs.filter((x) => x.id !== f.id).map((x) => opt(x.id, dnsName(x), f.back)))),
        row(null, t("dnsCert"), null, h("span", { class: "dns-cert" }, enc === "plain" ? t("dnsCertPlain") : m && m.cert_until ? t(m.pinned ? "dnsCertPinned" : "dnsCertOK", { until: new Date(m.cert_until).toLocaleDateString(lang === "ru" ? "ru-RU" : "en-GB") }) + (m.issuer ? " · " + m.issuer : "") : m && !m.ok ? t("dnsCertNone") : t("dnsCertLater")))));
  };
  const cards = [path("proxy", t("polProxyDNS"), t("dnsProxyHint")), path("direct", t("polDirectDNS"), t("dnsDirectHint"))];
  const own = (x, i) => h("tr", {},
    h("td", { "data-label": t("dnsRecName") }, h("input", { type: "text", class: "mono", value: x.name, placeholder: "nas.home", "aria-label": t("dnsRecName"), spellcheck: "false", oninput: (e) => { x.name = e.target.value; dirty(); } })),
    h("td", { "data-label": "IP" }, h("input", { type: "text", class: "mono", value: x.ips, placeholder: "192.168.88.20", "aria-label": "IP", spellcheck: "false", oninput: (e) => { x.ips = e.target.value; dirty(); } })),
    h("td", {}, h("div", { class: "row-actions" }, h("button", { type: "button", class: "icon-btn", "aria-label": t("delete"), title: t("delete"), onclick: () => { hosts.splice(i, 1); dirty(); renderMain(); } }, icon("trash", 16)))));
  const fixed = [...used].filter(([n]) => !hosts.some((x) => x.name === n)).map(([n, p]) => h("tr", {},
    h("td", { "data-label": t("dnsRecName") }, h("div", { class: "mono" }, n), h("div", { class: "sub" }, t("dnsRecBuiltin", { name: dnsName(p) }))), h("td", { "data-label": "IP" }, h("span", { class: "mono" }, p.ips)),
    h("td", {}, h("div", { class: "row-actions" }, h("button", { type: "button", class: "btn btn-secondary btn-small", onclick: () => { hosts.push({ name: n, ips: p.ips }); dirty(); renderMain(); } }, t("dnsRecEdit"))))));
  const rs = (v.stats || {}).resolve || {}, ran = rs.at && new Date(rs.at).getFullYear() > 2000, pol = (v.settings || {}).enabled;
  return h("div", { class: "stack" }, !v.dns && note("info", t("polDnsOff")),
    panel({ title: t("rsTitle"), hint: t("rsHint"), actions: !ed.dns_resolve_off && pol && v.dns && h("span", { class: "pill " + (rs.error ? "pill-warn" : ran ? "pill-on" : "pill-idle") }, rs.error ? t("rsFail") : ran ? t("rsAt", { at: fmtAgo(Math.floor(new Date(rs.at).getTime() / 1000)) }) : t("rsWait")) },
      !ed.dns_resolve_off && rs.error && note("warn", rs.error),
      rows(null, row("dns-self", t("rsOn"), t("rsOnHint"), sw("dns-self", !ed.dns_resolve_off, (on) => { ed.dns_resolve_off = !on; dirty(); renderMain(); })),
        row(null, t("rsNow"), rs.skipped ? t("rsSkipped", { n: fmtNum(rs.skipped) }) : null, h("span", { class: "dns-cert" }, !pol ? t("rsRulesOff") : t("rsCount", { n: fmtNum(rs.names || 0), a: fmtNum(rs.addrs || 0) }))))), cards,
    panel({ title: t("dnsRecTitle"), hint: t("dnsRecHint"), cls: "pnl-table", actions: h("button", { class: "btn btn-secondary", type: "button", disabled: hosts.length >= 200, onclick: () => { hosts.push({ name: "", ips: "" }); dirty(); renderMain(); } }, icon("plus", 16), t("dnsRecAdd")) },
      (fixed.length || hosts.length) ? h("div", { class: "table-scroll" }, h("table", { class: "tbl-form dns-table" }, h("thead", {}, h("tr", {}, [t("dnsRecName"), "IP", ""].map((l) => h("th", { scope: "col" }, l)))), h("tbody", {}, fixed, hosts.map(own)))) : h("p", { class: "hint" }, t("dnsRecEmpty"))),
    panel({ title: t("dnsLocalTitle"), hint: t("dnsLocalHint") }, rows(null, row("dns-local", t("dnsLocalLabel"), t("dnsLocalNote"), h("input", { id: "dns-local", type: "text", class: "mono", value: ed.dns_local || "", placeholder: "lan, home.arpa", spellcheck: "false", oninput: (e) => { ed.dns_local = e.target.value; dirty(); } })))));
}
const DNS_NOTE = { quad9: "dnsNoteQuad9", adguard: "dnsNoteAdguard" };

function listsExtra(ex, v, dirty) {
  const exStat = {};
  for (const x of v.geo_extra || []) exStat[x.kind + ":" + x.tag] = x;
  const add = () => { ex.push({ url: "", kind: "geosite", tag: "" }); dirty(); renderMain(); };
  const line = (x, i) => {
    const st = exStat[x.kind + ":" + x.tag];
    return h("tr", {},
      h("td", { "data-label": "URL" }, h("input", { type: "text", class: "mono", value: x.url || "", placeholder: "https://…/geosite.dat", "aria-label": "URL", spellcheck: "false", oninput: (e) => { x.url = e.target.value; dirty(); } })),
      h("td", { "data-label": t("toolKind") }, h("select", { "aria-label": t("toolKind"), onchange: (e) => { x.kind = e.target.value; dirty(); } }, ["geosite", "geoip"].map((k) => h("option", { value: k, selected: x.kind === k }, k === "geosite" ? "GeoSite" : "GeoIP")))),
      h("td", { "data-label": t("toolTag") }, h("input", { type: "text", class: "mono", value: x.tag || "", placeholder: "slim", "aria-label": t("toolTag"), maxlength: "24", spellcheck: "false", oninput: (e) => { x.tag = e.target.value; dirty(); } })),
      h("td", { "data-label": t("colState") }, st && st.file && st.file.present ? h("div", {}, h("span", { class: "pill pill-on" }, t("polGeoHave")), h("div", { class: "sub" }, fmtBytes(st.file.size) + " · " + (st.file.compact ? t("polGeoCompactOf", { kept: st.file.kept || 0, total: st.file.total }) : t("toolCats", { n: st.categories })))) : h("span", { class: "pill pill-idle" }, t("toolNotLoaded"))),
      h("td", {}, h("div", { class: "row-actions" }, h("button", { type: "button", class: "icon-btn", "aria-label": t("delete"), title: t("delete"), onclick: () => { ex.splice(i, 1); dirty(); renderMain(); } }, icon("trash", 16)))));
  };
  const x = ex[0];
  if (!ex.length) return panel({ title: t("toolExtraTitle") }, h("div", { class: "empty" }, icon("layers", 28), h("strong", {}, t("toolExtraEmpty")), h("p", {}, t("toolExtraSub")), h("button", { class: "btn btn-primary", type: "button", onclick: add }, icon("plus", 16), t("toolExtraAdd"))));
  return panel({ title: t("toolExtraTitle"), hint: t("toolExtraHint", { ex: (x && x.kind) || "geosite", tag: (x && x.tag) || "slim" }), cls: "pnl-table",
    actions: h("button", { class: "btn btn-secondary", type: "button", disabled: ex.length >= 8, onclick: add }, icon("plus", 16), t("toolExtraAdd")) },
    h("div", { class: "table-scroll" }, h("table", { class: "tbl-form extra-table" }, h("thead", {}, h("tr", {}, ["URL", t("toolKind"), t("toolTag"), t("colState"), ""].map((l) => h("th", { scope: "col" }, l)))), h("tbody", {}, ex.map(line)))));
}

/* ---------- проверка маршрута ---------- */
// «Почему не открывается»: контейнер проходит путь до сайта и называет место, где он обрывается.
const WHY_FIX = { dnsErr: ["#/lists/dns", "whyFixDns"], ruleDrop: ["#/policy", "whyFixRules"], ruleNoIP: ["#/policy", "whyFixRules"], listLimit: ["#/router/sync", "rosOverBtn"], listNo: ["#/router/state", "whyFixRouter"], listErr: ["#/router/connect", "whyFixRouter"], listBGPDown: ["#/router/state", "whyFixRouter"],
  tunBlocked: ["#/profiles", "whyFixTun"], tunNone: ["#/profiles", "whyFixTun"], tunErr: ["#/profiles", "whyFixTun"] };
function whyView(r) {
  const cs = r.checks || [], bad = cs.find((c) => c.state === "bad"), soft = cs.find((c) => c.state === "warn"), siteOk = cs.some((c) => c.id === "site" && c.state === "ok"), first = bad || soft;
  const text = (c) => {
    const a = { ...(c.args || {}) };
    for (const k of ["dropped", "limit", "a", "b"]) if (a[k] != null) a[k] = fmtNum(a[k]);
    a.name = a.name || t("exNone"); a.rule = a.rule ? "«" + a.rule + "»" : a.by === "default" ? t("monDefault") : a.by || "";
    a.hsago = a.hs >= 0 ? t("whyHs", { s: a.hs }) : ""; a.via = a.via ? t("whyVia", { name: a.via }) : t("whyDirect");
    return t("why_" + c.key, a);
  };
  const fix = (c) => { const f = c.state === "bad" && WHY_FIX[c.key]; return f && h("a", { class: "btn btn-secondary btn-small", href: f[0], onclick: () => { if (c.key === "listLimit") S.open = Object.assign(S.open || {}, { "ros-lim": true }); } }, t(f[1])); };
  // сайт, пущенный мимо VPN, не отвечает: возможно, его режет провайдер
  const direct = bad && bad.id === "site" && r.action === "DIRECT";
  return h("div", { class: "why" },
    note(bad ? "warn" : soft ? "info" : "ok", bad ? t("whyBad_" + (direct ? "direct" : bad.id)) : soft ? t("whySoft") : siteOk ? t("whyOk", { q: r.query }) : t("whyPart", { q: r.query })),
    h("ul", { class: "wz-checks" }, cs.map((c) => h("li", { class: "is-" + c.state }, h("span", { class: "wz-ico" }, icon(c.state === "ok" ? "check" : c.state === "skip" ? "info" : "alert", 16)),
      h("div", {}, h("b", {}, t("whyT_" + c.id)), h("p", { class: "hint" }, text(c))), c === first && direct ? h("a", { class: "btn btn-secondary btn-small", href: "#/policy" }, t("whyFixRules")) : fix(c)))),
    more("why", t("whyRules"), t("whyRulesH"), traceView(r)));
}
function pageTrace() {
  if (!S.pol) loadPolicy(true);
  if (!S.dev) loadDevices(true);
  const devs = (S.dev && S.dev.devices) || [], inp = S.toolTestIn || (S.toolTestIn = { q: "", dev: "", port: "", proto: "tcp" }), tt = S.toolTest;
  const keep = (k) => (e) => { inp[k] = e.target.value; };
  const run = async () => {
    if (S.whyBusy || !inp.q.trim()) return;
    S.whyBusy = true; S.toolTest = null; renderMain();
    try { S.toolTest = await api("POST", "/api/policy/why", { query: inp.q, src: inp.dev, port: parseInt(inp.port, 10) || 443, proto: inp.proto }); } catch (e) { S.toolTest = { error: e.message }; }
    S.whyBusy = false;
    if (onPage("trace")) renderMain();
  };
  return h("div", { class: "stack" }, sectionHead("trace"),
    panel({ hint: t("traceHint") }, h("form", { class: "trace-form", "data-nodirty": "", onsubmit: (e) => { e.preventDefault(); run(); } },
      h("div", { class: "field" }, h("label", { for: "tt-q" }, t("polTestLabel")), h("input", { id: "tt-q", type: "text", class: "mono", placeholder: "www.youtube.com / 77.88.8.8", spellcheck: "false", "data-nodirty": "", value: inp.q, oninput: keep("q") })),
      h("div", { class: "field" }, h("label", { for: "tt-dev" }, t("toolDevice")), h("select", { id: "tt-dev", "data-nodirty": "", onchange: keep("dev") }, h("option", { value: "" }, t("toolAnyDevice")), devs.map((d) => h("option", { value: "@" + d.id, selected: inp.dev === "@" + d.id }, d.name + " · " + d.addr)))),
      h("div", { class: "field" }, h("label", { for: "tt-port" }, t("toolPort")), h("input", { id: "tt-port", type: "number", min: "0", max: "65535", placeholder: "443", "data-nodirty": "", value: inp.port, oninput: keep("port") })),
      h("div", { class: "field" }, h("label", { for: "tt-proto" }, t("rtNet")), h("select", { id: "tt-proto", "data-nodirty": "", onchange: keep("proto") }, ["tcp", "udp"].map((x) => h("option", { value: x, selected: inp.proto === x }, x.toUpperCase())))),
      h("button", { class: "btn btn-primary", type: "submit", disabled: S.whyBusy }, icon("arrow", 16), t(S.whyBusy ? "wzWait" : "polTestBtn"))),
      S.whyBusy && h("p", { class: "info-line", role: "status" }, h("i", { class: "wz-spin" }), h("span", {}, t("whyBusy"))),
      tt && (tt.error ? note("error", tt.error) : whyView(tt))));
}

/* ---------- мониторинг ---------- */
async function loadMonitor(quiet) {
  const win = S.monWin || 900;
  try { S.mon = await api("GET", "/api/monitor?window=" + win); } catch (e) { if (!quiet) { say("error", e.message); renderFlash(); } return; }
  if (onPage("monitor", "overview", "maintenance")) { if (!S.busy && !document.querySelector(".row-menu[open]") && !S.monHover) renderMain(); }
}
async function loadFlows(quiet) {
  try { S.flows = await api("GET", "/api/monitor/flows"); } catch (e) { if (!quiet) { say("error", e.message); renderFlash(); } return; }
  if (onPage("map", "overview") && !S.busy && document.activeElement !== document.getElementById("mon-q") && !S.monHover && !document.querySelector(".row-menu[open]")) renderMain();
  if (onPage("policy") && !S.dirty && !S.busy && !interacting()) rtDraw();
}
const fmtRate = (bps) => {
  const bits = (Number(bps) || 0) * 8;
  const u = lang === "ru" ? ["бит/с", "Кбит/с", "Мбит/с", "Гбит/с"] : ["bit/s", "kbit/s", "Mbit/s", "Gbit/s"];
  let v = bits, i = 0;
  while (v >= 1000 && i < u.length - 1) { v /= 1000; i++; }
  return (i ? v.toFixed(v < 10 ? 1 : 0) : Math.round(v)) + " " + u[i];
};
const fmtClock = (unix) => new Date(unix * 1000).toLocaleTimeString(lang === "en" ? "en-GB" : "ru-RU", { hour: "2-digit", minute: "2-digit" });
function svgEl(tag, attrs) {
  const el = document.createElementNS(SVGNS, tag);
  for (const [k, v] of Object.entries(attrs || {})) if (v != null) el.setAttribute(k, v);
  return el;
}

// График трафика: загрузка (янтарный) и отдача (голубой), подсказка по наведению.
function trafficChart(pts, o = {}) {
  const box = h("div", { class: "tchart" + (o.compact ? " compact" : "") });
  if (!pts || pts.length < 2) { box.append(h("p", { class: "hint" }, t("monNoData"))); return box; }
  const W = 1000, H = o.compact ? 150 : 200, n = pts.length;
  const only = o.only || "", showD = only !== "up", showU = only !== "down";
  const max = Math.max(1, ...pts.map((p) => Math.max(showD ? p.down : 0, showU ? p.up : 0)));
  const x = (i) => (i / (n - 1)) * W, y = (v) => H - 4 - (v / max) * (H - 14);
  const line = (k) => pts.map((p, i) => (i ? "L" : "M") + x(i).toFixed(1) + " " + y(p[k]).toFixed(1)).join(" ");
  const svg = svgEl("svg", { viewBox: "0 0 " + W + " " + H, preserveAspectRatio: "none", class: "tchart-svg", "aria-hidden": "true" });
  for (const fr of [0.25, 0.5, 0.75]) svg.append(svgEl("line", { x1: 0, x2: W, y1: (H * fr).toFixed(1), y2: (H * fr).toFixed(1), class: "grid" }));
  if (showD) svg.append(svgEl("path", { d: line("down") + " L" + W + " " + H + " L0 " + H + " Z", class: "a-down" }), svgEl("path", { d: line("down"), class: "l-down" }));
  if (showU) svg.append(svgEl("path", { d: line("up") + " L" + W + " " + H + " L0 " + H + " Z", class: "a-up" }), svgEl("path", { d: line("up"), class: "l-up" }));
  const cursor = svgEl("line", { x1: 0, x2: 0, y1: 0, y2: H, class: "cursor", visibility: "hidden" });
  svg.append(cursor);
  const tip = h("div", { class: "tchart-tip", hidden: true });
  const wrap = h("div", { class: "tchart-plot" }, svg, tip, h("span", { class: "tchart-max" }, fmtRate(max)));
  wrap.addEventListener("mousemove", (e) => {
    const r = wrap.getBoundingClientRect(), fx = Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)), i = Math.round(fx * (n - 1)), p = pts[i];
    S.monHover = true;
    cursor.setAttribute("x1", x(i)); cursor.setAttribute("x2", x(i)); cursor.setAttribute("visibility", "visible");
    tip.hidden = false;
    tip.replaceChildren(h("b", {}, fmtClock(p.t)), showD ? h("span", { class: "d" }, "↓ " + fmtRate(p.down)) : null, showU ? h("span", { class: "u" }, "↑ " + fmtRate(p.up)) : null,
      o.vpn === false || p.vdown == null ? null : h("span", { class: "v" }, t("monVpn") + " ↓ " + fmtRate(p.vdown) + " ↑ " + fmtRate(p.vup)));
    // позиция подсказки — классом (CSP запрещает менять стиль из кода): 21 шаг по ширине
    const step = Math.round(fx * 20);
    tip.className = "tchart-tip " + (step > 13 ? "r-" + (20 - step) : "l-" + step);
  });
  wrap.addEventListener("mouseleave", () => { S.monHover = false; tip.hidden = true; cursor.setAttribute("visibility", "hidden"); });
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((f) => h("span", {}, fmtClock(pts[Math.round(f * (n - 1))].t)));
  box.append(wrap, h("div", { class: "tchart-x" }, ticks));
  return box;
}
function trafficHead(pts, only) {
  const last = pts && pts.length ? pts[pts.length - 1] : { down: 0, up: 0 };
  const showD = only !== "up", showU = only !== "down";
  const peak = pts && pts.length ? Math.max(...pts.map((p) => Math.max(showD ? p.down : 0, showU ? p.up : 0))) : 0;
  return h("div", { class: "tchart-head" },
    showD ? h("span", { class: "rate-chip d" }, "↓ " + fmtRate(last.down)) : null, showU ? h("span", { class: "rate-chip u" }, "↑ " + fmtRate(last.up)) : null,
    h("span", { class: "tchart-peak" }, t("monPeak") + " ", h("b", {}, fmtRate(peak))));
}

// Узел схемы: подпись и значок для устройства, правила или выхода.
function monNodeInfo(n) {
  if (n.id.startsWith("dev:") || n.id.startsWith("ip:")) return { label: n.name, sub: n.sub || (n.id.startsWith("ip:") ? "" : ""), ico: devIcon(n.kind, 15) };
  if (n.id.startsWith("rule:")) {
    if (n.id === "rule:default") return { label: t("monDefault"), sub: "", ico: icon("route", 15) };
    const svc = (SVC.catalog || []).find((s) => s.id === n.icon);
    return { label: n.name, sub: n.sub, tile: rtTile({ slug: svc ? svc.icon : (SVC.icons[n.icon] ? n.icon : null), id: svc ? svc.id : "", name: n.name || "?" }) };
  }
  if (n.kind === "direct") return { label: t("monDirect"), ico: icon("arrow", 15), cls: "o-direct" };
  if (n.kind === "drop") return { label: t("monDrop"), ico: icon("x", 15), cls: "o-drop" };
  return { label: n.name === "vpn" ? t("monVpnOut") : n.name, sub: n.kind === "group" ? t("navGroups") : "", ico: icon(n.kind === "group" ? "merge" : "shield", 15), cls: "o-vpn" };
}

// «Почему так?» у соединения: тот же разбор, что в «Инструментах», для его адреса, порта и устройства.
const whyKey = (c) => [c.src, c.host || c.dst, c.port, c.proto].join("|");
function whyBtn(c) {
  if (c.proto !== "tcp" && c.proto !== "udp") return null;
  const k = whyKey(c), open = !!S.why && S.why.k === k;
  return h("button", { class: "link-btn", type: "button", "aria-expanded": String(open), onclick: async () => {
    if (open) { S.why = null; renderMain(); return; }
    S.why = { k }; renderMain();
    let r;
    try { r = await api("POST", "/api/policy/test", { query: c.dst, src: c.src, port: c.port, proto: c.proto }); } catch (e) { r = { error: e.message }; }
    if (S.why && S.why.k === k) { S.why.r = r; renderMain(); }
  } }, open ? t("monWhyHide") : t("monWhy"));
}
function whyRow(c) {
  if (!S.why || S.why.k !== whyKey(c)) return null;
  const r = S.why.r;
  return h("tr", { class: "why-row" }, h("td", { colspan: "7" }, !r ? t("loading") : r.error ? r.error : traceView(r)));
}

function pageMonitor() {
  const m = S.mon;
  if (!m) { loadMonitor(); return loadingPage("monitor"); }
  return h("div", { class: "stack" }, sectionHead("monitor"),
    h("div", { class: "card" }, ovTraffic(m, true)),
    panel({ title: t("ovLoad"), hint: t("ovLoadHint"), actions: loadHead(m.load || []) }, loadChart(m.load || [])));
}

/* ---------- карта соединений ---------- */
// Устройства → правила → выходы. Карточки стоят в сетке, линии проводятся между ними по фактическому
// положению (как на карте сети панели), поэтому размер карточки не зависит от числа соединений.
const MAP_LIMIT = 40;
function mapModel(f, all) {
  const cols = { dev: new Map(), rule: new Map(), out: new Map() };
  for (const n of f.devices) cols.dev.set(n.id, n);
  for (const n of f.rules) cols.rule.set(n.id, n);
  for (const n of f.outs) cols.out.set(n.id, n);
  if (all) { // настроенное, но сейчас без трафика
    const seen = new Set(f.devices.map((d) => d.sub || d.name));
    for (const d of (S.dev && S.dev.devices) || []) if (!cols.dev.has("dev:" + d.id) && !seen.has(d.addr)) cols.dev.set("dev:" + d.id, { id: "dev:" + d.id, name: d.name, sub: d.addr, kind: d.kind, conns: 0, bytes: 0, idle: true });
    for (const g of (S.grp && S.grp.groups) || []) if (!cols.out.has("out:" + g.name)) cols.out.set("out:" + g.name, { id: "out:" + g.name, name: g.name, kind: "group", conns: 0, bytes: 0, idle: true });
    for (const p of profiles()) if (!cols.out.has("out:" + p.name)) cols.out.set("out:" + p.name, { id: "out:" + p.name, name: p.name, kind: "tunnel", conns: 0, bytes: 0, idle: true });
  }
  return cols;
}
const mapTone = (o) => (!o ? "idle" : o.kind === "direct" ? "direct" : o.kind === "drop" ? "drop" : "vpn");
function pageMap() {
  const f = S.flows;
  if (!f) { loadFlows(); return loadingPage("map"); }
  if (!S.dev) loadDevices(true);
  if (!S.grp) loadGroups(true);
  if (f.source === "none") return h("div", { class: "stack" }, sectionHead("map"), note("warn", t("monNoConntrack")));
  if (!f.total && !profiles().length) return h("div", { class: "stack" }, sectionHead("map"), panel({}, h("div", { class: "empty" }, icon("monitor", 32), h("strong", {}, t("mapEmpty")), h("p", {}, t("mapEmptyHint")))));
  const all = S.mapAll !== false, cols = mapModel(f, all), q = (S.monQ || "").trim().toLowerCase(), out = S.mapOut || "";
  const info = {};
  for (const m of Object.values(cols)) for (const n of m.values()) info[n.id] = monNodeInfo(n);
  if (S.monSel && !info[S.monSel]) S.monSel = "";
  const sel = S.monSel || "";
  const nodeHit = (id) => (String(info[id].label) + " " + (info[id].sub || "") + " " + (cols.dev.get(id) || {}).sub).toLowerCase().includes(q);
  const srcHit = new Set(q ? f.conns.filter((c) => (c.host + " " + c.dst).toLowerCase().includes(q)).map((c) => c.src) : []);
  const devSrc = (id) => (id.startsWith("ip:") ? id.slice(3) : (cols.dev.get(id) || {}).sub);
  const paths = f.paths.filter((p) => info[p.dev] && info[p.rule] && info[p.out] && (!out || mapTone(cols.out.get(p.out)) === out) && (!q || nodeHit(p.dev) || nodeHit(p.rule) || nodeHit(p.out) || srcHit.has(devSrc(p.dev))));
  const used = new Set(paths.flatMap((p) => [p.dev, p.rule, p.out]));
  const on = new Set(sel ? paths.filter((p) => p.dev === sel || p.rule === sel || p.out === sel).flatMap((p) => [p.dev, p.rule, p.out]) : []);
  if (sel) on.add(sel);
  const pick = (id) => { S.monSel = S.monSel === id ? "" : id; renderMain(); };
  const outOf = {}; // куда уходит бо́льшая часть узла: цвет точки
  for (const p of paths) for (const id of [p.dev, p.rule]) { const o = outOf[id] || (outOf[id] = {}); const tn = mapTone(cols.out.get(p.out)); o[tn] = (o[tn] || 0) + p.conns; }
  const toneOf = (id) => (cols.out.has(id) ? (cols.out.get(id).idle && !used.has(id) ? "idle" : mapTone(cols.out.get(id))) : Object.entries(outOf[id] || { idle: 1 }).sort((a, b) => b[1] - a[1])[0][0]);
  const card = (n) => {
    const i = info[n.id], pr = n.id.startsWith("out:") && profiles().find((p) => p.name === n.name), hs2 = pr && agg(pr).hs;
    const idle = !used.has(n.id);
    const sub = pr ? (pr.up ? (hs2 ? fmtAgo(hs2) : t("stWaiting")) : t("stopped")) : n.id.startsWith("dev:") || n.id.startsWith("ip:") ? (n.sub && n.sub !== i.label ? n.sub : "") : n.kind === "group" ? t("mapGroup") : i.sub;
    return h("button", { type: "button", class: "tm-node" + (idle ? " is-idle" : "") + (sel ? (on.has(n.id) ? " is-on" : " is-dim") : ""), "data-id": n.id, "aria-pressed": String(sel === n.id), onclick: () => pick(n.id) },
      h("span", { class: "tm-ic" }, i.tile || i.ico), h("span", { class: "tm-name" }, i.label), h("b", { title: t("monStatConns") }, idle ? "—" : String(n.conns)),
      h("small", {}, h("i", { class: "tm-dot tm-b-" + toneOf(n.id) }), h("em", {}, sub || "\u00a0"), f.bytes && !idle ? h("span", {}, fmtBytes(n.bytes)) : null));
  };
  const column = (key, title) => {
    const list = [...cols[key].values()].filter((n) => used.has(n.id) || (!q && !out && n.idle)).sort((a, b) => (used.has(b.id) ? 1 : 0) - (used.has(a.id) ? 1 : 0) || b.conns - a.conns || String(a.name).localeCompare(b.name));
    return h("div", { class: "tm-col", "data-col": key }, h("div", { class: "tm-cap" }, title, h("span", {}, String(list.length))), list.slice(0, MAP_LIMIT).map(card), list.length > MAP_LIMIT && h("p", { class: "hint" }, t("monMore", { n: list.length - MAP_LIMIT })));
  };
  const lines = svgEl("svg", { class: "tm-lines", "aria-hidden": "true" });
  const board = h("div", { class: "tm-board" }, lines, column("dev", t("monDevices")), column("rule", t("monRules")), column("out", t("monOuts")));
  const pan = h("div", { class: "tm-pan" }, board);
  const tot = Math.max(1, ...paths.map((p) => p.conns));
  const draw = () => {
    if (!board.isConnected) return;
    const box = board.getBoundingClientRect(), nodes = {};
    for (const el of board.querySelectorAll(".tm-node")) nodes[el.dataset.id] = el.getBoundingClientRect();
    lines.setAttribute("viewBox", "0 0 " + box.width + " " + box.height);
    const seg = {};
    for (const p of paths) for (const [a, b] of [[p.dev, p.rule], [p.rule, p.out]]) {
      if (!nodes[a] || !nodes[b]) continue;
      const tn = mapTone(cols.out.get(p.out)), k = a + "|" + b + "|" + tn, s2 = seg[k] || (seg[k] = { a, b, tn, v: 0, on: false });
      s2.v += p.conns; if (sel && (p.dev === sel || p.rule === sel || p.out === sel)) s2.on = true;
    }
    const multi = {}; // несколько цветов между одной парой карточек — рядом, а не друг на друге
    lines.replaceChildren(...Object.values(seg).sort((a, b) => a.on - b.on).map((x) => {
      const ra = nodes[x.a], rb = nodes[x.b], key = x.a + "|" + x.b, shift = 6 * (multi[key] = (multi[key] ?? -1) + 1);
      const x1 = ra.right - box.left, y1 = ra.top + ra.height / 2 - box.top + shift, x2 = rb.left - box.left, y2 = rb.top + rb.height / 2 - box.top + shift, mid = (x1 + x2) / 2;
      return svgEl("path", { d: `M${x1} ${y1}C${mid} ${y1} ${mid} ${y2} ${x2} ${y2}`, class: "tm-l tm-l-" + x.tn + (sel ? (x.on ? " tm-on" : " tm-dim") : ""), "stroke-width": (1.6 + 4.4 * Math.sqrt(x.v / tot)).toFixed(1) });
    }));
  };
  requestAnimationFrame(draw);
  if (window.ResizeObserver) { if (S.mapRO) S.mapRO.disconnect(); S.mapRO = new ResizeObserver(draw); S.mapRO.observe(board); }
  const search = h("input", { type: "search", id: "mon-q", "data-keep": "", "data-nodirty": "", placeholder: t("monSearch"), "aria-label": t("monSearch"), value: S.monQ || "", autocomplete: "off",
    oninput: (e) => { S.monQ = e.target.value; clearTimeout(S.monQT); S.monQT = setTimeout(() => { if (!onPage("map")) return; renderMain(); const el = document.getElementById("mon-q"); if (el) { el.focus(); el.setSelectionRange(el.value.length, el.value.length); } }, 250); } });
  const chip = (v, label) => h("button", { type: "button", class: "filter-chip", "aria-pressed": String(out === v), onclick: () => { S.mapOut = v; renderMain(); } }, v && h("i", { class: "tm-dot tm-b-" + v }), label);
  return h("div", { class: "stack" }, sectionHead("map"),
    panel({ hint: t("mapHint") },
      h("div", { class: "toolbar" }, h("label", { class: "search" }, icon("search", 16), search), h("div", { class: "filter-chips", role: "group", "aria-label": t("monOuts") }, chip("", t("fltAll")), chip("vpn", t("mapVpn")), chip("direct", t("monDirect")), chip("drop", t("monDrop"))),
        h("label", { class: "inline-field" }, h("span", {}, t("mapIdle")), sw("map-idle", all, (v) => { S.mapAll = v; renderMain(); }, { "data-nodirty": "" }))),
      h("div", { class: "tm-wrap" }, pan, mapSide(f, cols, info, paths, sel, pick)),
      h("p", { class: "hint" }, t("mapLegend"), f.bytes ? "" : " " + t("monNoBytes"))),
    mapTable(f, cols, sel, q, out));
}
// Правая панель карты: сводка или подробности выбранной карточки.
function mapSide(f, cols, info, paths, sel, pick) {
  const line = (l, v, id) => h(id ? "button" : "div", { class: "tm-line", type: id ? "button" : null, onclick: id ? () => pick(id) : null }, h("span", {}, l), h("b", {}, v));
  const top = (key) => { const m = {}; for (const p of paths) if (!sel || p.dev === sel || p.rule === sel || p.out === sel) m[p[key]] = (m[p[key]] || 0) + p.conns; return Object.entries(m).sort((a, b) => b[1] - a[1]).slice(0, 6); };
  const block = (title, key) => { const l = top(key); return l.length > 0 && [h("h3", {}, title), l.map(([id, n]) => line(info[id].label, String(n), id))]; };
  const bp = f.by_proto || {};
  if (!sel) return h("aside", { class: "tm-side" }, h("h2", {}, t("mapSummary")), line(t("ovConns"), String(f.total)), line("TCP / UDP", (bp.tcp || 0) + " / " + (bp.udp || 0)),
    ["vpn", "direct", "drop"].map((k) => { const n = f.paths.filter((p) => mapTone(cols.out.get(p.out)) === k).reduce((q, p) => q + p.conns, 0); return n > 0 && line(k === "vpn" ? t("mapVpn") : k === "direct" ? t("monDirect") : t("monDrop"), String(n)); }),
    block(t("monOuts"), "out"), h("p", { class: "hint" }, t("mapPick")));
  const n = cols.dev.get(sel) || cols.rule.get(sel) || cols.out.get(sel), kind = cols.dev.has(sel) ? "dev" : cols.rule.has(sel) ? "rule" : "out";
  const pr = kind === "out" && profiles().find((p) => p.name === n.name), a = pr && agg(pr);
  const href = kind === "dev" ? (sel.startsWith("dev:") ? null : "#/devices") : kind === "rule" ? "#/policy" : pr ? "#/p/" + encodeURIComponent(pr.name) : n.kind === "group" ? "#/groups" : null;
  return h("aside", { class: "tm-side" }, h("div", { class: "tm-side-h" }, h("h2", {}, info[sel].label), h("button", { type: "button", class: "icon-btn", "aria-label": t("close"), title: t("close"), onclick: () => pick(sel) }, icon("x", 15))),
    n.sub && n.sub !== info[sel].label && line(t(kind === "dev" ? "devAddr" : "rtColConds"), n.sub), line(t("ovConns"), String(n.conns || 0)), f.bytes && line(t("monColBytes"), fmtBytes(n.bytes || 0)),
    pr && [line(t("colState"), tunnelState(pr).label), line(t("handshake"), a.hs ? fmtAgo(a.hs) : t("never")), line(t("colTraffic"), "↓ " + fmtBytes(a.rx) + " ↑ " + fmtBytes(a.tx))],
    kind !== "dev" && block(t("monDevices"), "dev"), kind !== "rule" && block(t("monRules"), "rule"), kind !== "out" && block(t("monOuts"), "out"),
    href && h("a", { class: "btn btn-secondary", href }, t(kind === "dev" ? "mapName" : "manage")));
}
function mapTable(f, cols, sel, q, out) {
  // соединения одного устройства к одному адресу и порту — одной строкой
  const grouped = {}, node = cols.dev.get(sel) || cols.rule.get(sel) || cols.out.get(sel);
  const selHit = (c) => !node || (cols.dev.has(sel) ? c.device === node.name || c.src === node.sub || sel === "ip:" + c.src : cols.rule.has(sel) ? (sel === "rule:default" ? !c.rule : c.rule === node.name) : c.out === node.name || c.out === node.kind);
  for (const c of f.conns) {
    if (!selHit(c) || (out && out !== (c.out === "direct" ? "direct" : c.out === "drop" ? "drop" : "vpn"))) continue;
    if (q && ![c.device, c.src, c.dst, c.host, c.rule, c.out].join(" ").toLowerCase().includes(q)) continue;
    const k = [c.src, c.host || c.dst, c.port, c.proto, c.rule, c.out].join("|");
    const g = grouped[k] || (grouped[k] = { ...c, n: 0, bytes: 0, dsts: new Set() });
    g.n++; g.bytes += c.bytes || 0; g.dsts.add(c.dst);
  }
  const conns = Object.values(grouped).sort((a, b) => (f.bytes ? b.bytes - a.bytes : 0) || b.n - a.n);
  return panel({ title: t("monConnTitle"), hint: node ? t("mapFiltered", { name: monNodeInfo(node).label }) : null, cls: "pnl-table" },
    conns.length ? [h("div", { class: "table-scroll" }, h("table", { class: "mon-conns" },
      h("thead", {}, h("tr", {}, [t("monColDev"), t("monColDst"), t("monColN"), t("monColRule"), t("monColOut"), t("monColBytes"), ""].map((x) => h("th", { scope: "col" }, x || h("span", { class: "sr-only" }, t("monWhy")))))),
      h("tbody", {}, conns.slice(0, 60).map((c) => [h("tr", {},
        h("td", {}, c.device, c.device !== c.src ? h("div", { class: "sub mono" }, c.src) : null),
        h("td", {}, c.host || h("span", { class: "mono" }, c.dst), h("div", { class: "sub mono" }, (c.host ? [...c.dsts].slice(0, 2).join(", ") + (c.dsts.size > 2 ? "…" : "") + " · " : "") + c.proto + "/" + c.port)),
        h("td", { class: "num" }, String(c.n)),
        h("td", {}, c.rule || h("span", { class: "muted" }, t("monDefault"))),
        h("td", {}, c.out === "direct" ? t("monDirect") : c.out === "drop" ? t("monDrop") : c.out === "vpn" ? t("monVpnOut") : c.out),
        h("td", { class: "num" }, f.bytes ? fmtBytes(c.bytes) : "—"),
        h("td", {}, whyBtn(c))), whyRow(c)])))),
    conns.length > 60 && h("p", { class: "hint" }, t("monShown", { n: 60, m: conns.length }))] : h("p", { class: "hint pad" }, t("monNoFlows")));
}

/* ---------- устройства ---------- */
const DEV_KINDS = ["pc", "laptop", "phone", "tablet", "tv", "console", "speaker", "nas", "printer", "camera", "router", "wifi", "iot", "other"];
const devIcon = (kind, size = 18) => icon("dev_" + (DEV_KINDS.includes(kind) ? kind : "other"), size);
// Тип по имени из DHCP: только догадка, его можно поменять.
function guessKind(name) {
  const n = String(name || "").toLowerCase();
  const rules = [[/iphone|galaxy|pixel|redmi|xiaomi|phone|android|honor|huawei|poco/, "phone"], [/ipad|tab\b|tablet|pad/, "tablet"],
    [/macbook|book|laptop|notebook|thinkpad/, "laptop"], [/tv|bravia|webos|tizen|chromecast|android-tv/, "tv"], [/station|alice|homepod|echo|speaker|sonos/, "speaker"],
    [/nas|synology|qnap|truenas/, "nas"], [/print|epson|canon|brother|hp-/, "printer"], [/cam|ipc|dahua|hikvision/, "camera"],
    [/playstation|ps[345]|xbox|switch|deck/, "console"], [/mikrotik|keenetic|router|gateway/, "router"], [/ap\b|access|unifi|wifi|wi-fi/, "wifi"],
    [/esp|tuya|sonoff|yeelight|vacuum|ecovacs|roborock|plug|sensor/, "iot"], [/pc|desktop|win|imac|mac/, "pc"]];
  for (const [re, k] of rules) if (re.test(n)) return k;
  return "other";
}
async function loadDevices(quiet) {
  try {
    S.dev = await api("GET", "/api/devices");
    if (!keepDraft(S.devEdit)) S.devEdit = S.dev.devices.map((d) => ({ ...d }));
  } catch (e) {
    if (!quiet) { say("error", e.message); renderFlash(); }
  }
  if (onPage("devices", "trace") && !S.dirty && !S.busy && !interacting()) renderMain();
}
// Сколько правил ссылается на устройство (по тексту правил, если он уже загружен).
function devRefCount(id) {
  const txt = (S.pol && S.pol.settings && S.pol.settings.rules) || "";
  const re = new RegExp("src=[^\\s]*@" + id.replace(/[-]/g, "\\-") + "(?![a-z0-9_-])", "g");
  return (txt.match(re) || []).length;
}
function pageDevices() {
  if (!S.dev || !S.devEdit) { loadDevices(); return loadingPage("devices"); }
  if (!S.pol) loadPolicy(true);
  const ed = S.devEdit;
  const dirty = () => { S.dirty = true; };
  const save = () => act(async () => {
    S.dev = await api("PUT", "/api/devices", { devices: ed });
    S.devEdit = S.dev.devices.map((d) => ({ ...d }));
  }, t("devSaved"));
  const leases = () => act(async () => { S.leases = (await api("GET", "/api/devices/leases")).leases || []; S.leasePick = {}; });
  const line = (d) => h("tr", {},
    h("td", { class: "dev-kind" }, h("label", { class: "dev-kind-sel" }, devIcon(d.kind, 18),
      h("select", { "aria-label": t("devKind") + ": " + (d.name || d.addr), onchange: (e) => { d.kind = e.target.value; dirty(); renderMain(); } },
        DEV_KINDS.map((k) => h("option", { value: k, selected: d.kind === k }, t("devKind_" + k)))))),
    h("td", {}, h("input", { type: "text", value: d.name || "", maxlength: "40", "aria-label": t("devName"), placeholder: t("devName"), oninput: (e) => { d.name = e.target.value; dirty(); } })),
    h("td", {}, h("input", { type: "text", class: "mono", value: d.addr || "", "aria-label": t("devAddr"), placeholder: "192.168.1.10", spellcheck: "false", oninput: (e) => { d.addr = e.target.value; dirty(); } })),
    h("td", { class: "dev-used" }, d.id && devRefCount(d.id) ? h("span", { class: "pill pill-idle" }, t("devUsed", { n: devRefCount(d.id) })) : ""),
    h("td", { class: "dev-act" }, h("div", { class: "row-actions" }, h("button", { type: "button", class: "icon-btn", "aria-label": t("devRemove", { name: d.name || d.addr || "" }), title: t("delete"),
      onclick: () => askDelete("device", d.id, d.name || d.addr || "—", () => { const k = ed.indexOf(d); if (k >= 0) ed.splice(k, 1); dirty(); renderMain(); }, { later: true }) }, icon("trash", 16)))));
  const have = new Set(ed.map((d) => String(d.addr).trim()));
  const fresh = (S.leases || []).filter((l) => !have.has(l.addr));
  const leaseCard = S.leases && panel({ title: t("devLeasesTitle"), hint: fresh.length ? t("devLeasesHint") : null, cls: "pnl-table" },
    fresh.length ? [
      h("div", { class: "table-scroll" }, h("table", { class: "dev-leases" }, h("tbody", {}, fresh.map((l) => {
        const name = l.comment || l.host_name || l.addr;
        return h("tr", {},
          h("td", {}, h("input", { type: "checkbox", "data-nodirty": "", "aria-label": name, checked: !!S.leasePick[l.addr], onchange: (e) => { S.leasePick[l.addr] = e.target.checked; } })),
          h("td", {}, devIcon(guessKind(name), 16)), h("td", {}, name), h("td", { class: "mono" }, l.addr), h("td", { class: "mono muted" }, l.mac || ""),
          h("td", {}, l.dynamic ? "" : h("span", { class: "pill pill-on" }, t("devLeasesStatic"))));
      })))),
      h("div", { class: "actions form-actions" }, h("button", { class: "btn btn-secondary", type: "button", onclick: () => {
        for (const l of fresh) if (S.leasePick[l.addr]) { const name = (l.comment || l.host_name || l.addr).slice(0, 40); ed.push({ id: "", name, addr: l.addr, kind: guessKind(name) }); }
        S.leases = null; dirty(); renderMain();
      } }, icon("plus", 16), t("devLeasesAdd")))]
      : h("p", { class: "hint" }, t("devLeasesNone")));
  const add = () => { ed.push({ id: "", name: "", addr: "", kind: "pc" }); dirty(); renderMain(); setTimeout(() => { const ins = document.querySelectorAll(".dev-table tbody tr:last-child input"); if (ins[0]) ins[0].focus(); }); };
  const reset = () => { S.devEdit = S.dev.devices.map((d) => ({ ...d })); };
  const dhcp = h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy || S.dirty, onclick: leases }, icon("download", 16), t("devFromDhcp"));
  const addB = h("button", { class: "btn btn-primary", type: "button", onclick: add }, icon("plus", 16), t("devAdd"));
  return h("div", { class: "stack" }, sectionHead("devices"), leaseCard,
    ed.length ? panel({ hint: t("devHint"), actions: [dhcp, addB], cls: "pnl-table" }, h("div", { class: "table-scroll" }, h("table", { class: "tbl-form dev-table" },
      h("thead", {}, h("tr", {}, h("th", { scope: "col" }, t("devKind")), h("th", { scope: "col" }, t("devName")), h("th", { scope: "col" }, t("devAddr")), h("th", {}), h("th", {}))),
      h("tbody", {}, ed.map(line)))))
      : panel({}, h("div", { class: "empty" }, icon("devices", 32), h("strong", {}, t("devNone")), h("p", {}, t("devSub")), h("div", { class: "actions" }, dhcp, addB))),
    savebar(save, revertPage(reset)));
}

/* ---------- интеграция с RouterOS ---------- */
async function loadRouter(quiet) {
  try {
    S.ros = await api("GET", "/api/router");
    if (!keepDraft(S.rosEdit)) S.rosEdit = { ...S.ros.settings, pass: "" };
  } catch (e) {
    if (!quiet) { say("error", e.message); renderFlash(); }
  }
  if (onPage("router", "start") && !S.dirty && !S.busy && !interacting()) renderMain();
}

const rosHost = (ed) => { const m = /^https?:\/\/(\d+(?:\.\d+){3})/.exec(ed.url || ""); return m ? m[1] : ""; };
function rosScript(ed, st) {
  const cip = (st && st.container_ip) || ed.forward_to || "192.168.253.2";
  const lines = [
    "# " + t("rosScrUser"),
    "/user/group/add name=awg31 policy=read,write,api,rest-api",
    "/user/add name=" + (ed.user || "awg31") + " group=awg31 password=<" + t("rosScrPass") + ">",
    "# " + t("rosScrRest"),
    "/certificate/add name=awg31-www common-name=router",
    "/certificate/sign awg31-www",
    "/ip/service/set www-ssl certificate=awg31-www disabled=no address=" + cip + "/32",
  ];
  if (ed.mode === "bgp") {
    // Маршруты — в своей таблице: пакеты самого контейнера смотрят только в main и не возвращаются к нему.
    lines.push("# " + t("rosScrBgp"),
      "/routing/table/add name=awg31-bgp fib",
      "/routing/rule/add action=lookup table=main interface=[/interface/veth/get [find where address~\"^" + cip + "/\"] name] comment=awg31_bgp",
      "/routing/rule/add action=lookup table=awg31-bgp comment=awg31_bgp",
      "/routing/filter/rule/add chain=awg31-in rule=\"if (dst-len > 0 && dst-len <= 32) { accept } else { reject }\"",
      "/routing/bgp/instance/add name=awg31 as=" + (ed.bgp_remote_as || 65030) + " router-id=" + (ed.bgp_peer || rosHost(ed) || "192.168.253.1") + " routing-table=awg31-bgp",
      "/routing/bgp/connection/add name=awg31 instance=awg31 remote.address=" + cip + " remote.as=" + (ed.bgp_local_as || 65031) + " local.role=ebgp input.filter=awg31-in",
      ":if ([:len [/ip/firewall/filter/find comment=\"awg31_api\"]] = 0) do={ :local f [/ip/firewall/filter/find]; /ip/firewall/filter/add chain=input action=accept protocol=tcp dst-port=443,179 src-address=" + cip + " comment=awg31_api; :if ([:len $f] > 0) do={ /ip/firewall/filter/move numbers=[find comment=\"awg31_api\"] destination=[:pick $f 0] } }");
  }
  return lines.join("\n");
}

/* Команда для роутера: он сам скачивает router-setup.rsc у контейнера и выполняет его.
   Адрес сервер называет по тому, на что пришёл запрос (ответ /api/router, поле setup); если запрос шёл по
   loopback, берём адрес контейнера из настроек. Имена списков проверяются так же, как на сервере. */
const ROS_LIST_RE = /^[A-Za-z0-9_.-]{1,63}$/, ROS_IIF_RE = /^!?[A-Za-z0-9_.-]{1,63}$/;
function rosFetchCmd(setup, ed, st, su) {
  const list = (ed.address_list || "").trim(), iif = (su.iif || "").trim();
  if ((list && !ROS_LIST_RE.test(list)) || (iif && !ROS_IIF_RE.test(iif))) return "";
  const scheme = setup && setup.addr ? setup.scheme : "https";
  const addr = setup && setup.addr ? setup.addr : ((st && st.container_ip) || ed.forward_to || "192.168.253.2") + ":8443";
  const q = [];
  if (su.all) q.push("all=1");
  if (list && list !== "awg31") q.push("list=" + list);
  if (iif) q.push("iif=" + iif);
  return "/tool/fetch url=\"" + scheme + "://" + addr + "/router-setup.rsc" + (q.length ? "?" + q.join("&") : "") + "\" dst-path=awg31-router-setup.rsc" +
    (scheme === "https" ? " check-certificate=no" : "") + "; /import awg31-router-setup.rsc";
}

async function copyText(text, node) {
  try { await navigator.clipboard.writeText(text); return true; } catch (e) { /* нет безопасного контекста или права */ }
  try {
    const r = document.createRange();
    r.selectNodeContents(node);
    const sel = window.getSelection();
    sel.removeAllRanges();
    sel.addRange(r);
    return document.execCommand("copy");
  } catch (e) { return false; }
}

// Не все сети поместились в предел: это видно и на «Правилах», и на «RouterOS».
const rosOver = (o) => o && o.dropped > 0 && h("div", { class: "flash warn cov-note", role: "status" }, icon("alert", 18), h("div", { class: "msg" }, t("rosOver", { n: fmtNum(o.dropped), lim: fmtNum(o.limit) })),
  h("a", { class: "btn btn-secondary btn-small", href: "#/router/sync", onclick: () => { S.open = Object.assign(S.open || {}, { "ros-lim": true }); } }, t("rosOverBtn")));
function pageRouter(r) {
  const head = () => heading(t("console") + " / " + t("navSystem"), "RouterOS", t("rosSub"));
  if (!S.ros || !S.rosEdit) { loadRouter(); return h("div", {}, head(), h("div", { class: "loading" }, t("loading"))); }
  const v = S.ros, st = v.status || {}, ed = S.rosEdit, bgp = st.bgp || {}, sv = v.settings || {};
  const dirty = () => { S.dirty = true; };
  const inp = (id, key, opts = {}) => h("input", { id, type: opts.num ? "number" : opts.type || "text", class: opts.num ? "" : "mono", value: ed[key] == null ? "" : String(ed[key]), placeholder: opts.ph || "",
    autocomplete: opts.type === "password" ? "new-password" : "off", spellcheck: "false", oninput: (e) => { ed[key] = opts.num ? (parseInt(e.target.value, 10) || 0) : e.target.value; dirty(); } });
  const errs = (e) => new Error(e.data && e.data.errors ? e.data.errors.join(" · ") : e.message);
  const body = () => { const b = { ...ed }; delete b.pass_set; return b; };
  const reset = () => { S.rosEdit = { ...S.ros.settings, pass: "" }; };
  const save = () => act(async () => { try { S.ros = await api("PUT", "/api/router", body()); } catch (e) { throw errs(e); } reset(); }, t("rosSaved"));
  // Проверка не сохраняет введённое: пометка о несохранённых правках остаётся.
  const test = () => { const was = S.dirty; act(async () => { try { return (await api("POST", "/api/router/test", body())).router; } catch (e) { throw errs(e); } }, (who) => t("rosTestOk", { who })).then(() => { if (was) { S.dirty = true; renderMain(); } }); };
  const syncNow = () => act(async () => { S.ros = await api("POST", "/api/router/sync"); }, t("rosSynced"));
  const modeName = (m) => t("rosMode_" + m);
  const linked = sv.mode !== "off" && (sv.pass_set || sv.mode === "bgp");
  const secs = {
    state: () => [
      !linked && panel({}, h("div", { class: "empty" }, icon("link", 28), h("strong", {}, t("rosNotLinked")), h("p", {}, t("rosNotLinkedHint")), h("div", { class: "actions" }, h("a", { class: "btn btn-primary", href: "#/router/connect" }, t("rosGoConnect"))))),
      linked && panel({ title: t("tabState"), hint: st.router || t("rosNoRouter"), actions: h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy || S.dirty || !!st.fill, onclick: syncNow }, icon("restart", 16), t("rosSyncNow")) },
        st.last_error && note("error", st.last_error), rosOver(st),
        st.fill && h("div", { class: "src-load ros-fill", role: "status" }, h("div", { class: "sub-bar" }, h("span", { class: "sub-bar-fill w-" + Math.min(100, Math.floor((20 * st.fill.done) / st.fill.total) * 5) })), h("small", {}, t("rosFill", { a: fmtNum(st.fill.done), b: fmtNum(st.fill.total) }))),
        defs([t("rosModeLabel"), modeName(st.mode || sv.mode)], [t("rosStatic"), String(st.static || 0), st.dropped ? t("rosDropped", { n: fmtNum(st.dropped) }) : t("rosStaticNote")],
          [t("rosDynamic"), String(st.dynamic || 0), t("rosDynamicNote")], [t("rosDomains"), String(st.domains || 0), st.forward_to ? t("rosFwdTo", { ip: st.forward_to }) : t("rosDnsOff")])),
      linked && sv.mode === "bgp" && panel({ title: "BGP" }, defs([t("colState"), h("span", { class: "pill " + ({ established: "pill-on", error: "pill-off", connecting: "pill-warn" }[bgp.state] || "pill-idle") }, t("rosBgp_" + (bgp.state || "idle")))],
        [t("rosAnnounced"), String(bgp.announced || 0)], bgp.last_error && [t("rosBgpErr"), bgp.last_error]))],
    connect: () => panel({ title: t("rosConnect"), hint: t("rosConnectHint"), actions: h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy, onclick: test }, icon("activity", 16), t("rosTest")) },
      rows(null, row("ros-url", t("rosURL"), t("rosURLHint"), inp("ros-url", "url", { ph: "https://192.168.253.1" })), row("ros-user", t("rosUser"), null, inp("ros-user", "user")),
        row("ros-pass", t("rosPass"), t("rosPassHint"), inp("ros-pass", "pass", { type: "password", ph: sv.pass_set ? t("rosPassKept") : "" })),
        row("ros-pin", t("rosPin"), t("rosPinHint"), inp("ros-pin", "pin_sha256", { ph: "sha256//…" })),
        row("ros-ins", t("rosInsecure"), t("rosInsecureHint"), sw("ros-ins", ed.insecure, (on) => { ed.insecure = on; dirty(); }))),
      more("ros-user", t("rosOnRouter"), t("rosOnRouterSub"), h("pre", { class: "code" }, rosScript(ed, st)))),
    sync: () => panel({ title: t("rosSyncT"), hint: t("rosModeHint_" + ed.mode) },
      rows(null, row("ros-mode", t("rosModeLabel"), null, h("select", { id: "ros-mode", onchange: (e) => { ed.mode = e.target.value; dirty(); renderMain(); } }, ["off", "address_list", "bgp"].map((m) => h("option", { value: m, selected: ed.mode === m }, modeName(m))))),
        row("ros-list", t("rosList"), t("rosListHint"), inp("ros-list", "address_list")),
        row("ros-dns", t("rosSyncDNS"), t("rosSyncDNSHint"), sw("ros-dns", ed.sync_dns, (on) => { ed.sync_dns = on; dirty(); }))),
      ed.mode === "bgp" && note("warn", t("rosBgpLeak")), ed.mode === "bgp" && !sv.pass_set && note("info", t("rosBgpNoPass")),
      ed.mode === "bgp" && rows("BGP", row("ros-las", t("rosLocalAS"), null, inp("ros-las", "bgp_local_as", { num: true })), row("ros-ras", t("rosRemoteAS"), null, inp("ros-ras", "bgp_remote_as", { num: true })), row("ros-peer", t("rosPeer"), t("rosPeerHint"), inp("ros-peer", "bgp_peer", { ph: "192.168.253.1" }))),
      more("ros-lim", t("moreLimits"), t("rosLimSum", { a: ed.static_limit, b: ed.domain_limit, c: ed.dynamic_minutes }), rows(null,
        row("ros-fwd", t("rosFwd"), t("rosFwdHint"), inp("ros-fwd", "forward_to", { ph: "192.168.253.2" })), row("ros-lim", t("rosLimit"), null, inp("ros-lim", "static_limit", { num: true })),
        row("ros-dlim", t("rosDomLimit"), null, inp("ros-dlim", "domain_limit", { num: true })), row("ros-dyn", t("rosDynMin"), null, inp("ros-dyn", "dynamic_minutes", { num: true }))))),
    setup: () => rosSetupPanel(v, sv, st),
  };
  return h("div", { class: "stack" }, head(), !v.gateway && note("warn", t("rosNoGateway")),
    h("form", { onsubmit: (e) => { e.preventDefault(); save(); } }, railed("RouterOS", [["#/router/state", "activity", t("tabState"), r.tab === "state", st.last_error ? "crit" : linked ? "on" : ""], ["#/router/connect", "key", t("rosConnect"), r.tab === "connect"], ["#/router/sync", "restart", t("rosSyncT"), r.tab === "sync"], ["#/router/setup", "wrench", t("rosSetupT"), r.tab === "setup"]], secs[r.tab]())),
    savebar(save, revertPage(reset)));
}
// Настройка роутера одной командой. Имя списка берётся из сохранённых настроек, а не из формы: роутер должен
// получить то, с чем контейнер реально синхронизирует список.
function rosSetupPanel(v, sv, st) {
  if (!v.gateway) return panel({ title: t("rosSetupTitle") }, h("p", { class: "hint" }, t("rosNoGateway")));
  const su = S.rosSetup || (S.rosSetup = { all: false, iif: "" });
  const cmdText = () => rosFetchCmd(v.setup, sv, st, su);
  const pre = h("pre", { class: "code", id: "ros-su-cmd" }, cmdText() || "—");
  const bad = h("p", { class: "hint", id: "ros-su-bad", hidden: !!cmdText() }, t("rosSetupBad"));
  const redraw = () => { const c = cmdText(); pre.textContent = c || "—"; bad.hidden = !!c; };
  const copy = async () => { const c = cmdText(); if (!c) return; const ok = await copyText(c, pre); say(ok ? "ok" : "error", t(ok ? "rosSetupCopied" : "rosSetupCopyFail")); renderFlash(); };
  return panel({ id: "ros-setup", title: t("rosSetupTitle"), hint: t("rosSetupSub"), actions: h("button", { class: "btn btn-primary", type: "button", id: "ros-su-copy", onclick: copy }, icon("copy", 16), t("rosSetupCopy")) },
    rows(null, row("ros-su-mode", t("rosSetupMode"), null, h("select", { id: "ros-su-mode", "data-nodirty": "", onchange: (e) => { su.all = e.target.value === "all"; redraw(); } },
      h("option", { value: "list", selected: !su.all }, t("rosSetupModeList", { list: (sv.address_list || "").trim() || "awg31" })), h("option", { value: "all", selected: su.all }, t("rosSetupModeAll")))),
    row("ros-su-iif", t("rosSetupIIF"), t("rosSetupIIFHint"), h("input", { id: "ros-su-iif", class: "mono", type: "text", "data-nodirty": "", value: su.iif, autocomplete: "off", spellcheck: "false", maxlength: 64, oninput: (e) => { su.iif = e.target.value; redraw(); } }))),
    bad, pre, h("p", { class: "hint" }, t("rosSetupNote")));
}

/* ---------- мастер первой настройки ---------- */
const WZ_OFF = "awg31_wizard_off";
function wizardOff() { try { localStorage.setItem(WZ_OFF, "1"); } catch (_) { /* хранилище закрыто */ } }
// После первого входа мастер открывается сам; закрытый человеком больше не навязывается.
function wizardAuto() {
  let off = false;
  try { off = localStorage.getItem(WZ_OFF) === "1"; } catch (_) { /* хранилище закрыто */ }
  if (!off && S.data && !profiles().length && onPage("overview")) { history.replaceState(null, "", "#/start"); S.route = parseRoute(); enterPage("start"); }
}
// Пароль для пользователя awg31 на роутере: человеку его придумывать и помнить незачем.
function wizardPass() {
  const abc = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789", out = [];
  while (out.length < 24) for (const b of crypto.getRandomValues(new Uint8Array(32))) if (b < 228 && out.length < 24) out.push(abc[b % 57]);
  return out.join("");
}
// Шаги: в обычном Docker (не шлюз) правил и роутера нет.
function wizardSteps() {
  const n = (S.data && S.data.network) || {};
  return n.gateway ? ["tunnel", "rules", "router", "check"] : ["tunnel", "check"];
}
const wzClients = () => profiles().filter((p) => !p.server);
function wizardState() {
  if (S.wz) return S.wz;
  const list = wzClients();
  S.wz = { step: list.length ? "rules" : "tunnel", mode: "sub", name: "", conf: "", url: "", file: "", goal: "", topics: [], pass: "", host: "", linked: false, error: "" };
  if (!wizardSteps().includes(S.wz.step)) S.wz.step = "check";
  return S.wz;
}
function wizardGo(step) { const w = wizardState(); w.step = step; w.error = ""; S.dirty = false; renderMain(); const el = document.getElementById("wz-title"); if (el) el.focus({ preventScroll: true }); window.scrollTo(0, 0); }
const wzNext = (d) => { const a = wizardSteps(); return a[a.indexOf(wizardState().step) + d]; };
// Действие шага: ошибка остаётся на шаге, введённое не теряется.
async function wizardRun(fn, next) {
  const w = wizardState();
  if (S.busy) return;
  S.busy = true; w.error = ""; w.wait = true; renderMain();
  try { await fn(); } catch (e) {
    S.busy = false; w.wait = false;
    if (e.status === 401) { S.auth = { configured: true, authenticated: false }; render(); return; }
    w.error = e.message; renderMain(); return;
  }
  S.busy = false; w.wait = false; S.dirty = false;
  await refresh(true);
  if (next) wizardGo(next); else renderMain();
}

function pageStart() {
  const w = wizardState(), steps = wizardSteps(), at = steps.indexOf(w.step), last = at === steps.length - 1;
  const leave = () => { wizardOff(); S.wz = null; go("/"); };
  const body = { tunnel: wizardTunnel, rules: wizardRules, router: wizardRouter, check: wizardCheck }[w.step](w);
  const done = (k) => (k === "tunnel" ? wzClients().length > 0 : steps.indexOf(k) < at);
  return h("div", { class: "stack wz" }, heading(t("console"), t("wzTitle"), null, h("button", { class: "btn btn-secondary", type: "button", onclick: leave }, icon("x", 16), t("wzClose"))),
    h("ol", { class: "wz-steps", "aria-label": t("wzTitle") }, steps.map((k, i) => h("li", { class: i === at ? "is-cur" : done(k) ? "is-done" : "", "aria-current": i === at ? "step" : null },
      h("span", { class: "step-n" }, done(k) && i !== at ? icon("check", 16) : String(i + 1)), h("span", {}, t("wzS_" + k))))),
    h("section", { class: "card pnl" }, h("div", { class: "pnl-head" }, h("div", { class: "pnl-t" }, h("h2", { id: "wz-title", tabindex: "-1" }, body.title), h("p", { class: "hint" }, body.hint))),
      w.error && note("error", w.error), body.content,
      h("div", { class: "actions form-actions" }, at > 0 && h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy, onclick: () => wizardGo(wzNext(-1)) }, t("wzBack")),
        body.skip && h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy, onclick: () => wizardGo(wzNext(1)) }, t("wzSkip")),
        h("button", { class: "btn btn-primary", type: "button", id: "wz-next", disabled: S.busy || body.blocked, onclick: last ? leave : body.next }, icon(last ? "check" : "arrow", 16), w.wait ? t("wzWait") : last ? t("wzDone") : body.label || t("wzNext")))));
}

function wizardTunnel(w) {
  const have = wzClients(), taken = profiles().map((p) => p.name);
  if (have.length && !w.more) {
    return { title: t("wzTunHave"), hint: t("wzTunHaveH"), next: () => wizardGo(wzNext(1)),
      content: h("ul", { class: "wz-checks" }, have.map((p) => wzLine(...wzTunnelState(p))), h("li", { class: "wz-add" }, h("button", { class: "btn btn-secondary btn-small", type: "button", onclick: () => { w.more = true; renderMain(); } }, icon("plus", 16), t("wzTunMore")))) };
  }
  if (!w.name) { let i = 0; while (taken.includes("awg" + i)) i++; w.name = "awg" + i; }
  const pick = (id, ico) => h("button", { type: "button", class: "pick", "aria-pressed": String(w.mode === id), onclick: () => { w.mode = id; renderMain(); } }, icon(ico, 20), h("span", {}, h("b", {}, t(id === "sub" ? "modeSub" : "modeConf")), h("small", {}, t(id === "sub" ? "modeSubH" : "modeConfH"))));
  const inp = (id, key, o) => h("input", { id, "data-nodirty": "", value: w[key], autocomplete: "off", spellcheck: "false", oninput: (e) => { w[key] = e.target.value; }, ...o });
  const area = h("textarea", { id: "wz-conf", "data-nodirty": "", spellcheck: "false", autocomplete: "off", placeholder: t("cfgPlaceholder"), oninput: (e) => { w.conf = e.target.value; } }, w.conf);
  const file = h("input", { type: "file", id: "wz-file", hidden: true, accept: ".conf,text/plain", "data-nodirty": "", onchange: async (e) => {
    const f = e.target.files[0]; if (!f) return;
    if (f.size > 64 * 1024) { w.error = t("toolTooBig"); renderMain(); return; }
    w.conf = await f.text(); w.error = ""; const n = f.name.replace(/\.conf$/i, "").replace(/[^A-Za-z0-9_-]/g, "").slice(0, 15); if (n && !taken.includes(n)) w.name = n;
    renderMain();
  } });
  const create = () => wizardRun(async () => {
    const name = w.name.trim(), enc = encodeURIComponent(name);
    if (!name) throw new Error(t("needName"));
    if (taken.includes(name) && name !== w.made) throw new Error(t("wzTaken", { name }));
    w.made = name; // повтор после ошибки правит тот же профиль, а не заводит второй
    if (w.mode === "sub") {
      if (!w.url.trim()) throw new Error(t("wzNeedURL"));
      await api("PUT", "/api/subscriptions/" + enc, { url: w.url.trim(), interval_min: 15 });
      await api("POST", "/api/subscriptions/" + enc + "/sync");
    } else {
      if (!w.conf.trim()) throw new Error(t("cfgEmpty"));
      await api("PUT", "/api/profiles/" + enc, { content: w.conf });
    }
    try { await api("POST", "/api/profiles/" + enc + "/up"); } catch (e) { if (e.status !== 409) throw e; } // 409 — уже поднят
    w.conf = w.url = w.name = w.made = ""; w.more = false;
  }, wzNext(1));
  return { title: t("wzTunT"), hint: t("wzTunH"), next: create, label: t("wzConnect"),
    content: [h("div", { class: "picks", role: "group", "aria-label": t("newSub") }, pick("sub", "link"), pick("conf", "file")),
      rows(null, w.mode === "sub" && row("wz-url", t("subUrl"), t("wzURLH"), inp("wz-url", "url", { type: "url", placeholder: t("subUrlNew") })), row("wz-name", t("profileName"), t("nameHint"), inp("wz-name", "name", { class: "mono", maxlength: "15" }))),
      w.mode === "conf" && h("div", { class: "field" }, h("div", { class: "wz-lab" }, h("label", { for: "wz-conf" }, ".conf"), file, h("button", { class: "btn btn-secondary btn-small", type: "button", onclick: () => file.click() }, icon("upload", 16), t("wzFile"))), area)] };
}

const WZ_RU = "#@ Россия | ru\nDIRECT geosite:loyalsoldier:category-ru\nDIRECT geoip:loyalsoldier:ru\n";
const wzTopicRule = (k) => "#@ " + topicName(k) + "\nPROXY geosite:iplist:" + k + "\nPROXY geoip:iplist:" + k + "\n";
function wizardRules(w) {
  if (!S.pol) return { title: t("wzRulT"), hint: t("wzRulH"), blocked: true, content: h("div", { class: "loading" }, t("loading")) };
  const cur = S.pol.settings, text = cur.rules || "", count = RULES.blocks(RULES.parse(text)).length;
  if (!w.goal) w.goal = !cur.enabled ? (count ? "pick" : "") : cur.default_action === "proxy" ? "ru" : "pick";
  const has = (k) => text.includes("geosite:iplist:" + k + "\n") || text.endsWith("geosite:iplist:" + k);
  const goal = (id, ico) => h("button", { type: "button", class: "pick", "aria-pressed": String(w.goal === id), onclick: () => { w.goal = id; w.error = ""; renderMain(); } }, icon(ico, 20), h("span", {}, h("b", {}, t("wzG_" + id)), h("small", {}, t("wzGH_" + id))));
  const add = w.goal === "pick" ? w.topics.filter((k) => !has(k)) : [];
  const save = () => {
    if (w.goal === "pick" && !add.length && !count) { w.error = t("wzNeedTopic"); renderMain(); return; }
    wizardRun(async () => {
      let rules = text;
      const glue = (x) => { rules = (rules.trim() ? rules.replace(/\n*$/, "\n\n") : "") + x; };
      add.forEach((k) => glue(wzTopicRule(k)));
      if (w.goal === "ru" && !/^\s*DIRECT(@\S+)?\s+geoip:(\w+:)?ru\s*$/m.test(rules)) glue(WZ_RU);
      const r = await api("PUT", "/api/policy", { ...cur, rules, enabled: w.goal !== "all", default_action: w.goal === "ru" ? "proxy" : w.goal === "pick" ? "direct" : cur.default_action });
      S.pol = r; S.polEdit = null; w.topics = [];
    }, wzNext(1));
  };
  return { title: t("wzRulT"), hint: t("wzRulH"), next: save, blocked: !w.goal, skip: count > 0, content: [
    h("div", { class: "picks wz-goals", role: "group", "aria-label": t("wzRulT") }, goal("pick", "filter"), goal("ru", "route"), goal("all", "shield")),
    count > 0 && note("info", t("wzRulHave", { n: count })),
    w.goal === "pick" && h("div", { class: "wz-topics", role: "group", "aria-label": t("pkTopics") }, Object.keys(SVC.topics).filter((k) => k !== "porn" && k !== "casino").map((k) => {
      const old = has(k), on = old || w.topics.includes(k);
      return h("button", { type: "button", class: "pk-item", "aria-pressed": String(on), disabled: old, "data-key": k, onclick: () => { w.topics = on ? w.topics.filter((x) => x !== k) : [...w.topics, k]; renderMain(); const el = document.querySelector('.wz-topics [data-key="' + k + '"]'); if (el) el.focus(); } },
        rtTile(tagTile(k, topicName(k), SVC.icons[k] ? { icon: k, id: "" } : null, "iplist")), h("span", { class: "pk-name" }, h("span", {}, topicName(k)), old && h("small", {}, t("pkInRules"))), h("span", { class: "pk-mark" }, on && icon("check", 14)));
    })),
    w.goal === "pick" && h("p", { class: "hint" }, t("wzTopicsH")), w.goal === "ru" && h("p", { class: "hint" }, t("wzRuH"))] };
}

// Роутер посылает в контейнер либо только адреса из списка, либо весь трафик сети.
const wzAll = () => { const c = (S.pol && S.pol.settings) || {}; return !c.enabled || c.default_action === "proxy"; };
function wizardRosCmd(w) {
  const v = S.ros, sv = v.settings || {}, st = v.status || {}, q = JSON.stringify;
  const setup = rosFetchCmd(v.setup, sv, st, { all: wzAll(), iif: "" });
  if (wzAll()) return setup;
  const cip = st.container_ip || (v.setup && !/^(127\.|\[|localhost)/.test(v.setup.addr) ? v.setup.addr.replace(/:\d+$/, "") : "") || "192.168.253.2", crt = "awg31-www";
  return [":if ([:len [/user/group/find name=awg31]] = 0) do={ /user/group/add name=awg31 policy=read,write,api,rest-api }",
    ":if ([:len [/user/find name=awg31]] = 0) do={ /user/add name=awg31 group=awg31 address=" + cip + "/32 password=" + q(w.pass) + " } else={ /user/set [/user/find name=awg31] group=awg31 address=" + cip + "/32 password=" + q(w.pass) + " }",
    ":if ([:len [/certificate/find name=" + crt + "]] = 0) do={ /certificate/add name=" + crt + " common-name=router days-valid=3650; /certificate/sign " + crt + " }",
    // уже включённую службу не трогаем: у неё могут быть свой сертификат и список адресов
    ":if ([:len [/ip/service/find name=www-ssl disabled=yes]] > 0) do={ /ip/service/set www-ssl certificate=" + crt + " address=" + cip + "/32 disabled=no }",
    setup].join("\n");
}
function wizardRouter(w) {
  const all = wzAll();
  if (!S.ros || !S.pol) return { title: t("wzRosT"), hint: t("wzRosH"), blocked: true, content: h("div", { class: "loading" }, t("loading")) };
  if (!w.pass) w.pass = wizardPass();
  const sv = S.ros.settings || {}, linked = sv.mode !== "off" && sv.pass_set;
  if (!w.host) w.host = "https://" + (S.ros.router_ip || rosHost(sv) || "192.168.253.1");
  if (linked && !all && !w.again) {
    return { title: t("wzRosHave"), hint: t("wzRosHaveH"), next: () => wizardGo(wzNext(1)),
      content: h("ul", { class: "wz-checks" }, wzLine(...wzRouterState()), h("li", { class: "wz-add" }, h("button", { class: "btn btn-secondary btn-small", type: "button", onclick: () => { w.again = true; renderMain(); } }, icon("restart", 16), t("wzRosAgain")))) };
  }
  const cmd = wizardRosCmd(w), pre = h("pre", { class: "code", id: "wz-cmd" }, cmd);
  const copy = async () => { const ok = await copyText(cmd, pre); say(ok ? "ok" : "error", t(ok ? "rosSetupCopied" : "rosSetupCopyFail")); renderFlash(); };
  const link = () => wizardRun(async () => {
    const url = w.host.trim().replace(/\/+$/, ""), base = { ...sv, url, user: "awg31", pass: w.pass, insecure: false };
    delete base.pass_set;
    let pin;
    try { pin = (await api("POST", "/api/router/pin", { url })).pin; } catch (e) { if (e.status === 401) throw e; throw new Error(t("wzRosNoTLS", { err: e.message })); }
    base.pin_sha256 = pin;
    await api("POST", "/api/router/test", base);
    S.ros = await api("PUT", "/api/router", { ...base, mode: "address_list" });
    S.rosEdit = null; w.again = false;
  }, wzNext(1));
  return { title: t("wzRosT"), hint: t(all ? "wzRosHAll" : "wzRosH"), next: all ? () => wizardGo(wzNext(1)) : link, label: all ? "" : t("wzRosCheck"), skip: !all, content: [
    h("ol", { class: "steps wz-how" }, [["1", t("wzRos1"), t("wzRos1H")], ["2", t("wzRos2"), t(all ? "wzRos2HAll" : "wzRos2H")]].map(([n, a, b]) => h("li", {}, h("span", { class: "step-n" }, n), h("div", {}, h("b", {}, a), h("p", { class: "hint" }, b)), n === "1" && h("button", { class: "btn btn-secondary", type: "button", id: "wz-copy", onclick: copy }, icon("copy", 16), t("rosSetupCopy"))))),
    pre, !all && rows(null, row("wz-host", t("rosURL"), t("wzHostH"), h("input", { id: "wz-host", class: "mono", "data-nodirty": "", value: w.host, autocomplete: "off", spellcheck: "false", oninput: (e) => { w.host = e.target.value; } }))),
    h("p", { class: "info-line" }, icon("lock", 16), h("span", {}, t(all ? "wzRosSafeAll" : "wzRosSafe")))] };
}

// Строка проверки: [состояние ok|wait|bad, название, пояснение, ссылка]
function wzLine(state, title, text, href) {
  return h("li", { class: "is-" + state }, h("span", { class: "wz-ico" }, state === "wait" ? h("i", { class: "wz-spin" }) : icon(state === "ok" ? "check" : "alert", 16)),
    h("div", {}, h("b", {}, title), h("p", { class: "hint" }, text)), href && state !== "ok" && h("a", { class: "btn btn-secondary btn-small", href }, t("startOpen")));
}
function wzTunnelState(p) {
  const a = agg(p), url = "#/p/" + encodeURIComponent(p.name), title = t("wzCTun", { name: p.name });
  if (!p.up) return ["bad", title, t("wzCDown"), url];
  if (!a.hs) return ["wait", title, t("wzCHand"), url];
  return p.ping_ms ? ["ok", title, t("wzCPing", { n: p.ping_ms })] : ["ok", title, t("wzCHs", { ago: fmtAgo(a.hs) })];
}
function wzRouterState() {
  const v = S.ros || {}, st = v.status || {}, sv = v.settings || {}, title = t("wzCRos");
  if (sv.mode === "off" || !sv.pass_set) return ["bad", title, t("wzCRosNo"), "#/router/connect"];
  if (st.last_error) return ["bad", title, st.last_error, "#/router/state"];
  if (st.fill) return ["wait", title, t("rosFill", { a: fmtNum(st.fill.done), b: fmtNum(st.fill.total) })];
  if (!st.router) return ["wait", title, t("wzCSync")];
  return ["ok", title, t("wzCRosOk", { who: st.router, n: fmtNum((st.static || 0) + (st.dynamic || 0)) })];
}
function wizardCheck(w) {
  const net = (S.data && S.data.network) || {}, lines = [], list = wzClients();
  if (!list.length) lines.push(["bad", t("wzCTunNo"), t("wzCTunNoH"), "#/new"]);
  list.forEach((p) => lines.push(wzTunnelState(p)));
  if (net.gateway && S.pol) {
    const c = S.pol.settings, st = S.pol.stats || {}, err = (S.pol.geo_sources || []).find((x) => x.error && x.used);
    if (!c.enabled) lines.push(["ok", t("wzCRules"), t("wzGH_all")]);
    else if (st.last_error) lines.push(["bad", t("wzCRules"), st.last_error, "#/policy"]);
    else if (S.pol.geo_busy) lines.push(["wait", t("wzCRules"), t("geoBusyNote")]);
    else if (err) lines.push(["bad", t("wzCRules"), geoName(err.tag) + ": " + err.error, "#/lists/geo"]);
    else lines.push(["ok", t("wzCRules"), t("wzCRulesOk", { n: st.rules || 0, r: fmtNum(st.routes || 0) })]);
  }
  if (net.gateway && S.ros && !wzAll()) lines.push(wzRouterState());
  const bad = lines.some((x) => x[0] === "bad"), wait = lines.some((x) => x[0] === "wait");
  const text = t(bad ? "wzCBad" : wait ? "wzCWait" : net.gateway ? "wzCOk" : "wzCOkDocker");
  announce(text);
  return { title: t("wzChkT"), hint: text, content: h("ul", { class: "wz-checks" }, lines.map((x) => wzLine(...x))) };
}

/* ---------- уведомления о событиях ---------- */
const NT_EVENTS = ["tunnel_down", "tunnel_up", "failover_switch", "no_tunnels", "subscription_error", "subscription_traffic", "subscription_expiry", "geo_error", "new_version", "login_new", "login_brute"];
const ntEditOf = (s) => ({ enabled: !!s.enabled, kind: s.kind || "telegram", chat_id: s.chat_id || "", name: s.name || "", lang: s.lang || lang,
  mute: [...(s.mute || [])], token: "", url: "" });

async function loadNotify(quiet) {
  try {
    S.nt = await api("GET", "/api/notify");
    if (!keepDraft(S.ntEdit)) S.ntEdit = ntEditOf(S.nt.settings);
  } catch (e) {
    if (!quiet) { say("error", e.message); renderFlash(); }
  }
  if (onPage("notify") && !S.dirty && !S.busy && !interacting()) renderMain();
}

function pageNotify() {
  if (!S.nt || !S.ntEdit) { loadNotify(); return loadingPage("notify"); }
  const v = S.nt, set = v.settings, ed = S.ntEdit, st = v.status || {};
  const dirty = () => { S.dirty = true; };
  const inp = (id, key, opts = {}) => h("input", { id, type: opts.type || "text", class: opts.mono === false ? "" : "mono", value: ed[key] || "", placeholder: opts.ph || "",
    autocomplete: opts.type === "password" ? "new-password" : "off", spellcheck: "false", maxlength: opts.max || 2048, oninput: (e) => { ed[key] = e.target.value; dirty(); } });
  const reset = () => { S.ntEdit = ntEditOf(S.nt.settings); };
  const save = () => act(async () => { S.nt = await api("PUT", "/api/notify", ed); reset(); }, t("ntSaved"));
  const test = () => { const was = S.dirty; act(async () => { S.nt = await api("POST", "/api/notify/test", ed); }, t("ntTestOk")).then(() => { if (was) { S.dirty = true; renderMain(); } }); };
  const toggle = (type, on) => { ed.mute = on ? ed.mute.filter((x) => x !== type) : [...ed.mute.filter((x) => x !== type), type]; dirty(); };
  const when = (iso) => (iso && new Date(iso).getFullYear() > 2000 ? fmtDate(iso) : "—");
  const tg = ed.kind === "telegram";
  // Токен и адрес не возвращаются с сервера: пустое поле означает «оставить прежний».
  const kept = tg ? set.kind === "telegram" && set.token_set : set.kind === ed.kind && set.url_set;
  const tried = st.last_attempt && new Date(st.last_attempt).getFullYear() > 2000;
  return h("div", { class: "stack" }, sectionHead("notify"),
    h("form", { class: "stack", onsubmit: (e) => { e.preventDefault(); save(); } },
      panel({ title: t("ntWhere"), hint: t("ntDirect"), actions: h("button", { class: "btn btn-secondary", type: "button", disabled: S.busy, onclick: test }, icon("activity", 16), t("ntTest")) },
        rows(null, row("nt-on", t("ntEnabled"), t("ntLimit"), sw("nt-on", ed.enabled, (on) => { ed.enabled = on; dirty(); })),
          row("nt-kind", t("ntKind"), null, h("select", { id: "nt-kind", onchange: (e) => { ed.kind = e.target.value; dirty(); renderMain(); } }, ["telegram", "json", "text"].map((k) => h("option", { value: k, selected: ed.kind === k }, t("ntKind_" + k))))),
          tg && row("nt-token", t("ntToken"), t("ntTokenHint"), inp("nt-token", "token", { type: "password", ph: kept ? t("ntTokenKept") : "123456789:AA…", max: 200 })),
          tg && row("nt-chat", t("ntChat"), t("ntChatHint"), inp("nt-chat", "chat_id", { ph: "-1001234567890", max: 64 })),
          !tg && row("nt-url", t("ntURL"), t("ntURLHint_" + ed.kind), inp("nt-url", "url", { type: "password", ph: kept ? t("ntURLKept", { url: set.url_masked || "" }) : "https://…" })),
          row("nt-lang", t("ntLang"), null, h("select", { id: "nt-lang", onchange: (e) => { ed.lang = e.target.value; dirty(); } }, ["ru", "en"].map((k) => h("option", { value: k, selected: ed.lang === k }, t("ntLang_" + k))))),
          row("nt-name", t("ntName"), t("ntNameHint"), inp("nt-name", "name", { mono: false, max: 40 })))),
      panel({ title: t("ntEvents") }, h("div", { class: "switches" }, NT_EVENTS.map((ev) => h("label", {}, h("span", {}, t("ntEv_" + ev)), sw("nt-" + ev, !ed.mute.includes(ev), (on) => toggle(ev, on))))))),
    tried && panel({ title: t("ntStatus") }, defs([t("ntLastEvent"), NT_EVENTS.concat("test").includes(st.last_event) ? t("ntEv_" + st.last_event) : st.last_event || "—"], [t("ntLastOk"), when(st.last_ok)],
      [t("ntCounts"), [st.sent || 0, st.failed || 0, (st.dropped || 0) + (st.suppressed || 0)].join(" / ")], st.last_error && [t("ntLastErr"), foReason(st.last_error)])),
    savebar(save, revertPage(reset)));
}

/* ---------- вход и первичная настройка ---------- */
function authView(mode) {
  const setup = mode === "setup";
  const token = h("input", { id: "au-token", type: "text", autocomplete: "off", spellcheck: "false", class: "mono" });
  // При входе поле пустое: логин задан при первичной настройке и может быть любым. "admin" подставляется
  // только при создании администратора.
  const user = h("input", { id: "au-user", type: "text", autocomplete: "username", value: setup ? "admin" : "" });
  const pw = h("input", { id: "au-pw", type: "password", autocomplete: setup ? "new-password" : "current-password" });
  const rep = h("input", { id: "au-rep", type: "password", autocomplete: "new-password" });
  const err = h("div", { class: "flash error", role: "alert", hidden: true });
  const fail = (text) => { err.hidden = false; err.replaceChildren(icon("alert", 18), h("div", { class: "msg" }, text)); };
  const submit = async (e) => {
    e.preventDefault();
    err.hidden = true;
    if (setup && pw.value !== rep.value) { fail(t("passwordsDiffer")); return; }
    try {
      if (setup) await api("POST", "/api/auth/setup", { setup_token: token.value.trim(), user: user.value.trim(), password: pw.value });
      else await api("POST", "/api/auth/login", { user: user.value.trim(), password: pw.value });
      pw.value = rep.value = "";
      await boot();
    } catch (ex) { fail(ex.message); pw.value = ""; pw.focus(); }
  };
  return h("div", { class: "auth-wrap" },
    h("section", { class: "auth-hero" }, h("div", { class: "eyebrow" }, t("console")), h("h1", {}, setup ? t("setupTitle") : t("loginTitle")), h("p", {}, t("loginLead")),
      h("ul", {}, [["server", "f1"], ["link", "f2"], ["shield", "f3"]].map(([i, k]) => h("li", {}, icon(i, 18), t(k))))),
    h("section", { class: "auth-card" }, h("div", { class: "mark" }, icon("lock", 26)),
      h("div", { class: "eyebrow" }, setup ? t("setupEyebrow") : t("accessEyebrow")),
      h("h2", {}, setup ? t("setupTitle") : t("accessTitle")), h("p", { class: "lead" }, setup ? t("setupLead") : t("accessLead")),
      h("form", { onsubmit: submit },
        err,
        setup && h("div", { class: "field" }, h("label", { for: "au-token" }, t("setupToken")), token),
        h("div", { class: "field" }, h("label", { for: "au-user" }, t("user")), user),
        h("div", { class: "field" }, h("label", { for: "au-pw" }, setup ? t("passwordNew") : t("password")), pw),
        setup && h("div", { class: "field" }, h("label", { for: "au-rep" }, t("passwordRepeat")), rep),
        h("button", { class: "btn btn-primary btn-block", type: "submit" }, setup ? t("createAdmin") : t("signIn"), icon("arrow", 16)))));
}

/* ---------- запуск ---------- */
render();
boot();
setInterval(() => {
  if (S.auth && S.auth.authenticated && document.visibilityState === "visible" && !S.busy) {
    refresh(true);
    if (S.route && S.route.page === "failover") loadFailover(true);
    if (S.route && S.route.page === "groups") loadGroups(true);
    if (onPage("policy", "lists", "devices") && !S.dirty) loadPolicy(true);
    if (onPage("router", "start")) loadRouter(true);
    if (onPage("start")) loadPolicy(true);
    if (onPage("access")) loadSessions(true);
    if (onPage("backup")) loadCopies(true);
    if (S.route && S.route.page === "notify") loadNotify(true);
    if (S.route && S.route.page === "log") loadLog(true);
    loadMonitor(true);
    if (onPage("map", "overview")) loadFlows(true);
    if (S.route && S.route.page === "policy" && !S.dirty) loadFlows(true);
  }
}, 5000);
