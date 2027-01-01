# Building LibreFMscope

[Overview](../README.md) · [First boot](start.en.md) · [Signal path](architecture.md)

Use the prebuilt **SD.zip** or the full image for normal operation. This page is for developers changing software or RTL. The commands below target the project root on a Windows build machine.

## Run the receiver interface locally

Install Go 1.23 or later. Open PowerShell in a working copy and run the following.

```powershell
Push-Location sw
go test .
go run . -demo -listen 127.0.0.1:8080
```

Open [the demo](http://127.0.0.1:8080/). It generates test signals and leaves network audio disabled. Local settings and reports are written under `sw/data/`. Stop with Ctrl+C, then run `Pop-Location`.

The repo carries application and FPGA sources, FIR tables, web assets and vendored Go dependencies. An SD rebuild also needs the **-source-and-build.zip** from the matching Release. That bundle adds prebuilt board inputs, including the Linux kernel, bootloader, ARM utilities and six boot files. It does not contain a full build tree for each third-party component. See [component notes](../THIRD_PARTY.md).

## Change Go, the web interface or Linux startup

Use a fresh extraction of **-source-and-build.zip**, a normal Python 3.11 installation and Go on PATH.

```powershell
python -B build/image.py go ram check
```

This cross-compiles the Go program for ARMv7, rebuilds the RAM filesystem and checks the boot headers, kernel and filesystem CRCs, device tree and network startup files. The result is in `sd/`. The manifest is `reports/sd.sha256`. Test with a separate empty MBR/FAT32 card. A previously signed app on a used card can take precedence over a local build.

## Change the FPGA

The original build used Vivado and Bootgen 2021.1. Use the actual installed paths for the tool variables if the defaults differ. The defaults and `PL_BUILD` are in `build/image.py`. The two commands below can be run separately.

```powershell
python -B build/image.py fpga
python -B build/image.py boot check
```

The first command recreates the project, runs synthesis, implementation and bitstream generation. The second packages the new bitstream with the matching FSBL and U-Boot in `sd/boot.bin`. Read timing and resource reports before putting a new design on a board. If you also changed `board/system.dts`, run `python -B build/image.py dtb check` using the matching device tree compiler. Set `DTC` if needed.

Open `work/beta2/vivado/FMscope.xpr` and the system block design to inspect the data path. The Tcl sources are authoritative. Rebuilding recreates the Vivado project. Preserve edits in the source files.

## Releases and testing

The public key in `sw/update.pub` verifies updates from this project. The maintainer's signing credentials are external to both archives. Developers managing a fork should provision a separate update key in their own SD build before testing signed upgrades. The local demo and a normal SD rebuild need no signing key.

Set `$env:FMSCOPE_HOST` to the receiver IP or its current name for `build/push.py`, `tests/onboard.py` and `tests/pilot_live.py`. The default is `fmscope.local`.

Hardware tests in `tests/` have different prerequisites. Review their descriptions and target addresses before running them. Some change the active receiver settings. The demo UI tests use a local preview executable, Playwright and Microsoft Edge. To create the preview from the repository root in PowerShell, run the following.

```powershell
New-Item -ItemType Directory -Force -Path work
Push-Location sw
go build -o ../work/preview.exe .
Pop-Location
python -B tests/beta5_ui.py
python -B tests/aoip_ui.py
python -B tests/network_ui.py
python -B tests/waterfall_ui.py
python -B tests/text_style.py
```

The browser tests use disposable local data. The style test checks text in both languages. The simulated audio-output form never sends audio to the LAN. QEMU checks only the emulated boot and ARM software paths. Verify RF and FPGA operation on the target hardware.
