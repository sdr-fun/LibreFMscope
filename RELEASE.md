# LibreFMscope 0.9.0-beta.12 · pre-release

[English setup](docs/start.en.md) · [Установка на русском](docs/start.ru.md)

**LibreSDR Rev.5** · experimental firmware

**First install** · Copy everything from **-SD.zip** to the root of the first FAT32 partition on an MBR card. Open **http://fmscope.local/** on a router network. Without DHCP the board uses **10.0.9.126**, subnet mask **255.255.255.0** (`/24`). You can put a different IP on one line in `IP.txt`. An address without a prefix uses the same `/24` mask. The LED above the 10 MHz connector indicates reference presence.

**Первая установка** · Распакуйте **-SD.zip** и скопируйте всё в корень FAT32 на карте с разметкой MBR. С роутером откройте **http://fmscope.local/**. Без DHCP адрес платы **10.0.9.126**, маска **255.255.255.0** (`/24`). В `IP.txt` можно вписать свой IP одной строкой. Для адреса без префикса действует та же маска `/24`. Наличие внешней опоры показывает светодиод над разъёмом 10 МГц.

**Build 145 · oscillator calibration.** Automatic 10 MHz trim, manual DAC control and LD v1 storage on U32. The receiver holds its code on reference loss and waits for 12 consistent gates before adjusting again. The corrected carrier estimate appears above the raw reading. Install the full .fms for EEPROM access and reload your browser tab.

**Сборка 145 · калибровка генератора.** Автоподстройка по 10 МГц, ручная установка кода ЦАП и хранение на U32 в формате LD v1. При потере опоры код удерживается. Для возобновления подстройки нужны 12 последовательных стабильных окон. Оценка смещения несущей с поправкой видна над исходным значением. Установите полный пакет .fms для доступа к EEPROM и обновите страницу браузера.

The header shows local time, carrier offset Δf and a green 10 MHz LOCK indicator. The offset uses up to 120 seconds on one frequency. Green confirms frequency stability. MPX Persistence shows the live trace over fading earlier spectra.

Click the clock to configure NTP. The default is [time.cloudflare.com](https://developers.cloudflare.com/time-services/ntp/). On an isolated LAN enter a local server IP. The analyzer checks the time every 30 minutes. If NTP is unavailable at startup the first browser supplies the time. Display times use the browser's time zone.

Assign a different unused channel to each network output. RX1 sends stereo. A and B use the matching archive tuners and duplicate mono into L/R. Streaming and SD recording are independent. All outputs are off on a fresh card.

В шапке появились часы, смещение несущей Δf и зелёный индикатор 10 МГц LOCK. Для Δf используются до 120 с непрерывного приёма одной станции. Зелёный индикатор подтверждает стабилизацию по частоте. Для спектра MPX доступно «Накопление» с плавным затуханием следов.

Нажмите на часы, чтобы задать сервер NTP. По умолчанию выбран [time.cloudflare.com](https://developers.cloudflare.com/time-services/ntp/). В изолированной сети укажите IP местного сервера. Проверка выполняется каждые 30 минут. При недоступности сервера после загрузки время задаёт первый подключившийся браузер. Часовой пояс берётся из браузера.

Для каждого из трёх сетевых выходов выберите отдельный свободный канал. RX1 передаёт стерео. A и B используют частоты одноимённых архивных приёмников и дублируют моно в L/R. Запись на карту и передача включаются независимо. На новой карте все выходы выключены.

**Upgrading an existing receiver?** Install **LibreFMscope-0.9.0-beta.12.fms** in System. The .fmu updates the application only. A matching .fms can still be installed after the .fmu. Finish recording and measurements before the reboot. Network settings are preserved.

**Для обновления работающей платы** выберите **LibreFMscope-0.9.0-beta.12.fms** в разделе «Система». Пакет .fmu обновляет только приложение. Если он уже установлен, выберите .fms той же версии. Завершите записи и замеры перед перезагрузкой. Сетевые настройки сохранятся.

| Asset ending | English | Русский |
|---|---|---|
| **-START.html** | Offline guide and six-file verifier | Автономная инструкция и проверка шести файлов |
| **-SD.zip** | First boot on a blank MBR/FAT32 card | Первый запуск на пустой карте MBR/FAT32 |
| **-4GB-ext4.img.gz** | Whole card image, erases the target | Полный образ, стирает разметку и данные |
| **.fmu** | Signed app update | Подписанное обновление приложения |
| **.fms** | Signed full system including FPGA | Подписанная система с ПЛИС |
| **-source-and-build.zip** | Source and build bundle | Исходники и готовая сборка |
| **.sha256** | Checksums | Контрольные суммы |

**Read before connecting.** Use an isolated LAN. HTTP has no password. Change the public SSH password or disable SSH. Keep power connected while updating. RTP uses a local clock without PTP. Measurements are indicative.

**Перед подключением.** Используйте изолированную локальную сеть. У WEB нет пароля. Смените известный пароль SSH или отключите SSH. Обновляйте при стабильном питании. Сетевой звук использует локальные часы без PTP. Измерения ориентировочные.

Denis Koryakin / Денис Корякин · developed in collaboration with OpenAI GPT · [Email](mailto:denis@strezhi.ru) · [Telegram](https://t.me/Denisfk1985)
