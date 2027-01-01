# LibreFMscope

[Русский](README.ru.md) · [First boot on Windows](docs/start.en.md) · [Первый запуск в Windows](docs/start.ru.md) · [Signal path](docs/architecture.md) · [Build guide](docs/build.md)

Monitor the whole **87.5-108 MHz FM band** from a browser. Click a station to listen in stereo, inspect its multiplex, save a measurement and compare it with another broadcast. Two additional FPGA receivers can keep recording while you retune the main one.

**Hardware** · LibreSDR Rev.5  
**Status** · 0.9.0-beta.12 · experimental pre-release · English and Russian UI and reports.

## Start on LibreSDR Rev.5

**A disk image is optional.** With an empty microSD card of 4 GB or more, an MBR partition table and a first partition formatted as FAT32, just copy the files.

1. [Download the SD ZIP](https://github.com/sdr-fun/LibreFMscope/releases/download/v0.9.0-beta.12/LibreFMscope-0.9.0-beta.12-SD.zip) and extract it on your computer.
2. Copy the contents of the extracted folder to the top level of the card. Opening the card should immediately show `boot.bin`, `IP.txt` and the other files. Leave `uramdisk.image.gz` compressed.
3. With power off, insert the card. Select SD boot, connect an FM antenna to RX1 and Ethernet to your router, then power up.
4. Open **[http://fmscope.local/](http://fmscope.local/)**. If it does not open, find `fmscope` in the router's device list and open the IP it received.
5. Click a frequency below the spectrum, turn down the volume and click **Listen**.

### Which address should I use?

- **Router with DHCP** - the router assigns the address and subnet mask.
- **Direct cable without DHCP** - the board uses **[10.0.9.126](http://10.0.9.126/)** with subnet mask **255.255.255.0** (`/24`). Set the PC Ethernet adapter to an address such as `10.0.9.10` with the same mask.
- **Your own address** - open `IP.txt` on the card in a text editor. Enter an unused IP on your network, for example `192.168.1.126`, on a single line. The default mask is **255.255.255.0** (`/24`). To use a different mask, include the prefix, for example `192.168.1.126/23` for `255.255.254.0`. Save it, insert the card with the board powered down, then power up. In this example open `http://192.168.1.126/`.

The board reads `IP.txt` on every boot. Leave it empty or keep only lines starting with `#` to use the web settings. See the [Windows guide](docs/start.en.md).

### Already running LibreFMscope?

Open **System** and choose the [full .fms update](https://github.com/sdr-fun/LibreFMscope/releases/download/v0.9.0-beta.12/LibreFMscope-0.9.0-beta.12.fms). Your address and recordings are preserved. Earlier versions need this update to read `IP.txt`.

### What is the 10 MHz input for?

Leave it disconnected for normal listening. With an external frequency reference, the **LED above the 10 MHz connector** (D10) lights after about one second. A green **10 MHz LOCK** appears by the clock when the frequency stabilizes.

[All downloads including the optional image with a separate data partition](https://github.com/sdr-fun/LibreFMscope/releases/tag/v0.9.0-beta.12) · [Discussions](https://github.com/sdr-fun/LibreFMscope/discussions)

> **Network access**  
> Anyone who can reach HTTP port 80 can control the receiver and delete recordings. The debug SSH login is publicly known (`root` / `libre`). Run `fm-passwd` to change it or create the empty file `/sd/data/ssh/disabled` on the board and reboot. Keep both services off the public Internet.

Hover over a reading or focus it with Tab to see its meaning, units and reference. On a phone, tap the card. Esc dismisses a hint.

![Live reception at 104.40 MHz with the FM panorama, waterfall, MPX spectrum and ETSI mask](images/live-en.png)

Europa Plus at 104.40 MHz in Strezhevoy with a 10 MHz reference and the ETSI mask. English interface, 0.9.0-beta.12. [View full size](images/live-en.png) · [Russian interface](images/live-ru.png)

## What you can measure

- Click a frequency under the spectrum to tune. The waterfall covers 30, 60 or 120 seconds. The bottom third compresses time by 10. Changing gain or speed keeps existing rows.
- Check peak deviation, MPX power, time outside ±75 kHz, stereo balance and correlation, pilot and RDS. Inspect the 2048-point FPGA spectrum or zoom into an 8192-point browser FFT.
- Store up to 100 completed measurements on SD. Compare A and B, review the reasons for a score, and download a report in either language.
- Check the 120 s carrier offset, frequency lock and NTP clock in the header. Use MPX Persistence to see how the spectrum changes.
- Record two independently tuned mono MP3 programmes in hourly parts. Three optional network outputs follow RX1 (stereo), A and B (dual mono). All start disabled on new cards. Select **Livewire Standard** (5 ms) or **RTP** (1 ms) with SAP/SDP.
- Check the sign of a carrier offset relative to the tuned frequency. External 10 MHz and PPS monitoring is experimental.

RF levels use dBFS. The receiver reference, antenna, interference, overload and multipath all affect results. Spectral masks and scores are engineering aids. A compliance decision requires calibrated equipment and a controlled measurement setup. The network sender uses its own clock and does not provide PTP lock.

## About this project

**Denis Koryakin (Денис Корякин)** developed LibreFMscope in collaboration with **OpenAI GPT**, including the software and FPGA logic.  
[Email](mailto:denis@strezhi.ru) · [Telegram @Denisfk1985](https://t.me/Denisfk1985) · [Contributing test results](CONTRIBUTING.md) · [Third-party components](THIRD_PARTY.md)
