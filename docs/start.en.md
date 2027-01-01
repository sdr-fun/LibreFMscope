# First boot on Windows

[Project home](../README.md) · [Русский](start.ru.md)

**A successful first boot** gives you a moving spectrum, a station you recognise and stereo audio in your browser. You need a microSD card, a reader, an Ethernet cable and an FM antenna. The board software is already built.

**Just copy the contents of -SD.zip to an MBR card with a FAT32 partition. A disk image is optional.** Connect the board to a router and open [http://fmscope.local/](http://fmscope.local/). The router assigns the IP and subnet mask. Without DHCP the board uses **10.0.9.126** with mask **255.255.255.0** (`/24`). You can put your own IP in `IP.txt` before power-up.

## 1. Check your board and pick a download

Use a **LibreSDR Rev.5**. Check your hardware first if the pinout, radio or reference differs. Keep your working card as a backup. Use a spare blank card of 4 GB or larger.

Open **Releases → v0.9.0-beta.12 → Assets** on the project page. If you see only source code, check that you have opened the pre-release page.

| What you have | File to download |
|---|---|
| A blank MBR card with FAT32 as its first partition | **LibreFMscope-0.9.0-beta.12-SD.zip** |
| An unpartitioned, GPT or exFAT card, or a need for journaled storage | **LibreFMscope-0.9.0-beta.12-4GB-ext4.img.gz** |
| A working unit that only needs the application updated | **LibreFMscope-0.9.0-beta.12.fmu** |
| A working unit that needs Linux and FPGA updates as well | **LibreFMscope-0.9.0-beta.12.fms** |
| A development setup for exploring or changing the project | **LibreFMscope-0.9.0-beta.12-source-and-build.zip** |

For a local copy check, download **LibreFMscope-0.9.0-beta.12-START.html** as well. Open it offline on the PC. Before extracting anything, click **Verify → Choose a download** and select the original ZIP or IMG.GZ. If the check fails, verify the version and download again. After copying the files, click **Select files on SD** and select all six files directly on the card. The guide checks contents and lists missing or changed files. Partition layout is outside this check.

For first boot, choose **one** of the two installation methods below. Both include Linux and the FPGA design. You can use the web interface without installing Linux, Vivado or IIO drivers on your PC.

## 2A. Copy the contents of the ZIP to FAT32

1. Insert the blank card. In File Explorer, check its drive letter and capacity. Right-click it and select **Properties**. This method requires **FAT32**.
2. To check the partition style, press **Win + R** and run `diskmgmt.msc`. Identify the card by capacity, right-click the disk label on the left of the lower pane, and check **Properties → Volumes**. It should say MBR. If you see a different layout or cannot confirm this, choose method 2B on a blank card.
3. Right-click **-SD.zip**, select **Extract All**, open the extracted folder and copy **the contents** to the card.
4. Open the card in Explorer. You should see all six files immediately. Your drive letter may differ from F.

```text
F:\
├── boot.bin
├── IP.txt
├── system.dtb
├── devicetree.dtb
├── uEnv.txt
├── uImage
└── uramdisk.image.gz
```

Keep **both** DTB files. Preserve all filenames and leave `uramdisk.image.gz` compressed. The board creates the `data` folder automatically. Safely eject the card and continue to step 3.

The ZIP contains six boot files and one optional IP.txt file. The SD checker verifies only the six boot files.

## 2B. Write a complete image to a blank card

**Writing the image erases every partition and file on the selected drive.** Disconnect any unnecessary external drives, save your old card, and check the target model and capacity. The card must hold at least **3,938,451,456 bytes**.

1. Extract **-4GB-ext4.img.gz** on your PC, for example with 7-Zip. Allow about 4 GB of free space for the resulting `.img`.
2. Open an image writer such as [balenaEtcher](https://github.com/balena-io/etcher). Use **Flash from file** and choose the extracted image. Click **Select target** and select the empty microSD. Verify its capacity again before clicking **Flash**.
3. Wait for writing and verification to complete. If Windows offers to format a partition, **cancel**. This is the Linux ext4 data volume.
4. Eject the card safely. The boot files are already in the image. Skip method 2A.

During normal operation the board mounts the FAT32 boot volume read-only. The journaled ext4 volume holds 3500 MiB of data. Extra space on a larger card remains unallocated. Journaling helps the file system recover from unexpected power loss. Recent audio can still be lost.

## 3. Connect the receiver and PC

1. Disconnect power, insert the card, select SD boot, and connect your antenna to **RX1**.
2. Connect Ethernet to a trusted LAN with a router and power up. A new card requests an IP address using DHCP and the hostname **fmscope**. Leave the PC's network settings unchanged.
3. Open **[http://fmscope.local/](http://fmscope.local/)**. If the name does not resolve, find `fmscope` in your router's DHCP client list and enter `http://` followed by its IP address. The short name [http://fmscope/](http://fmscope/) depends on the router's DNS. Windows Network may also list the receiver as LibreFMscope.

**Set an IP on the card.** Open `IP.txt` on the FAT32 partition in Notepad. If it is missing, create it next to `boot.bin`. Enable file extensions to avoid `IP.txt.txt`. Replace the contents with one line. For a 192.168.1.x network, for example, pick an unused address and save as UTF-8.

```text
192.168.1.126
```

On the next boot, open `http://192.168.1.126/`. Without a prefix the default mask is **255.255.255.0** (`/24`). To use a different mask, include the prefix, for example `192.168.1.126/23`. Enter `DHCP` to request an address from your router.

The file takes precedence at every boot. You can still change the hostname in the browser. Clear or delete the file and restart to restore the saved web address. Blank lines and comments starting with `#` are ignored. Invalid input falls back to saved settings. Both card layouts support this feature with full system build 145 or later.

**If the browser cannot find the name.** Getting an IP lease and resolving a name are separate steps. The .local name requires an mDNS client on the same network segment. On PCs with the Bonjour utility, open a terminal and run `dns-sd.exe -Q fmscope.local. A`. Read the IP in the Rdata column and press Ctrl+C to stop the command. Open the IP in a browser with the `http://` prefix. Substitute your device name for `fmscope` if you renamed it. If the utility is missing, use the router's DHCP table or a direct cable.

**Change the name or address.** Open **System → Local network** to see the current name, IPv4 address and MAC. Enter a name such as `studio-7`, without a suffix. Keep DHCP or choose **Static** and enter a free IP address and prefix length (24 for a 255.255.255.0 mask). Press **Save network settings**. Note the new address. Finish recording, measurement and station scans, then press **Apply and restart receiver**. After boot, use `http://studio-7.local/` or the new IP. If using several receivers, give each a different name one at a time.

**Upgrading an existing card.** Install the full **.fms** package in System. The receiver keeps **10.0.9.126** and the existing MAC until you change the settings. You can now select DHCP. The .fmu package only replaces the application. If you installed it first, you can follow it with the matching .fms through System to enable network settings.

**Direct cable without a router.** If the DHCP request gets no response, a new installation uses **10.0.9.126** with mask **255.255.255.0** (`/24`) and keeps trying. If you later connect a router, check the address it assigns. A manually selected static address stays in effect on a direct cable.

For a direct link, press **Win + R**, run `ncpa.cpl` and open **Properties** for the connected Ethernet adapter. Save its original settings. Open **Internet Protocol Version 4 (TCP/IPv4) → Properties** and set a manual address. The example below is for a dedicated cable. [Microsoft's networking guide](https://support.microsoft.com/en-gb/windows/experience/connectivity-networking/essential-network-settings-and-tasks-in-windows) also describes the Windows Settings interface.

| PC setting | Value |
|---|---|
| IPv4 | 10.0.9.10 |
| Subnet mask | 255.255.255.0 |
| Gateway and DNS | Leave empty on this direct link |

With the PC connected directly, power up the board. Allow it to boot and enter **[http://10.0.9.126/](http://10.0.9.126/)** in your browser's address bar. Use HTTP. Windows Network may also list the receiver as LibreFMscope.

**Keep the receiver on a trusted LAN.** There is no password on the web interface. Any client with access can retune, enable streams and delete recordings. The debug SSH login is publicly known (`root` / `libre`). Keep ports 80 and 22 off the Internet. Fresh cards derive a MAC from the card ID. Connect legacy cards separately if they share the original MAC.

**Change the factory password.** Use a direct cable. In a Windows terminal with the OpenSSH client installed, enter `ssh root@10.0.9.126`. Once connected, enter the factory password and run `fm-passwd`. Type the new password twice. Characters are hidden while you type. Wait for `Saved on SD` and finish with `exit`. The SSH password leaves web access unchanged.

**If you do not need SSH**, create an empty file named `/sd/data/ssh/disabled` on the board. When preparing a card externally the path is `data/ssh/disabled` from the root of a single FAT32 partition, or `ssh/disabled` from the root of the second ext4 partition. Create missing directories. Use no file extension. This takes effect on the next boot.

## 4. Check reception

![Receiver, spectrum and waterfall at 104.40 MHz](../images/live-en.png)

1. Look for **LIVE**, a frame rate and a moving spectrum. The screenshot shows reception at 104.40 MHz in Strezhevoy. Local station frequencies will vary.
2. Choose **EN**. Click a strong peak, a waterfall trace or a station button below it. To enter a frequency directly, use **Tune**.
3. Under **Monitor**, set the volume low, then press **Listen**. If the tab reloads, press Listen again. The browser remembers its volume.
4. Start with slow AGC. If the ADC clipping warning appears, switch to manual gain and reduce it. This changes all three receivers. The search threshold controls which peaks appear as station buttons.
5. For a first check open **PDF report**, select a one-minute measurement and start it. The result appears in history. A weak signal can affect the score.

Hover over the deviation card to see the sample count and threshold. The waterfall switch is below the station frequencies. Use 0.5× for 120 s, 1× for 60 s or 2× for 30 s. Gray rows indicate missing data.

**Optional reference check.** Normal reception works without a reference. Connect a compatible source to **10 MHz**. After about one second, **the LED above the 10 MHz connector (D10)** should light and **System → Frequency reference → Calibration and diagnostics** should show “D10 · detected”. D10 goes out within 1.25 seconds of losing the input. PPS alone leaves D10 off. This indicates reference presence. Check the DAC code and mode. Blank EEPROM starts at 2048.

**Auto · 10 MHz** measures this board's oscillator response. The controller waits for 12 consistent one-second gates. Allow extra time for the source to warm up. Wait for **Stable** and check the EEPROM row. Three consecutive four-second averages within ±0.08 ppm qualify the setting for storage on the board. Loss of reference holds the last DAC code. For manual trim, select 0-4095 and click **Apply manually**. Saving takes place after 1.3 seconds without changes. This affects all three receivers. Allow calibration to finish before starting a measurement.

After 10-120 seconds of stable input the carrier display shows the corrected estimate first, followed by the raw offset. Without a reference only the raw reading is available. Install the full **.fms** and reload your tab when upgrading.

If the D10 label is missing, check that you installed the full **.fms** package with the new FPGA image. You can install the matching .fms after an application-only .fmu.

The header shows local time, carrier offset Δf and a green 10 MHz LOCK indicator. The offset uses up to 120 seconds on one frequency. Green confirms frequency stability. MPX Persistence shows the live trace over fading earlier spectra.

Click the clock to configure NTP. The default is [time.cloudflare.com](https://developers.cloudflare.com/time-services/ntp/). On an isolated LAN enter a local server IP. The analyzer checks the time every 30 minutes. If NTP is unavailable at startup the first browser supplies the time. Display times use the browser's time zone.

Assign a different unused channel to each network output. RX1 sends stereo. A and B use the matching archive tuners and duplicate mono into L/R. Streaming and SD recording are independent. All outputs are off on a fresh card.

## 5. Record or stream audio

**On-air archive.** Enter the frequency for A or B and press **Record**. You can close the tab. One hour of mono MP3 takes about 36 MB per channel. A folder identifies the UTC start time, channel, frequency and session. The interface uses PC local time. If the clock is unavailable the folder starts with `no-clock`. Each new part begins after an hour of programme audio. Expand **SD recordings** to download a part or confirm deletion. Deletion is permanent. The open part remains protected. Stop recording and wait for completion before disconnecting power.

**Livewire / AES67.** Expand the network output under Receiver. Select RX1, A or B. For A and B, set the frequency while recording is stopped. Assign an unused channel from 1 to 32767 and a name. Choose 5 ms for Livewire Standard or 1 ms for RTP with SAP. Livewire names may use up to 15 UTF-8 bytes. Tick **Transmit** and press **Apply**. Channel 9126 maps to `239.192.35.166:5004`. Check availability on your own network before using this example. Transmission starts disabled on a fresh card. The active stream offers an SDP download. The senders use local clocks without PTP. The sender buffers about 96 ms of audio after startup or retuning. The 1 ms and 5 ms values refer to the audio carried by each packet. Browser volume is independent. A station scan affects only RX1.

## 6. Update or recover

Download important MP3 files and reports, finish measurements, stop scanning and close both recorders. Go to **System → Update from your computer**. Select a newer signed package. After an application-only upgrade, you can also install the matching .fms. Keep the tab open and power connected. After the receiver returns, check the build number, tuning and archive, then restart any recordings you want to continue. Network updates preserve the card layout.

| Symptom | What to check |
|---|---|
| Cannot open the page | Ethernet link, SD boot, PC address, address conflicts and **http://**. Try a direct cable. |
| Board does not boot | Check board revision, card layout, filenames and download integrity. Use your spare card for recovery. |
| Few stations | Antenna on RX1, gain, overload and search threshold. Strong signals can affect the entire input. |
| No sound | Press **Listen**. Check tab volume and the system output device. |
| Recording unavailable | Check that the SD card is writable. Starting needs at least 128 MiB free. Recording stops below 96 MiB. |
| Low FPS | Compare board, input and display rates under **System → Refresh rate**. Try FFT 2048 and switch off the waterfall. |
| Source name is visible but audio is silent | Check the multicast group, port, packet time, multicast forwarding and the receiver's PTP requirements. |

Restore the adapter's previous IPv4 settings before returning it to another network.
