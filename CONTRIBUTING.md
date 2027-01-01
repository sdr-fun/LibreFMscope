# Testing a beta / Проверка бета-версии

## English

Use ASCII hyphens (-) in maintained text, including ranges, help, reports and release notes. Keep the mathematical minus for signed readings. Run `python -B tests/text_style.py` before submitting changes.

For a repeatable report include the build number from **System**, board revision, installation method, browser, display scaling and steps. For a low frame rate include all three readings from **Refresh rate**, FFT size, open tabs, waterfall state, audio and active recorders.

For an RF question give the frequency, gain mode and level, reference source, measurement duration and whether clipping or buffer overruns increased. For a network sender include packet time and counter changes over a stated interval. State which receiver or software decoded the audio and name.

Use synthetic samples or material you can share. Remove personal data, location, station presets and network details before sharing screenshots. Never attach a used SD image, a changed password file or private keys.

## Русский

В текстах, диапазонах, подсказках, отчётах и описаниях выпуска используйте короткий дефис (-). В измерениях сохраняйте математический минус. Перед отправкой выполните `python -B tests/text_style.py`.

Для повторения ошибки укажите сборку из раздела **Система**, ревизию платы, способ установки, браузер, масштаб и последовательность действий. При низком FPS приложите три цифры из **Скорость обновления**, размер FFT, число вкладок, состояние водопада, звука и архивов.

Для измерений укажите частоту, режим и уровень усиления, источник опоры, длительность и изменения счётчиков перегрузки и пропусков. Для сетевого звука добавьте профиль, изменения счётчиков за известный интервал и название принимающей программы или устройства.

Используйте тестовые сигналы или разрешённые для публикации материалы. Проверьте снимки на наличие личных данных, адресов и названий своих станций. Не прикладывайте образ рабочей карты, файлы с изменёнными паролями или закрытые ключи.
