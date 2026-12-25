# ============================================================================
#  install-container.rsc — установка awg31 обычным контейнером RouterOS (без /app).
#  arm64, arm (ARMv7) и x86_64 (CHR), RouterOS 7.20+. Повторный запуск ничего не дублирует.
#
#  ОДНОЙ КОМАНДОЙ (ничего скачивать и править вручную не нужно; скрипт сам выберет диск, скачает
#  образ, применит правила роутера и в конце напечатает адрес консоли и токен первичной настройки):
#    /tool/fetch url="https://raw.githubusercontent.com/stepm65/awg31-docker/v0.9.19/routeros/install-container.rsc" dst-path=install-container.rsc check-certificate=yes-without-crl; /import install-container.rsc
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
#    :global AWG31DISK "usb1"        диск для образа и данных (слот из /disk/print); "" — внутренняя
#                                    память. По умолчанию auto: первый диск не tmpfs со 100 МиБ и
#                                    более свободного места, иначе внутренняя память (NAND изнашивается)
#    :global AWG31TAR "awg31-0.9.19-linux-amd64.tar"   офлайн или если ghcr.io недоступен: свой .tar,
#                                    уже лежащий на роутере (скачайте его на компьютере со страницы
#                                    релиза и загрузите в Files; сам роутер файлы релиза GitHub скачать
#                                    не может: /tool/fetch не принимает ответ github.com)
#    :global AWG31DATADIR "awg31/data"   куда класть данные (профили, пароль, сертификат)
#    :global AWG31IMAGE "<имя:тег>"  другой образ из реестра (своё зеркало, другая версия)
#    :global AWG31UPGRADE true       обновить существующий контейнер образом из реестра
#    :global AWG31KEEPTAR true       не удалять .tar после распаковки (нужно, если root-dir на tmpfs)
#    :global AWG31PRIVILEGED false   не включать привилегированный режим (по умолчанию включён на 7.24+)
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
# --- Параметры ---
# Значения по умолчанию подходят большинству; менять их нужно переменными перед запуском (см. выше):
# команда `:local x ...` в консоли в импортируемый скрипт не передаётся, а :global — передаётся.
# Сообщения скрипта на английском: терминалы RouterOS (SSH, serial) часто не выводят кириллицу.
# Диск: auto (внешний, если есть), "" — внутренняя память (нужно около 60 МиБ свободного места:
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
:local ver "0.9.19"
# Образ в реестре (многоархитектурный: RouterOS берёт arm64, arm или amd64 сам).
# Другой образ (своё зеркало реестра, другая версия) задаётся :global AWG31IMAGE "<имя:тег>".
# Если ваша версия не принимает реестр в имени, задайте
# /container/config/set registry-url=https://ghcr.io и укажите имя без ghcr.io/.
:local image "ghcr.io/stepm65/awg31-docker:0.9.19"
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
:local cip "192.168.253.2"
:local rip "192.168.253.1"
# IPv6 внутри veth (ULA). Тот же адрес контейнер выведет сам, если на veth нет IPv6.
:local cip6 "fd00:192:168:253::2"
:local rip6 "fd00:192:168:253::1"
:local dns "1.1.1.1"
# Состояние контейнера awg31 одним словом: none (нет), busy (качается или распаковывается),
# stopped, running, failed, other. Читаем print as-value: на проверенном CHR в нём нет поля status,
# состояние лежит в флагах: downloading/extracting (идёт загрузка), stopped (остановлен),
# download/extract failed (загрузка не удалась, причина в поле about); у работающего контейнера
# флагов нет (есть healthy, memory-current). Поле status тоже учитываем, если оно есть в другой
# версии RouterOS. Поиск по status= через find на CHR ничего не находил.
# (Результат копится в переменной и возвращается в конце: :return внутри цикла ненадёжен.)
:local cstate do={
  :local st "none"
  :foreach r in=[/container/print as-value where name="awg31"] do={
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
  :local t ""
  :foreach r in=[/container/print as-value where name="awg31"] do={
    :if ([:typeof ($r->"about")] != "nil") do={ :set t [:tostr ($r->"about")] }
  }
  :return $t
}
# Остановить и удалить контейнер awg31 вместе с распакованным образом ($1 — каталог base).
:local cdrop do={
  :do { /container/stop [find name="awg31"] } on-error={}
  :do { /container/remove [find name="awg31"] } on-error={}
  :local w 0
  :while (([:len [/container/find name="awg31"]] > 0) && ($w < 30)) do={ :delay 2s; :set w ($w + 1) }
  :do { /file/remove [find name=($1 . "/root")] } on-error={}
}
# true, если образ контейнера уже загружен: у контейнера из реестра поле tag пусто, пока идёт загрузка
# (и остаётся пустым, если загрузка не удалась), а после неё содержит имя образа.
:local chasimage do={
  :local ok false
  :foreach r in=[/container/print as-value where name="awg31"] do={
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
:local base "awg31"
:if ([:len $disk] > 0) do={ :set base ($disk . "/awg31") }
:local datapath ($base . "/data")
:if ([:len $datadir] > 0) do={ :set datapath $datadir }
# Диск ищем в /disk, а не в /file: одноимённый обычный каталог (например usb1, оставшийся от неудачного
# запуска) диском не является, и контейнер в нём создать нельзя.
:if ([:len $disk] > 0) do={
  :local diskOk false
  :do { :if ([:len [/disk/find where slot=$disk]] > 0) do={ :set diskOk true } } on-error={ :set diskOk ([:len [/file/find name=$disk]] > 0) }
  :if (!$diskOk) do={ :error ("disk " . $disk . " not found (see /disk/print). Use :global AWG31DISK \"\" for the internal storage or a slot from /disk/print; a RAM disk is /disk/add type=tmpfs tmpfs-max-size=100M, then :global AWG31DISK \"tmp1\"") }
}
:if ([:len $disk] = 0) do={
  :local free [/system/resource/get free-hdd-space]
  :put ("internal flash, free MiB: " . ($free / 1048576))
  :if ($free < 62914560) do={ :error "less than 60 MiB free on internal flash: free some space, attach a USB disk (:global AWG31DISK \"<slot>\"), or use a RAM disk (see the header of this file)" }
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
:local reltar ("awg31-" . $ver . "-linux-" . $atag . ".tar")

# Место на выбранном диске. При новой установке нужно 60 МиБ (распакованный образ, данные и запас);
# при обновлении старый образ удаляется первым, поэтому только предупреждаем. Диск, который не
# сообщает свободное место, пропускаем.
:if ([:len $disk] > 0) do={
  :local dfree ""
  :do { :set dfree [:tonum [/disk/get [find where slot=$disk] free]] } on-error={}
  :if ([:typeof $dfree] = "num") do={
    :put ("disk " . $disk . ", free MiB: " . ($dfree / 1048576))
    :if ($dfree < 62914560) do={
      :if ([:len [/container/find name="awg31"]] = 0) do={
        :error ("less than 60 MiB free on disk " . $disk . ": free some space or pick another disk (:global AWG31DISK \"<slot>\", see /disk/print). Nothing was changed")
      }
      :put ("WARNING: less than 60 MiB free on disk " . $disk . ": the new image may not fit")
    }
  }
}
# Подсеть veth не должна пересекаться с адресами на других интерфейсах: иначе роутер отправит ответы
# контейнеру не туда. Считаем по маске: адрес контейнера попадает в чужую сеть или чужой адрес лежит
# в нашей /30. Отключённые адреса не мешают. Строку, которую не удалось разобрать, пропускаем.
:local clash ""
:foreach a in=[/ip/address/find where disabled=no] do={
  :do {
    :local aif [:tostr [/ip/address/get $a interface]]
    :local adr [:tostr [/ip/address/get $a address]]
    :local sl [:find $adr "/"]
    :if (($aif != "veth-awg31") && ([:typeof $sl] = "num")) do={
      :local aip [:toip [:pick $adr 0 $sl]]
      :local alen [:tonum [:pick $adr ($sl + 1) [:len $adr]]]
      :if (($alen > 0) && ($alen <= 32)) do={
        :if ($alen > 30) do={ :set alen 30 }
        :local amask (255.255.255.255 << (32 - $alen))
        :if (($aip & $amask) = ([:toip $cip] & $amask)) do={ :set clash ($adr . " on " . $aif) }
      }
    }
  } on-error={}
}
:if ([:len $clash] > 0) do={
  :error ("the container subnet " . $rip . "/30 overlaps with " . $clash . ": remove or change that address, then run the script again. Nothing was changed")
}

# --- 1. veth и адрес роутера ---
:if ([:len [/interface/veth/find name="veth-awg31"]] = 0) do={
  /interface/veth/add name="veth-awg31" address=($cip . "/30," . $cip6 . "/64") gateway=$rip gateway6=$rip6
  :put "+ veth-awg31 (IPv4 + IPv6)"
}
:if ([:len [/ip/address/find interface="veth-awg31"]] = 0) do={
  /ip/address/add address=($rip . "/30") interface="veth-awg31"
  :put ("+ router address " . $rip . "/30")
}
:do {
  :if ([:len [/ipv6/address/find interface="veth-awg31"]] = 0) do={
    /ipv6/address/add address=($rip6 . "/64") interface="veth-awg31" advertise=no
    :put ("+ router IPv6 " . $rip6 . "/64")
  }
} on-error={ :put "IPv6 is disabled on the router: the container will use IPv4 only" }

# --- 2. Переменные окружения (список awg31 пересоздаётся целиком) ---
/container/envs/remove [find list="awg31"]
/container/envs/add list="awg31" key="TZ" value="UTC"
/container/envs/add list="awg31" key="UI_TLS" value="auto"
/container/envs/add list="awg31" key="UI_TLS_SANS" value=$cip
/container/envs/add list="awg31" key="AWG_AUTO_ROUTE" value="on"
/container/envs/add list="awg31" key="AWG_KILLSWITCH" value="on"
/container/envs/add list="awg31" key="AWG_ENABLE_IPV6" value="on"
/container/envs/add list="awg31" key="HEALTH_LISTEN" value=":8081"
/container/envs/add list="awg31" key="HEALTH_MAX_HANDSHAKE_SEC" value="180"
/container/envs/add list="awg31" key="DNS_ENABLE" value="on"
/container/envs/add list="awg31" key="GOMEMLIMIT" value="64MiB"

# --- 3. Том для данных (профили, пароль, сертификат); пересоздаётся, чтобы подхватить новый путь ---
/container/mounts/remove [find list="awg31-data"]
/container/mounts/add list="awg31-data" src=$datapath dst="/data"

# --- 4. Контейнер ---
# Контейнер от прошлой неудачной загрузки (флаг download/extract failed) не оставляем: удаляем и
# создаём заново, иначе повторный запуск «сохранил бы» нерабочий контейнер.
:if (([:len [/container/find name="awg31"]] > 0) && ([$cstate] = "failed")) do={
  :put ("the previous download of the image failed (" . [$cabout] . "): removing that container and trying again")
  $cdrop $base
}
# Обновление: если контейнер уже есть, а задан .tar (или :global AWG31UPGRADE true для образа
# из реестра), старый контейнер останавливается и удаляется, затем ставится новый образ.
# Данные (/data: профили, правила, пароль) лежат отдельно в $datapath и сохраняются.
:global AWG31UPGRADE
:local upgrade false
:if ([:typeof $AWG31UPGRADE] = "bool") do={ :set upgrade $AWG31UPGRADE }
:if ([:len $tarfile] > 0) do={ :set upgrade true }
:if (([:len [/container/find name="awg31"]] > 0) && $upgrade) do={
  :put "upgrade: stopping the old container awg31 (data in /data is kept)"
  :do { /container/stop [find name="awg31"] } on-error={}
  :local w 0
  :while ((([$cstate] = "running") || ([$cstate] = "busy")) && ($w < 30)) do={ :delay 2s; :set w ($w + 1) }
  /container/remove [find name="awg31"]
  :set w 0
  :while (([:len [/container/find name="awg31"]] > 0) && $w < 30) do={ :delay 2s; :set w ($w + 1) }
  :do { /file/remove [find name=($base . "/root")] } on-error={}
  :delay 2s
  :put "- old container awg31 removed"
}
:if (([:len [/container/find name="awg31"]] > 0) && !$upgrade) do={
  :put "container awg31 already exists and is kept as is. To upgrade: set :global AWG31TAR to the new .tar (or :global AWG31UPGRADE true for the registry image) and run the script again"
}
# Контейнер уже есть и обновление не запрошено — оставляем как есть. Иначе создаём; образ берётся
# из реестра ghcr.io или из .tar, указанного в AWG31TAR. Скачивать .tar из релиза GitHub с самого
# роутера нельзя: ответ github.com содержит заголовок больше, чем принимает /tool/fetch.
:local useTar ([:len $tarfile] > 0)
:local ready ([:len [/container/find name="awg31"]] > 0)
:if (!$ready) do={
  # Ошибка /container/add (имя параметра, диск, образ) останавливает скрипт с сообщением RouterOS.
  :if ($useTar) do={
    /container/add name="awg31" file=$tarfile interface="veth-awg31" root-dir=($base . "/root") \
      envlist="awg31" mountlists="awg31-data" hostname="awg31" dns=$dns start-on-boot=yes logging=yes
  } else={
    /container/add name="awg31" remote-image=$image interface="veth-awg31" root-dir=($base . "/root") \
      envlist="awg31" mountlists="awg31-data" hostname="awg31" dns=$dns start-on-boot=yes logging=yes
  }
  :put "+ container awg31 added (downloading and unpacking the image can take a few minutes)"

  # --- 5. Дождаться распаковки ---
  # Из реестра образ обычно скачивается за секунды. Загрузка считается неудавшейся, если контейнер
  # остановился без образа (tag пуст) шесть проверок подряд (30 с) или за 4 минуты не началась.
  :local state "busy"
  :local tries 0
  :local idle 0
  :local seenBusy false
  :while ($state = "busy" && $tries < 120) do={
    :do {
      :local cs [$cstate]
      :if ($cs = "busy") do={ :set seenBusy true; :set idle 0 }
      :if ($cs = "failed") do={ :set state "failed" }
      :local stable ($seenBusy || ($tries >= 2))
      :if ((($cs = "running") || ($cs = "stopped")) && ($useTar || [$chasimage]) && $stable) do={ :set state "ready" }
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
    :local why [$cabout]
    :if ([:len $why] = 0) do={ :set why "no reason given, see /log/print where topics~\"container\"" }
    $cdrop $base
    :if ($useTar) do={ :error ("the container did not unpack from the archive: " . $why) }
    :error ("the image did not download from the registry ghcr.io: " . $why . ". If the router cannot reach ghcr.io (/ping ghcr.io), download " . $reltar . " from https://github.com/stepm65/awg31-docker/releases/tag/v" . $ver . " on a computer, upload it to Files and run :global AWG31TAR \"" . $reltar . "\" and /import install-container.rsc")
  }
  :if ($state = "busy") do={ :put "the container is still unpacking after 10 minutes: check /container/print" }
  :set ready true
}
:if (!$ready) do={ :error "the container could not be created: check /container/print and the log" }

# Токен первичной настройки появится в журнале после запуска: запоминаем, сколько записей было.
:local tokensBefore [:len [/log/find where message~"SETUP TOKEN"]]
# Привилегированный режим: включается и новому, и уже существующему контейнеру. Параметр
# privileged появился в RouterOS 7.24; команда собирается через :parse, иначе старая версия
# не разобрала бы весь скрипт. Работающий контейнер для этого останавливается и запускается снова.
:if ($wantPriv && !$privOK) do={
  :put ("RouterOS " . $rosv . " has no privileged mode for containers (7.24+): the container runs unprivileged")
}
:if ($wantPriv && $privOK && ([:len [/container/find name="awg31"]] > 0)) do={
  :local isPriv ""
  :foreach r in=[/container/print as-value where name="awg31"] do={
    :if ([:typeof ($r->"privileged")] != "nil") do={ :set isPriv [:tostr ($r->"privileged")] }
  }
  :if (($isPriv != "true") && ($isPriv != "yes")) do={
    :if ([$cstate] = "running") do={
      :put "stopping the container to switch it to privileged mode ..."
      :do { /container/stop [find name="awg31"] } on-error={}
      :local w 0
      :while (([$cstate] != "stopped") && ($w < 30)) do={ :delay 2s; :set w ($w + 1) }
    }
    :do {
      :local setPriv [:parse "/container/set awg31 privileged=yes"]
      $setPriv
      :put "+ container awg31: privileged=yes"
    } on-error={ :put "could not set privileged=yes: run /container/stop awg31; /container/set awg31 privileged=yes; /container/start awg31" }
  } else={
    :put "container awg31 already runs in privileged mode"
  }
}
:if (!$wantPriv) do={ :put "privileged mode is off (AWG31PRIVILEGED false)" }
:do { /container/start [find name="awg31"] } on-error={ :put "the container is already running or not ready yet: check /container/print, then /container/start awg31" }
:local rw 0
:while (([$cstate] != "running") && ($rw < 10)) do={ :delay 2s; :set rw ($rw + 1) }
:if ([$cstate] != "running") do={ :put "the container is not running yet: check /container/print and /log/print where topics~\"container\"" }

# --- 5a. Удалить .tar после распаковки ---
# Образ уже распакован в root-dir, архив больше не нужен и занимает столько же флеш-памяти.
# :global AWG31KEEPTAR true оставляет его (нужно, если root-dir на tmpfs и распаковывается заново).
:global AWG31KEEPTAR
:local keeptar false
:if ([:typeof $AWG31KEEPTAR] = "bool") do={ :set keeptar $AWG31KEEPTAR }
:if (($useTar) && !$keeptar) do={
  :local cs2 [$cstate]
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
    :local q "v=1"
    :if ([:typeof $AWG31ALL] = "bool") do={ :if ($AWG31ALL) do={ :set q ($q . "&all=1") } }
    :if ([:typeof $AWG31LIST] = "str") do={ :if ([:len $AWG31LIST] > 0) do={ :set q ($q . "&list=" . $AWG31LIST) } }
    :if ([:typeof $AWG31IIFLIST] = "str") do={ :if ([:len $AWG31IIFLIST] > 0) do={ :set q ($q . "&iif=" . $AWG31IIFLIST) } }
    :if ([:typeof $AWG31LAST] = "bool") do={ :if ($AWG31LAST) do={ :set q ($q . "&last=1") } }
    :local su ("https://" . $cip . ":8443/router-setup.rsc?" . $q)
    :put "asking the container for its router-setup.rsc (it needs a few seconds to start, up to 90 s) ..."
    :local got false
    :local n 0
    :while (!$got && $n < 18) do={
      :do { /tool/fetch url=$su dst-path="awg31-router-setup.rsc" check-certificate=no; :set got true } on-error={}
      :if (!$got) do={ :delay 5s; :set n ($n + 1) }
    }
    :if ($got) do={
      :put "applying the router-setup script from the container ..."
      :do {
        /import file-name="awg31-router-setup.rsc"
        :set setupDone true
        :do { /file/remove [find name="awg31-router-setup.rsc"] } on-error={}
      } on-error={ :put "router-setup failed: read its messages above; the file awg31-router-setup.rsc is kept, /import it again after fixing the cause" }
    } else={
      :if ([:len [/ip/firewall/nat/find comment="awg31_nat"]] > 0) do={
        :put "the container did not answer, but the awg31_* rules are already on the router: nothing to do"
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
:put "waiting for the container to print the one-time setup token (up to 2 minutes) ..."
:while (([:len $token] = 0) && ($tw < 24)) do={
  :do {
    :local ids [/log/find where message~"SETUP TOKEN"]
    :if ([:len $ids] > $tokensBefore) do={
      :local m [/log/get [:pick $ids ([:len $ids] - 1)] message]
      :local p [:find $m "SETUP TOKEN): "]
      :if ([:typeof $p] = "num") do={ :set token [:pick $m ($p + 14) [:len $m]] }
    }
  } on-error={}
  :if ([:len $token] = 0) do={ :delay 5s; :set tw ($tw + 1) }
}
:put "==="
:put ("Web console: https://" . $cip . ":8443 (open it from a computer in your LAN; the certificate is self-signed)")
:if ([:len $token] > 0) do={
  :put ("One-time setup token (enter it on the first page): " . $token)
} else={
  :put "Setup token not found in the log: a password is already set, or the container is still starting. To look again: /log/print where message~\"SETUP TOKEN\""
}
:if (!$setupDone) do={ :put "Next: /import router-setup.rsc" }
}
