# LibreFMscope 0.9.0-beta.10 · pre-release

[English setup](docs/start.en.md) · [Установка на русском](docs/start.ru.md)

**LibreSDR Rev.5** · experimental firmware

This build shows the entire FM band and 30, 60 or 120 seconds of history below it. Click any station to hear the main RX1 audio. Record two other frequencies independently in hourly mono MP3 parts. Keep earlier measurements for comparison, export bilingual PDF reports and try stereo network audio with a selectable name and channel.

На панораме видны весь FM-диапазон и история за 30, 60 или 120 секунд. Нажмите на станцию для настройки. Записывайте две другие частоты в MP3 по часам, удаляйте завершённые файлы по отдельности, сравнивайте замеры и выгружайте PDF. У стереовыхода RX1 в сеть настраиваются имя и номер канала.

**Build 140** requests DHCP on a new card. Open [fmscope.local](http://fmscope.local/) or use the IP in the router's client list. Change the name or set a fixed address in **System → Local network**. For an existing installation, use **.fms** to install network support. Existing cards keep 10.0.9.126 until reconfigured.

**Сборка 140** получает IP по DHCP на новой карте. Откройте [fmscope.local](http://fmscope.local/) или найдите IP в списке клиентов роутера. Имя и статический IP задаются в **Система → Локальная сеть**. Для обновления используйте **.fms**. На старых картах останется 10.0.9.126, пока вы его не измените.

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
