# LibreFMscope

[Русский](README.ru.md) · [First boot on Windows](docs/start.en.md) · [Первый запуск в Windows](docs/start.ru.md) · [Signal path](docs/architecture.md) · [Build guide](docs/build.md)

Monitor the whole **87.5-108 MHz FM band** from a browser. Click a station to listen in stereo, inspect its multiplex, save a measurement and compare it with another broadcast. Two additional FPGA receivers can keep recording while you retune the main one.

**Hardware** · LibreSDR Rev.5  
**Status** · 0.9.0-beta.11 · experimental pre-release · English and Russian UI and reports.

![Live reception at 105.00 MHz with the FM panorama, waterfall, MPX spectrum and ETSI mask](images/live-en.png)

Off-air reception at 105.00 MHz in the English interface (0.9.0-beta.9). [View full size](images/live-en.png) · [Russian interface](images/live-ru.png)

[Release and downloads](https://github.com/sdr-fun/LibreFMscope/releases/tag/v0.9.0-beta.11) · [FAT32 files](https://github.com/sdr-fun/LibreFMscope/releases/download/v0.9.0-beta.11/LibreFMscope-0.9.0-beta.11-SD.zip) · [Full SD image](https://github.com/sdr-fun/LibreFMscope/releases/download/v0.9.0-beta.11/LibreFMscope-0.9.0-beta.11-4GB-ext4.img.gz) · [Discussions](https://github.com/sdr-fun/LibreFMscope/discussions)

**New in beta.11** · D10 lights after about one second of valid external 10 MHz input. Install the [full .fms package](https://github.com/sdr-fun/LibreFMscope/releases/download/v0.9.0-beta.11/LibreFMscope-0.9.0-beta.11.fms) under System to update the FPGA.

## First start

1. Open **Releases**, choose the matching pre-release and expand **Assets**. For a first installation on a blank FAT32 card, download **LibreFMscope-0.9.0-beta.11-SD.zip**.
2. Extract its six files to the root of the first FAT32 partition on an MBR card. Linux and the FPGA design are included. Keep `uramdisk.image.gz` compressed.
3. With power disconnected, insert the card, select SD boot, connect an FM antenna to RX1 and plug in Ethernet.
4. Power up on a trusted LAN with DHCP and open **[http://fmscope.local/](http://fmscope.local/)**. If the name does not resolve, find `fmscope` in your router's client list and open its IP address over HTTP.
5. Click a peak, turn the volume down and press **Listen**.

Under **System → Local network**, change the name or choose DHCP or static IPv4. A direct cable without DHCP uses **10.0.9.126**. Upgrade older systems with **.fms** to enable these options and retain the existing address until you change it.

Open **LibreFMscope-0.9.0-beta.11-START.html** on your PC to read the guide offline and check downloaded packages or the six files on your card in the browser.

[Follow the illustrated setup](docs/start.en.md) for a direct PC connection, SD layout, network settings, troubleshooting and recovery. You can also write a complete card image with a separate journaled ext4 data partition.

> **Network access**  
> Anyone who can reach HTTP port 80 can control the receiver and delete recordings. The debug SSH login is publicly known (`root` / `libre`). Run `fm-passwd` to change it or create the empty file `/sd/data/ssh/disabled` on the board and reboot. Keep both services off the public Internet.

Hover over a reading or focus it with Tab to see its meaning, units and reference. On a phone, tap the card. Esc dismisses a hint.

## What you can measure

- Click a frequency under the spectrum to tune. The waterfall covers 30, 60 or 120 seconds. The bottom third compresses time by 10. Changing gain or speed keeps existing rows.
- Check peak deviation, MPX power, time outside ±75 kHz, stereo balance and correlation, pilot and RDS. Inspect the 2048-point FPGA spectrum or zoom into an 8192-point browser FFT.
- Store up to 100 completed measurements on SD. Compare A and B, review the reasons for a score, and download a report in either language.
- Record two independently tuned mono MP3 programmes in hourly parts. The separate stereo network output follows RX1. Select **Livewire Standard** (5 ms) or **RTP** (1 ms) with SAP/SDP.
- Check the sign of a carrier offset relative to the tuned frequency. External 10 MHz and PPS monitoring is experimental.

RF levels use dBFS. The receiver reference, antenna, interference, overload and multipath all affect results. Spectral masks and scores are engineering aids. A compliance decision requires calibrated equipment and a controlled measurement setup. The network sender uses its own clock and does not provide PTP lock.

## About this project

**Denis Koryakin (Денис Корякин)** developed LibreFMscope in collaboration with **OpenAI GPT**, including the software and FPGA logic.  
[Email](mailto:denis@strezhi.ru) · [Telegram @Denisfk1985](https://t.me/Denisfk1985) · [Contributing test results](CONTRIBUTING.md) · [Third-party components](THIRD_PARTY.md)
