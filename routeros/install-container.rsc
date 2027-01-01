# ============================================================================
#  install-container.rsc — установка awg31 обычным контейнером RouterOS (без /app), без вопросов.
#  Установка с меню, где всё можно выбрать: install.rsc (он вызывает этот файл).
#  arm64, arm (ARMv7) и x86_64 (CHR), RouterOS 7.20+. Повторный запуск ничего не дублирует.
#
#  ОДНОЙ КОМАНДОЙ (ничего скачивать и править вручную не нужно; скрипт сам выберет диск, скачает
#  образ, применит правила роутера и в конце напечатает адрес консоли и токен первичной настройки):
#    /tool/fetch url="https://raw.githubusercontent.com/stepm65/awg31-docker/v0.18.0/routeros/install-container.rsc" dst-path=install-container.rsc check-certificate=yes-without-crl; /import install-container.rsc
#  Если fetch отвечает ошибкой сертификата, включите встроенные корневые сертификаты
#  (/certificate/settings/set builtin-trust-anchors=trusted, RouterOS 7.19+; в новых версиях
#  параметр может называться builtin-trust-store: /certificate/settings/print) либо загрузите файл
#  с компьютера в Files и выполните /import install-container.rsc.
#
#  ДО ЗАПУСКА нужен только пакет container и включённый режим контейнеров (скрипт проверяет и
#  подсказывает, чего не хватает):
#    /system/device-mode/update container=yes — подтвердить кнопкой или выключением питания
#    (CHR: выключить и включить ВМ); пакет container — Extra packages с mikrotik.com/download.
#
#  Параметры (необязательные) задаются переменными ПЕРЕД запуском, файл править не нужно:
#    :global AWG31DISK "usb1"        диск для образа и данных (слот из /disk/print); "" — встроенная
#                                    память; "ram" — образ в оперативной памяти, на встроенной только
#                                    настройки (после перезагрузки образ скачивается снова сам).
#                                    По умолчанию auto: где контейнер стоит сейчас, иначе первый диск
#                                    не tmpfs со 100 МиБ свободного места, иначе встроенная память
#    :global AWG31TAR "awg31-0.18.0-linux-amd64.tar"   офлайн или если ghcr.io недоступен: свой .tar,
#                                    уже лежащий на роутере (скачайте его на компьютере со страницы
#                                    релиза и загрузите в Files; сам роутер файлы релиза GitHub скачать
#                                    не может: /tool/fetch не принимает ответ github.com)
#    :global AWG31DATADIR "awg31/data"   куда класть данные (профили, пароль, сертификат)
#    :global AWG31IMAGE "<имя:тег>"  другой образ из реестра (своё зеркало, другая версия)
#    :global AWG31NOCHECK true       не проверять заранее, что образ есть в реестре
#    :global AWG31NOSUM true         выполнить router-setup.rsc от контейнера, даже если RouterOS не может сверить сумму
#    :global AWG31UPGRADE true       обновить существующий контейнер образом из реестра
#    :global AWG31KEEPTAR true       не удалять .tar после распаковки (нужно, если root-dir на tmpfs)
#    :global AWG31ARMV5 true     образ для EN7562CT (hEX refresh, hEX S 2025); обычно определяется сам
#    :global AWG31PRIVILEGED false   не включать привилегированный режим (по умолчанию включён на 7.24+)
#    :global AWG31NAME "awg31"       имя контейнера (до 10 знаков); veth — veth-<имя>
#    :global AWG31NET "10.99.0.0/30" подсеть контейнера: роутер .1, контейнер .2
#    :global AWG31V6 "off"           без IPv6 (само, если IPv6 на роутере выключен)
#    :global AWG31DNS "127.0.0.1"    у кого контейнер спрашивает свои имена (серверы VPN, списки):
#                                    127.0.0.1 — у себя: статические записи, затем шифрованный DNS из
#                                    консоли; либо IP обычного DNS-сервера, например "1.1.1.1"
#    :global AWG31HOMEDNS "router"   запросы DNS от ваших устройств к роутеру — в контейнер (router-setup.rsc)
#    :global AWG31PORT "8443"        порт консоли
#    :global AWG31MEM "64"           мягкий предел памяти, МиБ
#    :global AWG31TZ "UTC"           время журнала по UTC (по умолчанию — часовой пояс роутера)
#    :global AWG31BOOT "no"          не запускать после перезагрузки роутера
#    :global AWG31NOSETUP true       не применять правила роутера (потом /import router-setup.rsc)
#    :global AWG31LOCALSETUP true    применить router-setup.rsc из Files (свою правку) вместо копии контейнера
#    режим правил — те же переменные, что у router-setup.rsc: AWG31ALL, AWG31LIST, AWG31IIFLIST, AWG31LAST
#
#  Правила роутера (маршрутизация, srcnat, разрешение контейнеру выхода в интернет): скрипт берёт
#  router-setup.rsc у запущенного контейнера (https://<адрес контейнера>:8443/router-setup.rsc), его
#  версия всегда совпадает с образом. Если контейнер не отвечает, применяется router-setup.rsc из
#  Files, если он там есть; :global AWG31LOCALSETUP true ставит файл из Files на первое место.
#  Без этих правил у контейнера нет интернета.
#
#  Проверено на CHR (x86_64, RouterOS 7.25): выбор диска, загрузка образа из реестра и обработка её
#  сбоя, обновление контейнера, получение router-setup от контейнера, вывод токена. На других моделях и
#  версиях RouterOS шаги не проверялись: если команда не подходит, сверьте имена параметров через
#  «print» или «add ?».
# ============================================================================

# Пакет container проверяется отдельным блоком до основного. Без пакета RouterOS не знает
# команд /interface/veth и /container, и основной блок не разбирается вовсе: вместо понятного
# сообщения выходит «syntax error». Этот блок их не использует и останавливает импорт раньше.
{
:if ([:len [/system/package/find name="container"]] = 0) do={
  :put "container package is not installed. Download Extra packages for your RouterOS version and architecture from mikrotik.com/download (for CHR: x86), upload container-<version>.npk to Files and reboot. Then check: /interface/veth/print"
  :error "container package is not installed"
}
:if ([/system/device-mode/get container] = false) do={
  :put "container mode is off: /system/device-mode/update container=yes, then press the reset button or power-cycle within 5 minutes (CHR: power the VM off and on from the hypervisor)"
  :error "container mode is off"
}
}

