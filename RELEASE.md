# LibreFMscope 0.9.0-beta.11 · pre-release

[English setup](docs/start.en.md) · [Установка на русском](docs/start.ru.md)

**LibreSDR Rev.5** · experimental firmware

**Build 141 · 10 MHz indicator.** D10 (PL_LED0) lights after the FPGA counts 10 million input periods in about one second. The indicator clears on an invalid window or a 1.25 s timeout measured from the last window boundary. Check the same signal under **System → Reference and timing**. PPS is optional. D10 does not indicate oscillator lock.

**Сборка 141 · индикатор 10 МГц.** Светодиод D10 (PL_LED0) загорается, когда ПЛИС насчитает 10 миллионов периодов входного сигнала примерно за секунду. При неверном интервале или через 1,25 с после последней границы окна без нового результата D10 гаснет. Тот же сигнал виден в **Система → Опора и время**. PPS для этого не нужен. Индикатор не подтверждает синхронизацию генератора.

**Upgrading an existing receiver?** Install **LibreFMscope-0.9.0-beta.11.fms** in System. The .fmu updates the application only. A matching .fms can still be installed after the .fmu. Finish recording and measurements before the reboot. Network settings are preserved.

**Для обновления работающей платы** выберите **LibreFMscope-0.9.0-beta.11.fms** в разделе «Система». Пакет .fmu обновляет только приложение. Если он уже установлен, выберите .fms той же версии. Завершите записи и замеры перед перезагрузкой. Сетевые настройки сохранятся.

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