{
# Настройки, выбранные в меню install.rsc, лежат в /system/script "awg31-settings"; то, что задано
# переменной перед запуском, важнее их.
:if ([:len [/system/script/find name="awg31-settings"]] > 0) do={
  :do {
    :local saved [:parse [/system/script/get [find name="awg31-settings"] source]]
    $saved
  } on-error={ :put "WARNING: /system/script awg31-settings could not be read, using defaults" }
}
:global AWG31NAME
:local cname "awg31"
:if ([:typeof $AWG31NAME] = "str") do={ :if ([:len $AWG31NAME] > 0) do={ :set cname $AWG31NAME } }
:local vname ("veth-" . $cname)
:global AWG31PREFIX
:local pfx "awg31_"
:if ([:typeof $AWG31PREFIX] = "str") do={ :if ([:len $AWG31PREFIX] > 0) do={ :set pfx $AWG31PREFIX } }
# то же для имён, которые нужны самому контейнеру
:global AWG31LIST
:local alist "awg31"
:if ([:typeof $AWG31LIST] = "str") do={ :if ([:len $AWG31LIST] > 0) do={ :set alist $AWG31LIST } }
:global AWG31TABLE
:local tbl "awg31"
:if ([:typeof $AWG31TABLE] = "str") do={ :if ([:len $AWG31TABLE] > 0) do={ :set tbl $AWG31TABLE } }
# IPv6: если он выключен на роутере, в IPv6 ничего не создаём. Иначе — как задано (AWG31V6 "on"/"off").
:global AWG31V6
:local v6 true
:if ([:typeof $AWG31V6] = "str") do={ :if ($AWG31V6 = "off") do={ :set v6 false } }
:do { :if ([:tostr [/ipv6/settings/get disable-ipv6]] = "true") do={ :set v6 false } } on-error={ :set v6 false }
# --- Параметры ---
# Значения по умолчанию подходят большинству; менять их нужно переменными перед запуском (см. выше):
# команда `:local x ...` в консоли в импортируемый скрипт не передаётся, а :global — передаётся.
# Сообщения скрипта на английском: терминалы RouterOS (SSH, serial) часто не выводят кириллицу.
# Диск: auto (внешний, если есть), "" — внутренняя память (нужно около 35 МиБ свободного места:
# образ после распаковки ~35 МиБ плюс .tar). RAM-диск: `/disk/add type=tmpfs tmpfs-max-size=100M`
# (появится tmp1), :global AWG31DISK "tmp1", :global AWG31DATADIR "awg31/data" (данные остаются на
# флеш); после перезагрузки роутера содержимое tmp1 пропадает: `/container/remove [find name=awg31]`
# и запустите скрипт снова.
:local disk "auto"
# Офлайн-установка: путь к .tar нужной архитектуры. Пусто — образ скачивается из реестра ghcr.io.
:local tarfile ""
# Куда класть данные (профили, пароль, сертификат). Пусто — рядом с образом (<disk>/awg31/data).
:local datadir ""
:global AWG31DISK
:global AWG31TAR
:global AWG31DATADIR
:if ([:typeof $AWG31DISK] = "str") do={ :set disk $AWG31DISK }
:if ([:typeof $AWG31TAR] = "str") do={ :set tarfile $AWG31TAR }
:if ([:typeof $AWG31DATADIR] = "str") do={ :set datadir $AWG31DATADIR }
# Версия образа и архивов релиза (скрипт и образ всегда одной версии; проверяется в CI).
:local ver "0.18.0"
# Образ в реестре (многоархитектурный: RouterOS берёт arm64, arm или amd64 сам).
# Другой образ (своё зеркало реестра, другая версия) задаётся :global AWG31IMAGE "<имя:тег>".
# Если ваша версия не принимает реестр в имени, задайте
# /container/config/set registry-url=https://ghcr.io и укажите имя без ghcr.io/.
:local image "ghcr.io/stepm65/awg31-docker:0.18.0"
:global AWG31IMAGE
:if ([:typeof $AWG31IMAGE] = "str") do={ :if ([:len $AWG31IMAGE] > 0) do={ :set image $AWG31IMAGE } }
# Привилегированный режим (RouterOS 7.24+, privileged=yes): контейнер управляет своей сетью
# (ip rule, iptables, sysctl, /dev/net/tun) без ограничений RouterOS. По умолчанию включён;
# :global AWG31PRIVILEGED false оставляет контейнер непривилегированным.
:global AWG31PRIVILEGED
:local wantPriv true
:if ([:typeof $AWG31PRIVILEGED] = "bool") do={ :set wantPriv $AWG31PRIVILEGED }
# Версия RouterOS (вида "7.25 (stable)" или с третьей цифрой): major и minor по ведущим цифрам.
:local rosv [/system/resource/get version]
:local rmaj 0
:local rmin 0
:local rpart 0
:local rnum ""
:local rstop false
:for i from=0 to=([:len $rosv] - 1) do={
  :local c [:pick $rosv $i ($i + 1)]
  :if (!$rstop) do={
    :if ([:typeof [:find "0123456789" $c]] != "nil") do={
      :set rnum ($rnum . $c)
    } else={
      :if ($rpart = 0) do={ :set rmaj [:tonum $rnum] }
      :if ($rpart = 1) do={ :set rmin [:tonum $rnum]; :set rstop true }
      :set rpart ($rpart + 1)
      :set rnum ""
      :if ($c != ".") do={ :set rstop true }
    }
  }
}
:if (!$rstop && ($rpart = 1) && ([:len $rnum] > 0)) do={ :set rmin [:tonum $rnum] }
:local privOK (($rmaj > 7) || (($rmaj = 7) && ($rmin >= 24)))
# Адреса veth: контейнер .2, роутер .1.
# Подсеть задаётся переменной AWG31NET ("адрес/маска"); из неё берутся первые два адреса.
:global AWG31NET
:local net "192.168.253.0/30"
:if ([:typeof $AWG31NET] = "str") do={ :if ([:len $AWG31NET] > 0) do={ :set net $AWG31NET } }
:local nsl [:find $net "/"]
:if ([:typeof $nsl] != "num") do={ :error ("AWG31NET: " . $net . " is not a subnet like 192.168.253.0/30. Nothing was changed") }
:local nlen [:tonum [:pick $net ($nsl + 1) [:len $net]]]
:local nip [:toip [:pick $net 0 $nsl]]
:if (([:typeof $nip] != "ip") || ([:typeof $nlen] != "num") || ($nlen < 8) || ($nlen > 30)) do={ :error ("AWG31NET: " . $net . " is not a subnet from /8 to /30. Nothing was changed") }
:local nbase ($nip & (255.255.255.255 << (32 - $nlen)))
:local rip [:tostr ($nbase + 1)]
:local cip [:tostr ($nbase + 2)]
# IPv6 внутри veth (ULA) выводится из IPv4: 192.168.253.2 -> fd00:192:168:253::2. Тот же адрес
# контейнер выведет сам, если на veth нет IPv6, и его же ждёт router-setup.rsc.
:local ula do={
  :local a [:find $1 "."]
  :local b [:find $1 "." ($a + 1)]
  :local c [:find $1 "." ($b + 1)]
  :return ("fd00:" . [:pick $1 0 $a] . ":" . [:pick $1 ($a + 1) $b] . ":" . [:pick $1 ($b + 1) $c] . "::" . [:pick $1 ($c + 1) [:len $1]])
}
:local cip6 [$ula $cip]
:local rip6 [$ula $rip]
:global AWG31DNS
:local dns ""
:if ([:typeof $AWG31DNS] = "str") do={ :if ([:len $AWG31DNS] > 0) do={ :set dns $AWG31DNS } }
:global AWG31PORT
:local port "8443"
:if ([:typeof $AWG31PORT] = "str") do={ :if ([:len $AWG31PORT] > 0) do={ :set port $AWG31PORT } }
:global AWG31MEM
:local mem "64"
:if ([:typeof $AWG31MEM] = "str") do={ :if ([:len $AWG31MEM] > 0) do={ :set mem $AWG31MEM } }
:global AWG31TZ
:local tz "UTC"
:local tzoff "0"
:do { :set tz [:tostr [/system/clock/get time-zone-name]]; :set tzoff [:tostr [/system/clock/get gmt-offset]] } on-error={}
:if ([:typeof $AWG31TZ] = "str") do={ :if (($AWG31TZ = "UTC") || ($AWG31TZ = "utc")) do={ :set tz "UTC"; :set tzoff "0" } }
:global AWG31BOOT
:local boot "yes"
:if ([:typeof $AWG31BOOT] = "str") do={ :if ($AWG31BOOT = "no") do={ :set boot "no" } }
# RAM-диск для временных файлов контейнера (и для образа в режиме "ram")
:local ramslot "awg31ram"
# Состояние контейнера одним словом: none (нет), busy (качается или распаковывается),
# stopped, running, failed, other. Читаем print as-value: на проверенном CHR в нём нет поля status,
# состояние лежит в флагах: downloading/extracting (идёт загрузка), stopped (остановлен),
# download/extract failed (загрузка не удалась, причина в поле about); у работающего контейнера
# флагов нет (есть healthy, memory-current). Поле status тоже учитываем, если оно есть в другой
# версии RouterOS. Поиск по status= через find на CHR ничего не находил.
# (Результат копится в переменной и возвращается в конце: :return внутри цикла ненадёжен.)
:local cstate do={
  :local cn $1
  :local st "none"
  :foreach r in=[/container/print as-value where name=$cn] do={
    :set st "running"
    :local s ""
    :local fstop ""
    :local frun ""
    :local fbusy ""
    :local ffail ""
    :if ([:typeof ($r->"status")] != "nil") do={ :set s [:tostr ($r->"status")] }
    :if ([:typeof ($r->"stopped")] != "nil") do={ :set fstop [:tostr ($r->"stopped")] }
    :if ([:typeof ($r->"running")] != "nil") do={ :set frun [:tostr ($r->"running")] }
    :if ([:typeof ($r->"downloading/extracting")] != "nil") do={ :set fbusy [:tostr ($r->"downloading/extracting")] }
    :if ([:typeof ($r->"download/extract failed")] != "nil") do={ :set ffail [:tostr ($r->"download/extract failed")] }
    :if ([:len $s] > 0) do={ :set st "other" }
    :if (($fstop = "true") || ($s = "stopped")) do={ :set st "stopped" }
    :if (($frun = "true") || ($s = "running")) do={ :set st "running" }
    :if (($fbusy = "true") || ($s = "extracting") || ($s = "downloading")) do={ :set st "busy" }
    :if (($ffail = "true") || ($s = "error")) do={ :set st "failed" }
  }
  :return $st
}
# Причина, которую RouterOS пишет в поле about контейнера (например, «http code: 404» от реестра).
# Значения читаем через :tostr после проверки на nil, как флаги: проверка [:typeof ...] = "str"
# для about на CHR давала пустой результат.
:local cabout do={
  :local cn $1
  :local t ""
  :foreach r in=[/container/print as-value where name=$cn] do={
    :if ([:typeof ($r->"about")] != "nil") do={ :set t [:tostr ($r->"about")] }
  }
  :return $t
}
# Остановить и удалить контейнер вместе с распакованным образом ($1 — каталог base).
:local cdrop do={
  :local cn $2
  :do { /container/stop [find name=$cn] } on-error={}
  :do { /container/remove [find name=$cn] } on-error={}
  :local w 0
  :while (([:len [/container/find name=$cn]] > 0) && ($w < 30)) do={ :delay 2s; :set w ($w + 1) }
  :do { /file/remove [find name=($1 . "/root")] } on-error={}
}
# true, если образ контейнера уже загружен: у контейнера из реестра поле tag пусто, пока идёт загрузка
# (и остаётся пустым, если загрузка не удалась), а после неё содержит имя образа.
:local chasimage do={
  :local cn $1
  :local ok false
  :foreach r in=[/container/print as-value where name=$cn] do={
    :local t ""
    :if ([:typeof ($r->"tag")] != "nil") do={ :set t [:tostr ($r->"tag")] }
    :if ([:len $t] > 0) do={ :set ok true }
  }
  :return $ok
}

# --- 0. Проверки ---
# Всё, что можно проверить заранее, проверяется до первого изменения на роутере: при отказе
# скрипт ничего после себя не оставляет.
:if (($rmaj > 0) && (($rmaj < 7) || (($rmaj = 7) && ($rmin < 20)))) do={
  :error ("RouterOS " . $rosv . " is too old: 7.20 or newer is required (/system/package/update/install). Nothing was changed")
}
# device-mode fetch: без него роутер не заберёт у контейнера router-setup.rsc. Поля может не быть
# в этой версии RouterOS, тогда проверка пропускается.
:local fetchOff false
:do { :if ([:tostr [/system/device-mode/get fetch]] = "false") do={ :set fetchOff true } } on-error={}
:if ($fetchOff) do={
  :put "WARNING: device-mode fetch is off: the router cannot take router-setup.rsc from the container. Either /system/device-mode/update fetch=yes (confirm with the button or a power cycle), or upload router-setup.rsc from the release to Files"
}
# Новая установка спрашивает имена у самого контейнера (127.0.0.1), то есть шифрованно.
# Контейнер уже стоит: без явного выбора остаёмся там же, где он сейчас (образ — по root-dir, данные —
# по тому /data). Иначе новый диск на роутере увёл бы обновление от настроек и профилей.
:local oldroot ""
:local olddata ""
:if ([:len [/container/find name=$cname]] > 0) do={
  # DNS контейнера без явного выбора остаётся прежним
  :if ([:len $dns] = 0) do={
    :do { :foreach d in=[/container/get [find name=$cname] dns] do={ :if ([:len $dns] = 0) do={ :set dns [:tostr $d] } } } on-error={}
    :if ([:len $dns] = 0) do={ :set dns "1.1.1.1" }
  }
  :do { :set oldroot [:tostr [/container/get [find name=$cname] root-dir]] } on-error={}
  :do {
    :foreach m in=[/container/mounts/find list=($cname . "-data")] do={
      :if ([:tostr [/container/mounts/get $m dst]] = "/data") do={ :set olddata [:tostr [/container/mounts/get $m src]] }
    }
  } on-error={}
  :if ([:pick $oldroot 0 1] = "/") do={ :set oldroot [:pick $oldroot 1 [:len $oldroot]] }
  :local cut [:find $oldroot "awg31/root"]
  :if (($disk = "auto") && ([:typeof $cut] = "num")) do={
    :set disk ""
    :if ($cut > 0) do={ :set disk [:pick $oldroot 0 ($cut - 1)] }
    :if ($disk = $ramslot) do={ :set disk "ram" }
    :put "place: the same as now"
  }
}
:if ([:len $dns] = 0) do={ :set dns "127.0.0.1" }
# Диск auto: первый диск, который не tmpfs и где свободно не меньше 100 МиБ. Свойства читаются
# осторожно: на разных версиях RouterOS набор полей /disk отличается, и нечитаемый диск пропускается.
:if ($disk = "auto") do={
  :set disk ""
  :local picked ""
  :foreach d in=[/disk/find] do={
    :if ([:len $picked] = 0) do={
      :do {
        :local dt "unknown"
        :do { :set dt [:tostr [/disk/get $d type]] } on-error={}
        :local dfree [:tonum [/disk/get $d free]]
        :if (($dt != "tmpfs") && ([:typeof $dfree] = "num") && ($dfree >= 104857600)) do={ :set picked [/disk/get $d slot] }
      } on-error={}
    }
  }
  :if ([:len $picked] > 0) do={
    :set disk $picked
    :put ("disk: " . $disk . " (picked automatically; :global AWG31DISK \"\" forces the internal flash)")
  } else={
    :put "no external disk with 100+ MiB free found: using the internal flash (:global AWG31DISK \"<slot>\" picks a disk, see /disk/print)"
  }
}
# Встроенная память: на моделях с каталогом flash только он переживает перезагрузку.
:local flash ""
:if ([:len [/file/find where name="flash"]] > 0) do={ :set flash "flash/" }
:local ram ($disk = "ram")
:if ($ram) do={ :set disk $ramslot }
# Временные файлы контейнера при установке на встроенную память живут на RAM-диске.
:local cache ""
:if ($ram || ([:len $disk] = 0)) do={ :set cache $ramslot }
:local base ($flash . "awg31")
:if ([:len $disk] > 0) do={ :set base ($disk . "/awg31") }
:local datapath ($base . "/data")
:if ($ram) do={ :set datapath ($flash . "awg31/data") }
:if ([:len $olddata] > 0) do={ :set datapath $olddata }
:if ([:len $datadir] > 0) do={ :set datapath $datadir }
# Образ в оперативной памяти: её должно хватать и роутеру.
:if ($ram) do={
  :local fm [/system/resource/get free-memory]
  :if (($fm < 209715200) && ([:len [/container/find name=$cname]] = 0)) do={ :error ("the image in RAM needs 200 MiB of free memory, the router has " . ($fm / 1048576) . " MiB free. Nothing was changed") }
}
# Диск ищем в /disk, а не в /file: одноимённый обычный каталог (например usb1, оставшийся от неудачного
# запуска) диском не является, и контейнер в нём создать нельзя.
:if (([:len $disk] > 0) && !$ram) do={
  :local diskOk false
  :do { :if ([:len [/disk/find where slot=$disk]] > 0) do={ :set diskOk true } } on-error={ :set diskOk ([:len [/file/find name=$disk]] > 0) }
  :if (!$diskOk) do={ :error ("disk " . $disk . " not found (see /disk/print). Use :global AWG31DISK \"\" for the internal storage or a slot from /disk/print; \"ram\" keeps the image in RAM") }
}
:if ([:len $disk] = 0) do={
  :local free [/system/resource/get free-hdd-space]
  :put ("internal flash, free MiB: " . ($free / 1048576))
  :if ($free < 36700160) do={
    :if ([:len [/container/find name=$cname]] = 0) do={ :error "less than 35 MiB free on internal flash: free some space, attach a USB disk (:global AWG31DISK \"<slot>\") or keep the image in RAM (:global AWG31DISK \"ram\")" }
    :put "WARNING: less than 35 MiB free on internal flash: the new image may not fit"
  }
}
:if (([:len $tarfile] > 0) && ([:len [/file/find name=$tarfile]] = 0)) do={ :error ("file " . $tarfile . " not found in /file: upload the archive or fix the path") }
:if ([:len [/system/package/find name="container"]] = 0) do={ :error "container package is not installed (System -> Packages)" }
:if ([/system/device-mode/get container] = false) do={ :error "enable container mode: /system/device-mode/update container=yes, then confirm with the button or a power cycle" }
:local arch [/system/resource/get architecture-name]
:put ("router architecture: " . $arch)
:if (!($arch = "arm64" || $arch = "arm" || $arch = "x86_64" || $arch = "x86")) do={ :error ("architecture " . $arch . " is not supported (need arm64, arm or x86)") }
# Имя архива в релизе GitHub для этой архитектуры (нужно для подсказки, что скачать вручную).
:local atag "amd64"
:if ($arch = "arm64") do={ :set atag "arm64" }
:if ($arch = "arm") do={ :set atag "arm-v7" }
# EN7562CT (hEX refresh, hEX S 2025) принимает только образы arm32v5: у них свой тег и свой архив.
# Процессор виден по типу встроенного коммутатора; :global AWG31ARMV5 true|false решает вручную.
# Меню коммутатора есть не на всех роутерах, поэтому команда лежит в строке для :parse.
:global AWG31ARMV5
:local v5 false
:if ($arch = "arm") do={
  :do {
    :local swp [:parse ":return [/interface/ethernet/switch/print as-value]"]
    :if ([:typeof [:find [:tostr [$swp]] "EN7562"]] = "num") do={ :set v5 true }
  } on-error={}
  :if ([:typeof $AWG31ARMV5] = "bool") do={ :set v5 $AWG31ARMV5 }
}
:if ($v5) do={
  :set atag "arm-v5"
  :global AWG31IMAGE
  :local own ""
  :if ([:typeof $AWG31IMAGE] = "str") do={ :set own $AWG31IMAGE }
  :if ([:len $own] = 0) do={ :set image ($image . "-armv5") }
  :put "EN7562CT: using the separate ARMv5 image. It has not been tested on a real router yet"
}
:local reltar ("awg31-" . $ver . "-linux-" . $atag . ".tar")

# Место на выбранном диске. При новой установке нужно 35 МиБ (распакованный образ, данные и запас);
# при обновлении старый образ удаляется первым, поэтому только предупреждаем. Диск, который не
# сообщает свободное место, пропускаем.
:if (([:len $disk] > 0) && !$ram) do={
  :local dfree ""
  :do { :set dfree [:tonum [/disk/get [find where slot=$disk] free]] } on-error={}
  :if ([:typeof $dfree] = "num") do={
    :put ("disk " . $disk . ", free MiB: " . ($dfree / 1048576))
    :if ($dfree < 36700160) do={
      :if ([:len [/container/find name=$cname]] = 0) do={
        :error ("less than 35 MiB free on disk " . $disk . ": free some space or pick another disk (:global AWG31DISK \"<slot>\", see /disk/print). Nothing was changed")
      }
      :put ("WARNING: less than 35 MiB free on disk " . $disk . ": the new image may not fit")
    }
  }
}
# Подсеть veth не должна пересекаться с адресами на других интерфейсах: иначе роутер отправит ответы
# контейнеру не туда. Считаем по маске: адрес контейнера попадает в чужую сеть или чужой адрес лежит
# в нашей подсети. Отключённые адреса не мешают. Строку, которую не удалось разобрать, пропускаем.
:local clash ""
:foreach a in=[/ip/address/find where !disabled] do={
  :do {
    :local aif [:tostr [/ip/address/get $a interface]]
    :local adr [:tostr [/ip/address/get $a address]]
    :local sl [:find $adr "/"]
    :if (($aif != $vname) && ([:typeof $sl] = "num")) do={
      :local aip [:toip [:pick $adr 0 $sl]]
      :local alen [:tonum [:pick $adr ($sl + 1) [:len $adr]]]
      :if (($alen > 0) && ($alen <= 32)) do={
        :if ($alen > $nlen) do={ :set alen $nlen }
        :local amask (255.255.255.255 << (32 - $alen))
        :if (($aip & $amask) = ([:toip $cip] & $amask)) do={ :set clash ($adr . " on " . $aif) }
      }
    }
  } on-error={}
}
:if ([:len $clash] > 0) do={
  :error ("the container subnet " . $net . " overlaps with " . $clash . ": choose another one (:global AWG31NET \"10.99.0.0/30\") or remove that address, then run the script again. Nothing was changed")
}
# Образ новой версии должен уже лежать в реестре: старый контейнер удаляется раньше, чем скачивается
# новый, и без этой проверки роутер остался бы без VPN (сборка ещё идёт, реестр недоступен). Проверяется
# только ghcr.io; :global AWG31NOCHECK true пропускает проверку.
:global AWG31NOCHECK
:global AWG31UPGRADE
:local chk true
:if ([:typeof $AWG31NOCHECK] = "bool") do={ :if ($AWG31NOCHECK) do={ :set chk false } }
:if (([:len $tarfile] > 0) || ([:pick $image 0 8] != "ghcr.io/")) do={ :set chk false }
:if (([:len [/container/find name=$cname]] > 0) && ($AWG31UPGRADE != true)) do={ :set chk false }
:if ($chk) do={
  :local ref [:pick $image 8 [:len $image]]
  :local sep [:find $ref ":"]
  :local itag "latest"
  :if ([:typeof $sep] = "num") do={ :set itag [:pick $ref ($sep + 1) [:len $ref]]; :set ref [:pick $ref 0 $sep] }
  :local found false
  :do {
    :local ans [/tool/fetch url=("https://ghcr.io/token?scope=repository:" . $ref . ":pull") check-certificate=yes-without-crl output=user as-value]
    :local tkn ([:deserialize from=json value=($ans->"data")]->"token")
    :local hdr ("Authorization: Bearer " . $tkn . ",Accept: application/vnd.oci.image.index.v1+json")
    :local man [/tool/fetch url=("https://ghcr.io/v2/" . $ref . "/manifests/" . $itag) check-certificate=yes-without-crl http-header-field=$hdr output=user as-value]
    :if ([:len ($man->"data")] > 0) do={ :set found true }
  } on-error={}
  :if (!$found) do={
    :error ("image " . $image . " cannot be taken from the registry: this version is still being built (it takes up to 30 minutes after the release) or ghcr.io does not answer. Try again later; :global AWG31NOCHECK true skips this check. Nothing was changed")
  }
  :put ("image " . $image . " is in the registry")
}

# --- 1. RAM-диск, veth и адрес роутера ---
# RAM-диск: размер — это предел, память занимает только то, что в нём лежит.
:if ([:len $cache] > 0) do={
  :local ramsize "32M"
  :if ($ram) do={ :set ramsize "96M" }
  :if ([:len [/disk/find where slot=$ramslot]] = 0) do={
    :do {
      /disk/add type=tmpfs tmpfs-max-size=$ramsize slot=$ramslot
      :delay 2s
      :put ("+ RAM disk " . $ramslot . " for temporary files (up to " . $ramsize . ")")
    } on-error={}
  } else={
    :do { /disk/set [find where slot=$ramslot] tmpfs-max-size=$ramsize } on-error={}
  }
  :if ([:len [/disk/find where slot=$ramslot]] = 0) do={
    :if ($ram) do={ :error "could not create a RAM disk: choose another place (:global AWG31DISK)" }
    :put "WARNING: no RAM disk, temporary files will be written to the internal storage"
    :set cache ""
  }
}
:put "[1/4] network"
:local vaddr ($cip . "/" . $nlen)
:if ($v6) do={ :set vaddr ($vaddr . "," . $cip6 . "/64") }
:if ([:len [/interface/veth/find name=$vname]] = 0) do={
  :if ($v6) do={
    /interface/veth/add name=$vname address=$vaddr gateway=$rip gateway6=$rip6
  } else={
    /interface/veth/add name=$vname address=$vaddr gateway=$rip
  }
  :put ("+ " . $vname . " " . $vaddr)
} else={
  # Подсеть или IPv6 поменялись: перенастраиваем тот же veth
  :local have ""
  :foreach e in=[:toarray [/interface/veth/get [find name=$vname] address]] do={
    :if ([:len $have] > 0) do={ :set have ($have . ",") }
    :set have ($have . [:tostr $e])
  }
  :if ($have != $vaddr) do={
    # Шлюз обязан быть достижим с нового адреса, иначе RouterOS отвечает «gateway6 not reachable»:
    # меняем их одной командой, а при выключенном IPv6 сначала убираем шлюз прежней установки.
    :if ($v6) do={
      /interface/veth/set [find name=$vname] address=$vaddr gateway=$rip gateway6=$rip6
    } else={
      # «!gateway6» RouterOS для veth не разбирает
      :local gw6 ""
      :do { :set gw6 [:tostr [/interface/veth/get [find name=$vname] gateway6]] } on-error={}
      :if ([:len $gw6] > 0) do={
        :do { /interface/veth/set [find name=$vname] gateway6="" } on-error={}
        :do { :set gw6 [:tostr [/interface/veth/get [find name=$vname] gateway6]] } on-error={ :set gw6 "" }
        :if ([:len $gw6] > 0) do={ :do { /interface/veth/unset [find name=$vname] gateway6 } on-error={} }
        :do { :set gw6 [:tostr [/interface/veth/get [find name=$vname] gateway6]] } on-error={ :set gw6 "" }
        :if ([:len $gw6] > 0) do={ :put ("WARNING: IPv6 gateway " . $gw6 . " is still set on " . $vname . ": clear gateway6 there by hand") }
      }
      /interface/veth/set [find name=$vname] address=$vaddr gateway=$rip
    }
    :put ("+ " . $vname . " is now " . $vaddr)
  }
}
:local raddr ($rip . "/" . $nlen)
:if ([:len [/ip/address/find interface=$vname]] = 0) do={
  /ip/address/add address=$raddr interface=$vname
  :put ("+ router address " . $raddr)
} else={
  :local aid [:pick [/ip/address/find interface=$vname] 0]
  :if ([:tostr [/ip/address/get $aid address]] != $raddr) do={
    /ip/address/set $aid address=$raddr
    :put ("+ router address is now " . $raddr)
  }
}
:do {
  :local a6 [/ipv6/address/find interface=$vname dynamic=no]
  :if ($v6) do={
    :local want6 ($rip6 . "/64")
    :if ([:len $a6] = 0) do={
      /ipv6/address/add address=$want6 interface=$vname advertise=no
      :put ("+ router IPv6 " . $want6)
    } else={
      :if ([:tostr [/ipv6/address/get [:pick $a6 0] address]] != $want6) do={ /ipv6/address/set [:pick $a6 0] address=$want6 }
    }
  } else={
    :if ([:len $a6] > 0) do={ /ipv6/address/remove $a6; :put "- IPv6 is off: the address on the container interface is removed" }
  }
} on-error={}

# --- 2. Переменные окружения (список awg31 пересоздаётся целиком) ---
:local v6env "off"
:if ($v6) do={ :set v6env "on" }
/container/envs/remove [find list=$cname]
/container/envs/add list=$cname key="TZ" value=$tz
/container/envs/add list=$cname key="TZ_OFFSET" value=$tzoff
/container/envs/add list=$cname key="UI_LISTEN" value=(":" . $port)
/container/envs/add list=$cname key="UI_TLS" value="auto"
/container/envs/add list=$cname key="UI_TLS_SANS" value=$cip
/container/envs/add list=$cname key="AWG_AUTO_ROUTE" value="on"
/container/envs/add list=$cname key="AWG_KILLSWITCH" value="on"
/container/envs/add list=$cname key="AWG_ENABLE_IPV6" value=$v6env
/container/envs/add list=$cname key="HEALTH_LISTEN" value=":8081"
/container/envs/add list=$cname key="HEALTH_MAX_HANDSHAKE_SEC" value="180"
/container/envs/add list=$cname key="DNS_ENABLE" value="on"
# имена на роутере: по ним контейнер выбирает список адресов и пишет команды для вас
/container/envs/add list=$cname key="ROUTER_CONTAINER" value=$cname
/container/envs/add list=$cname key="ROUTER_LIST" value=$alist
/container/envs/add list=$cname key="ROUTER_PREFIX" value=$pfx
/container/envs/add list=$cname key="ROUTER_TABLE" value=$tbl
/container/envs/add list=$cname key="GOMEMLIMIT" value=($mem . "MiB")
:if ([:len $cache] > 0) do={
  /container/envs/add list=$cname key="CACHE_DIR" value="/cache"
  /container/envs/add list=$cname key="RUN_DIR" value="/cache/run"
}

# --- 3. Том для данных (профили, пароль, сертификат); пересоздаётся, чтобы подхватить новый путь ---
/container/mounts/remove [find list=($cname . "-data")]
/container/mounts/add list=($cname . "-data") src=$datapath dst="/data"
:if ([:len $cache] > 0) do={ /container/mounts/add list=($cname . "-data") src=($cache . "/cache") dst="/cache" }

# --- 4. Контейнер ---
:put "[2/4] image, about 8 MiB"
# Контейнер от прошлой неудачной загрузки (флаг download/extract failed) не оставляем: удаляем и
# создаём заново, иначе повторный запуск «сохранил бы» нерабочий контейнер.
:if (([:len [/container/find name=$cname]] > 0) && ([$cstate $cname] = "failed")) do={
  :put ("the previous download of the image failed (" . [$cabout $cname] . "): removing that container and trying again")
  $cdrop $base $cname
}
# Обновление: если контейнер уже есть, а задан .tar (или :global AWG31UPGRADE true для образа
# из реестра), старый контейнер останавливается и удаляется, затем ставится новый образ.
# Данные (/data: профили, правила, пароль) лежат отдельно в $datapath и сохраняются.
:global AWG31UPGRADE
:local upgrade false
:if ([:typeof $AWG31UPGRADE] = "bool") do={ :set upgrade $AWG31UPGRADE }
:if ([:len $tarfile] > 0) do={ :set upgrade true }
:if (([:len [/container/find name=$cname]] > 0) && $upgrade) do={
  :put ("upgrade: stopping the old container " . $cname . " (data in /data is kept)")
  :do { /container/stop [find name=$cname] } on-error={}
  :local w 0
  :while ((([$cstate $cname] = "running") || ([$cstate $cname] = "busy")) && ($w < 30)) do={ :delay 2s; :set w ($w + 1) }
  /container/remove [find name=$cname]
  :set w 0
  :while (([:len [/container/find name=$cname]] > 0) && $w < 30) do={ :delay 2s; :set w ($w + 1) }
  :do { /file/remove [find name=($base . "/root")] } on-error={}
  :delay 2s
  :put ("- old container " . $cname . " removed")
}
:if (([:len [/container/find name=$cname]] > 0) && !$upgrade) do={
  :put ("container " . $cname . " already exists and is kept as is. To upgrade: set :global AWG31TAR to the new .tar (or :global AWG31UPGRADE true for the registry image) and run the script again")
}
# Контейнер уже есть и обновление не запрошено — оставляем как есть. Иначе создаём; образ берётся
# из реестра ghcr.io или из .tar, указанного в AWG31TAR. Скачивать .tar из релиза GitHub с самого
# роутера нельзя: ответ github.com содержит заголовок больше, чем принимает /tool/fetch.
# Образ в оперативной памяти после перезагрузки ещё не на месте: его вернёт и запустит планировщик.
:local onboot $boot
:if ($ram) do={ :set onboot "no" }
:local useTar ([:len $tarfile] > 0)
:local ready ([:len [/container/find name=$cname]] > 0)
:if (!$ready) do={
  # Ошибка /container/add (имя параметра, диск, образ) останавливает скрипт с сообщением RouterOS.
  :if ($useTar) do={
    /container/add name=$cname file=$tarfile interface=$vname root-dir=($base . "/root") \
      envlists=$cname mountlists=($cname . "-data") hostname=$cname dns=$dns start-on-boot=$onboot logging=yes
  } else={
    /container/add name=$cname remote-image=$image interface=$vname root-dir=($base . "/root") \
      envlists=$cname mountlists=($cname . "-data") hostname=$cname dns=$dns start-on-boot=$onboot logging=yes
  }
  :put ("+ container " . $cname . " added (downloading and unpacking the image can take a few minutes)")

  # --- 5. Дождаться распаковки ---
  # Из реестра образ обычно скачивается за секунды. Загрузка считается неудавшейся, если контейнер
  # остановился без образа (tag пуст) шесть проверок подряд (30 с) или за 4 минуты не началась.
  :local state "busy"
  :local tries 0
  :local idle 0
  :local seenBusy false
  :while ($state = "busy" && $tries < 120) do={
    :do {
      :local cs [$cstate $cname]
      :if ($cs = "busy") do={ :set seenBusy true; :set idle 0 }
      :if ($cs = "failed") do={ :set state "failed" }
      :local stable ($seenBusy || ($tries >= 2))
      :if ((($cs = "running") || ($cs = "stopped")) && ($useTar || [$chasimage $cname]) && $stable) do={ :set state "ready" }
      :if (($state = "busy") && !$useTar && ($cs = "stopped")) do={ :set idle ($idle + 1) }
      :if (($state = "busy") && ($idle >= 6)) do={ :set state "failed" }
      :if (($state = "busy") && ($cs = "none")) do={ :set state "failed" }
      :if (($state = "busy") && !$useTar && !$seenBusy && ($tries >= 48)) do={ :set state "failed" }
    } on-error={
      :set state "unknown"
      :put "cannot read the container status: check /container/print and start it by hand"
    }
    :if ($state = "busy") do={
      :delay 5s
      :set tries ($tries + 1)
    }
  }
  :if ($state = "failed") do={
    :local why [$cabout $cname]
    :if ([:len $why] = 0) do={ :set why "no reason given, see /log/print where topics~\"container\"" }
    $cdrop $base $cname
    :if ($useTar) do={ :error ("the container did not unpack from the archive: " . $why) }
    :error ("the image did not download from the registry ghcr.io: " . $why . ". If the router cannot reach ghcr.io (/ping ghcr.io), download " . $reltar . " from https://github.com/stepm65/awg31-docker/releases/tag/v" . $ver . " on a computer, upload it to Files and run :global AWG31TAR \"" . $reltar . "\" and /import install-container.rsc")
  }
  :if ($state = "busy") do={ :put "the container is still unpacking after 10 minutes: check /container/print" }
  :set ready true
}
:if (!$ready) do={ :error "the container could not be created: check /container/print and the log" }

# Образ в оперативной памяти после перезагрузки пропадает: планировщик ставит его заново этим же
# скриптом (копия лежит на встроенной памяти). Пока образа нет, трафик из списка не уходит мимо VPN.
:local self ($flash . "awg31-install.rsc")
:do { /system/scheduler/remove [find name="awg31-boot"] } on-error={}
:if ($ram) do={
  :if ([:len [/file/find name=$self]] = 0) do={
    :do { /tool/fetch url=("https://raw.githubusercontent.com/stepm65/awg31-docker/v" . $ver . "/routeros/install-container.rsc") dst-path=$self check-certificate=yes-without-crl } on-error={}
  }
  :if ([:len [/file/find name=$self]] > 0) do={
    :if ($boot = "yes") do={
      /system/scheduler/add name="awg31-boot" start-time=startup comment="awg31: puts the image back into RAM after a reboot" \
        on-event=(":global AWG31UPGRADE true; :global AWG31DISK \"ram\"; :local n 0; :local ok false; :while (!\$ok && (\$n < 20)) do={ :delay 30s; :set n (\$n + 1); :do { /import file-name=" . $self . "; :set ok true } on-error={ :log warning \"awg31: the image is not back yet, will try again\" } }; :global AWG31UPGRADE; :set AWG31UPGRADE")
      :put "+ scheduler awg31-boot: the image comes back by itself after a reboot"
    }
  } else={
    :put "WARNING: could not save awg31-install.rsc: after a reboot run the installation again"
  }
}

# Токен первичной настройки появится в журнале после запуска: запоминаем последний прежний. Считать записи
# нельзя: журнал роутера короткий, и старая строка может уйти как раз тогда, когда приходит новая.
:local tokenBefore ""
:do {
  :local ids [/log/find where message~"SETUP TOKEN"]
  :if ([:len $ids] > 0) do={ :set tokenBefore [/log/get [:pick $ids ([:len $ids] - 1)] message] }
} on-error={}
# Привилегированный режим: включается и новому, и уже существующему контейнеру. Параметр
# privileged появился в RouterOS 7.24; команда собирается через :parse, иначе старая версия
# не разобрала бы весь скрипт. Работающий контейнер для этого останавливается и запускается снова.
:if ($wantPriv && !$privOK) do={
  :put ("RouterOS " . $rosv . " has no privileged mode for containers (7.24+): the container runs unprivileged")
}
:if ($wantPriv && $privOK && ([:len [/container/find name=$cname]] > 0)) do={
  :local isPriv ""
  :foreach r in=[/container/print as-value where name=$cname] do={
    :if ([:typeof ($r->"privileged")] != "nil") do={ :set isPriv [:tostr ($r->"privileged")] }
  }
  :if (($isPriv != "true") && ($isPriv != "yes")) do={
    :if ([$cstate $cname] = "running") do={
      :put "stopping the container to switch it to privileged mode ..."
      :do { /container/stop [find name=$cname] } on-error={}
      :local w 0
      :while (([$cstate $cname] != "stopped") && ($w < 30)) do={ :delay 2s; :set w ($w + 1) }
    }
    :do {
      :local setPriv [:parse ("/container/set " . $cname . " privileged=yes")]
      $setPriv
      :put ("+ container " . $cname . ": privileged=yes")
    } on-error={ :put ("could not set privileged=yes: run /container/stop " . $cname . "; /container/set " . $cname . " privileged=yes; /container/start " . $cname) }
  } else={
    :put ("container " . $cname . " already runs in privileged mode")
  }
}
:if (!$wantPriv) do={
  :local isPriv ""
  :if ($privOK) do={
    :foreach r in=[/container/print as-value where name=$cname] do={
      :if ([:typeof ($r->"privileged")] != "nil") do={ :set isPriv [:tostr ($r->"privileged")] }
    }
  }
  :if (($isPriv = "true") || ($isPriv = "yes")) do={
    :put ("WARNING: AWG31PRIVILEGED is false, but the container " . $cname . " still has privileged=yes from an earlier installation. To take it away: /container/stop " . $cname . "; /container/set " . $cname . " privileged=no; /container/start " . $cname)
  } else={ :put "privileged mode is off (AWG31PRIVILEGED false)" }
}
:put "[3/4] starting"
:do { /container/start [find name=$cname] } on-error={ :put "the container is already running or not ready yet: check /container/print, then /container/start it" }
:local rw 0
:while (([$cstate $cname] != "running") && ($rw < 10)) do={ :delay 2s; :set rw ($rw + 1) }
:if ([$cstate $cname] != "running") do={ :put "the container is not running yet: check /container/print and /log/print where topics~\"container\"" }

# --- 5a. Удалить .tar после распаковки ---
# Образ уже распакован в root-dir, архив больше не нужен и занимает столько же флеш-памяти.
# :global AWG31KEEPTAR true оставляет его (нужно, если root-dir на tmpfs и распаковывается заново).
:global AWG31KEEPTAR
:local keeptar false
:if ([:typeof $AWG31KEEPTAR] = "bool") do={ :set keeptar $AWG31KEEPTAR }
:if (($useTar) && !$keeptar) do={
  :local cs2 [$cstate $cname]
  :local unpacked (($cs2 = "running") || ($cs2 = "stopped"))
  :if ($unpacked && ([:len [/file/find name=$tarfile]] > 0)) do={
    :local freed ""
    :do { :local sz [:tonum [/file/get [find name=$tarfile] size]]; :if ([:typeof $sz] = "num") do={ :set freed (", " . ($sz / 1048576) . " MiB freed") } } on-error={}
    /file/remove [find name=$tarfile]
    :put ("- " . $tarfile . " removed after unpacking" . $freed . " (:global AWG31KEEPTAR true keeps it)")
  } else={
    :put ("the image is not unpacked yet, " . $tarfile . " is kept: remove it by hand after /container/print shows running")
  }
}

# --- 6. Правила роутера (router-setup.rsc) ---
:put "[4/4] router rules"
# После переустановки (uninstall.rsc убирает правила awg31_*) без них у контейнера нет интернета.
# router-setup.rsc идемпотентен и берёт настройки из тех же :global (AWG31ALL, AWG31LIST и др.).
# Источник: копия, которую отдаёт запущенный контейнер: её версия всегда совпадает с образом, и
# скачивать ничего не нужно. Файл router-setup.rsc из Files (в корне, в <диск>/awg31/ или на <диск>/)
# мог остаться от прежней установки и быть старше образа, поэтому он запасной: берётся, только если
# контейнер не ответил. :global AWG31LOCALSETUP true ставит файл из Files на первое место (своя правка).
:global AWG31NOSETUP
:global AWG31LOCALSETUP
:local nosetup false
:if ([:typeof $AWG31NOSETUP] = "bool") do={ :set nosetup $AWG31NOSETUP }
:local localfirst false
:if ([:typeof $AWG31LOCALSETUP] = "bool") do={ :set localfirst $AWG31LOCALSETUP }
:local setupDone false
:if (!$nosetup) do={
  :local rs ""
  :foreach f in={"router-setup.rsc"; ($base . "/router-setup.rsc"); ($disk . "/router-setup.rsc")} do={
    :if (([:len $rs] = 0) && ([:len [/file/find name=$f]] > 0)) do={ :set rs $f }
  }
  # Меню install.rsc приготовило автоотмену: правила сейчас появятся, поэтому взводим её здесь. После
  # установки меню сократит срок до 5 минут и спросит, работает ли связь.
  :if (([:len [/system/script/find name="awg31-undo"]] > 0) && ([:len [/system/scheduler/find name="awg31-undo"]] = 0)) do={
    /system/scheduler/add name="awg31-undo" interval=15m on-event=":log warning \"awg31: no answer after the installation\"\r\n/system/script/run awg31-undo" comment="awg31: turns the rules off if nobody answers"
  }
  :local applied false
  :if ($localfirst && ([:len $rs] > 0)) do={
    :set applied true
    :put ("applying " . $rs . " from Files (AWG31LOCALSETUP) ...")
    :do { /import file-name=$rs; :set setupDone true } on-error={ :put ("router-setup failed: run /import " . $rs . " by hand and read its messages") }
  }
  :if (!$applied) do={
    :global AWG31ALL
    :global AWG31LIST
    :global AWG31IIFLIST
    :global AWG31LAST
    :local su ("https://" . $cip . ":" . $port . "/router-setup.rsc?plain=1")
    :put "asking the container for its router-setup.rsc (it needs a few seconds to start, up to 90 s) ..."
    :local got false
    :local n 0
    :while (!$got && $n < 18) do={
      :do { /tool/fetch url=$su dst-path="awg31-router-setup.rsc" check-certificate=no; :set got true } on-error={}
      :if (!$got) do={ :delay 5s; :set n ($n + 1) }
    }
    :if ($got) do={
      # Сертификат контейнера самоподписанный, поэтому скрипт проверяем по содержимому: сумма записана
      # здесь, в файле с GitHub. Команда лежит в строке: старая RouterOS не разобрала бы весь блок.
      # После правки router-setup.rsc: scripts/router_setup_sum.py --write
      :local rsum "bc05348effbe625f81f959a8f6ce08fede89367c7c80721bd96634d9b2398b7e8286feecdfb9f6f447fbe08fddc1f3b9fade533160049af50448513e58be81e2"
      :local sum ""
      :do {
        :local hash [:parse ":return [:convert \$1 transform=sha512 to=hex]"]
        :set sum [:tostr [$hash [/file/get [find name="awg31-router-setup.rsc"] contents]]]
      } on-error={}
      # Сумму не сосчитать (старая RouterOS): непроверенный скрипт не выполняем, пока об этом не попросили явно
      :global AWG31NOSUM
      :local blind (([:typeof $AWG31NOSUM] = "bool") && $AWG31NOSUM)
      :if (([:len $sum] != 128) && !$blind) do={
        :do { /file/remove [find name="awg31-router-setup.rsc"] } on-error={}
        :put ("ERROR: this RouterOS cannot check the checksum of router-setup.rsc, so it was NOT applied: the container runs, but the router has no rules for it yet. Download router-setup.rsc from the release " . $ver . ", put it into Files and run /import router-setup.rsc. To apply the script of the container without the check: :global AWG31NOSUM true and run the installation again")
      } else={ :if (([:len $sum] = 128) && ($sum != $rsum)) do={
        :do { /file/remove [find name="awg31-router-setup.rsc"] } on-error={}
        :put ("ERROR: router-setup.rsc from the container is not the one of version " . $ver . ": it was NOT applied. If the image is of another version, use install-container.rsc of that version; otherwise download router-setup.rsc from the release " . $ver . " and run /import router-setup.rsc")
      } else={
        :if ([:len $sum] = 128) do={ :put "router-setup.rsc: checksum is correct" } else={ :put "WARNING: router-setup.rsc is applied without the checksum (AWG31NOSUM)" }
        # настройки, которые раньше дописывал контейнер
        :global AWG31IPHINT $cip
        :if ([:typeof $AWG31ALL] != "bool") do={ :set AWG31ALL false }
        :if ([:typeof $AWG31LIST] != "str") do={ :set AWG31LIST "" }
        :if ([:typeof $AWG31IIFLIST] != "str") do={ :set AWG31IIFLIST "" }
        :if ([:typeof $AWG31LAST] != "bool") do={ :set AWG31LAST false }
        :put "applying the router-setup script from the container ..."
        :do {
          /import file-name="awg31-router-setup.rsc"
          :set setupDone true
          :do { /file/remove [find name="awg31-router-setup.rsc"] } on-error={}
        } on-error={ :put "router-setup failed: read its messages above; the file awg31-router-setup.rsc is kept, /import it again after fixing the cause" }
      } }
    } else={
      :if ([:len [/ip/firewall/nat/find comment=($pfx . "nat")]] > 0) do={
        :put "the container did not answer, but the container rules are already on the router: nothing to do"
        :set setupDone true
      } else={
        :if ([:len $rs] > 0) do={
          :put ("the container did not answer: applying " . $rs . " from Files (it may be older than the image: check the messages below)")
          :do { /import file-name=$rs; :set setupDone true } on-error={ :put ("router-setup failed: run /import " . $rs . " by hand and read its messages") }
        } else={
          :put "the container did not serve router-setup.rsc (an old image, or it is still starting): upload router-setup.rsc from the release and run /import router-setup.rsc, otherwise the container has no internet"
        }
      }
    }
  }
}

# --- 7. Адрес консоли и токен первичной настройки ---
:local token ""
:local tw 0
# контейнер уже ответил, значит, запустился: если токен нужен, он вот-вот появится
:local tmax 24
:if ($setupDone) do={ :set tmax 4 }
:put "waiting for the container to print the one-time setup token ..."
:while (([:len $token] = 0) && ($tw < $tmax)) do={
  :do {
    :local ids [/log/find where message~"SETUP TOKEN"]
    :if ([:len $ids] > 0) do={
      :local m [/log/get [:pick $ids ([:len $ids] - 1)] message]
      :local p [:find $m "SETUP TOKEN): "]
      :if (($m != $tokenBefore) && ([:typeof $p] = "num")) do={ :set token [:pick $m ($p + 14) [:len $m]] }
    }
  } on-error={}
  :if ([:len $token] = 0) do={ :delay 5s; :set tw ($tw + 1) }
}
:put "==="
:put ("Web console: https://" . $cip . ":" . $port . " (open it from a computer in your LAN; the certificate is self-signed)")
:if ([:len $token] > 0) do={
  :put ("One-time setup token (enter it on the first page): " . $token)
} else={
  :put "Setup token not found in the log: a password is already set, or the container is still starting. To look again: /log/print where message~\"SETUP TOKEN\""
}
:if (!$setupDone) do={ :put "Next: /import router-setup.rsc" }
}
