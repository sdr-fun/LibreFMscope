# Inside LibreFMscope

[Overview](../README.md) · [Инструкция](start.ru.md) · [Rebuild the software or FPGA](build.md)

## Why tuning leaves the panorama running

The AD9361 delivers complex samples at 30.72 MS/s with the LO fixed at 97.75 MHz. A 4096-point FFT uses 7.5 kHz bins. The web panel draws 2,735 bins across the broadcast band. Three independent digital tuners share the same RF gain.

```text
RX1 · AD9361 ──► FPGA · 30.72 MS/s IQ
                  ├─ 4096-point FFT ───────────► full-band spectrum / waterfall
                  ├─ main DDC ── 768 kS/s IQ ─► channel FFT / filter comparison
                  │                └─ FM ─────► MPX at 256 kS/s
                  │                              ├─ pilot / RDS / histogram
                  │                              ├─ 2048-point FFT
                  │                              └─ stereo L/R at 64 kHz
                  ├─ archive A ────────────────► mono PCM at 32 kHz
                  └─ archive B ────────────────► mono PCM at 32 kHz

K17 · 10 MHz ───► Reference_PPS ───► ref_ok ───► J20 · D10 / PL_LED0
K18 · PPS    ───► separate PPS gate

ARM · Linux        measurements / stereo / RDS / MP3 / PDF / HTTP / network audio
Browser            display / optional MPX FFT 8192 / playback / settings
```

**FPGA.** Open the `FM_DSP` hierarchy in the Vivado design. The channel comparison block measures the main signal through a second filter. It shares the main tuning. Source entry points include `rtl/receiver.v`, `rtl/archive_pair.v`, `rtl/multiplex.v`, `rtl/spectra.v` and `rtl/scope.v`. The current ring uses all sixteen upper half-word slots for stereo, A/B, pilot and RDS. Adding receivers requires a transport change.

**Linux.** The app reads FPGA results through memory-mapped registers. A RAM root keeps the operating system off the writable data path. The default card uses FAT32. The optional card image separates the read-only boot volume from ext4 data. The embedded web interface works without Internet access.

**Browser.** Each spectrum trace has its own live, peak or average mode. The waterfall uses raw panorama power, so selecting peak hold leaves its timeline unchanged. The horizontal axis follows the 87.5-108 MHz scale above. The dashed seam separates the detailed rows from the 10:1 compressed history. The waterfall remembers its speed (0.5x, 1x or 2x) and on/off setting locally. Retuning, changing gain and switching speeds preserve the timeline. Missing frames can leave gaps.

**Deviation and MPX.** The top card shows the fraction of time outside ±75 kHz over the most recent 1-60 complete seconds. The program checks 256,000 DC-corrected MPX samples per second. A single excursion can include many samples. For example, 256 samples outside the limits correspond to 1 ms. The warning above 0.001% over a full minute is an analyzer setting. The report covers its entire measurement period. See [ITU-R SM.1268-5](https://www.itu.int/rec/R-REC-SM.1268-5-201908-I/en) for the monitoring method and [ITU-R BS.450-4](https://www.itu.int/rec/R-REC-BS.450-4-201910-I/en) for pilot-tone stereo.

## External reference indicator

The [reference monitor](../rtl/reference_monitor.v) samples K17 through three synchronizer stages in the 100 MHz clock domain. The first rising edge starts a window. The next 10,000,000 rising edges must arrive in 0.99 to 1.01 s. The registered result drives both AXI status bit 0 at offset `0x3c` and active-high D10 on J20. A failed gate, a reset or a timeout 1.25 s from the window boundary clears the indicator. PPS and the trim DAC operate independently.

Reading offset `0x4c` on the extended register bank returns `0x4C454431` (LED1) on this FPGA. Writes still use the existing DAC command format. On a matching image, `measurements.instrument.led_10mhz` in `/api/status` reports the drive signal. The field is absent with older FPGA images. The ppm estimate also requires a plausible RX sample count. D10 does not certify reference accuracy, phase lock or physical light output.

The beta.11 build uses 22,788 LUTs, 21,766 flip-flops, 71.5 block RAM tiles and 65 DSP slices. After physical optimization, Vivado 2021.1 reported +0.047 ns setup slack, +0.011 ns hold slack and zero routing errors. The routed D10 path has 7.174 ns of slack against a 15 ns limit. These margins cover the constrained paths. The design still has external I/O delay and clock domain crossing warnings. The [full-length simulation](../tests/reference_led.cpp) exercises the gate and timeout. Check D10 with a reference source on your own board.

## Oscillator trim and LD v1

The [controller](../sw/oscillator.go) sends `0xDAC01000 | code` to offset 0x4c after checking both FPGA IDs. SPI applies the two-bit shift. The four-window error in ppm is (total RX samples - 122880000) / 122.88. Skip the first gate after a change. After startup or loss of reference the controller requires 12 consecutive quiet gates. The peak-to-peak spread must not exceed four samples and the three four-second sums must agree within six counts. A bounded 32-code probe measures local sensitivity. Subsequent steps are limited to 96 codes. Invalid or stale gates hold the code. Calibration pauses during a station survey or scan.

The [Linux bridge](../linux/ld/fm_ld.c) uses only AXI IIC at 0x41600000 and U32 at 0x50. Two 8-byte pages at 0xF0 and 0xF8 store [LD v1](../linux/ld/libre_dac.h). Load before capture, compare the snapshot before writing, then verify both pages. Unknown data, ambiguous records or an I/O failure block writes. Manual changes wait 1.3 s. Auto requires three four-second averages within ±0.08 ppm. Repeated automatic writes are at least 15 minutes apart. GET /api/clock shows the last command, status and storage state.

## Time and frequency

The signed discriminator mean and the matched 10 MHz gate history cover up to 120 seconds. MPX power keeps its 60 s window. D10 indicates reference presence. Green LOCK requires three four-second checks within ±0.08 ppm in automatic mode. The check does not measure phase.

The SNTP client updates the application clock for the header, report timestamps, archive names and RTCP. It leaves Linux monotonic scheduling, RTP pacing and the DAC loop independent. A static gateway, if specified, is used only for temporary host routes to the resolver and time server.

## Network sender

The TX protocol and source-name announcements are adapted from the Antminer S9 Digiton E1 project. RX1 delivers 64 kHz S16 stereo with 50 µs de-emphasis. A three-phase FIR converts it to 48 kHz. L24 preserves interpolation precision. It cannot recover bits absent from the source.

Each A/B mono tap runs at 32 kHz. A half-sample FIR interpolates to 64 kHz and feeds identical left and right channels to a separate sender. Each output has its own SDP, buffers, counters and packet clock. A shared Livewire advertisement lists the active Standard sources. The archive encoder can stop without stopping its network sender.

| Setting | Livewire Standard | 1 ms RTP |
|---|---|---|
| Stereo sample frames per packet | 240 | 48 |
| Audio bytes per packet | 1,440 | 288 |
| Source name | Livewire ADVT and SAP | SAP |
| Maximum UTF-8 bytes | 15 | 96 |
| Transport | L24 / 48000 / 2 · PT 96 | L24 / 48000 / 2 · PT 96 |
| Clock | Local, free running | Local, free running |

A channel number maps to 239.192.H.L, using its high and low bytes. RTP uses UDP 5004. RTCP uses 5005. Livewire names go to 239.192.255.3 on UDP 4001. SAP uses UDP 9875. The SDP declares local timing. No PTP grandmaster or follower, Livewire routing service or clock election runs here. Test with your intended sink before relying on this output.

### Diagnosing audio dropouts

Linux starts a separate process to send a stereo packet at each monotonic deadline. The sender adjusts the interval slightly as the input clock drifts. After a retune the sender discards old PCM and fills its buffer before unmuting. A live packet count alone cannot show whether the receiver has audio.

| Panel item | Meaning |
|---|---|
| PCM buffer | Queued audio in ms, usually around 90-96 ms. Waiting means the sender is transmitting silence until the queue refills. |
| Late packets | Total sends scheduled over one packet period late. Hover for the recent 99th percentile and the worst timing delay in µs. A late counter increment alone does not establish a lost packet. |
| PCM / RTP | Input queue losses, underflows and overflows on the left. Timing resets after a long scheduling pause on the right. A separate line details underflows, overflows and queue drops if input issues occur. |
| Announcements | Outgoing Livewire and SAP messages. Verify reception at the destination separately. |
| Network errors | Failures reported by the sender. A zero cannot confirm delivery of multicast on the LAN. |

The sender buffers about 96 ms before unmuting on a new frequency. The 1 ms and 5 ms choices refer to packet time. End-to-end latency also includes receiver buffering. Start with the 5 ms profile and a receiver with a jitter buffer. Try the 1 ms profile only if your receiver supports the stated timing and payload. The smaller packets are more sensitive to scheduler delays. The clock correction follows the ADC locally and cannot synchronise different units.

## Interpreting readings

- Receiver offset includes the reference error and propagation effects. A positive offset is above the tuned frequency. External 10 MHz and PPS monitoring is experimental. Auto mode trims the oscillator in frequency only. PPS is monitored independently.
- Compare a clean analogue source with the antenna feed before attributing pilot harmonics to a transmitter. A 57 kHz component can include RDS. Hybrid digital sidebands can affect the filter comparison.
- A raised noise floor at the band edges can originate in the receiver. [Analog Devices describes ADC noise shaping and decimation](https://ez.analog.com/rf/wide-band-rf-transceivers/design-support/f/q-a/79996/improve-snr-for-ad9361-receiver). To distinguish local RF from the instrument, repeat the measurement with the same manual gain and a 50 Ω termination on RX1. The software does not flatten the trace.
- A channel mask shown against a received signal is a reference. The displayed score, offsets and PDF are for comparison and monitoring. They do not establish regulatory compliance.

## Reproducing a test

In the source bundle, `sw/` is a Go module. A Windows desktop preview can be started from that directory with `go run . -demo -listen 127.0.0.1:8080`. Open [the local demo](http://127.0.0.1:8080/). The demo does not transmit network audio. Run `go test .` from the same directory. Equipment-dependent tests require separate fixtures.

The hardware target is LibreSDR Rev.5. The project was built with Vivado 2021.1. `build/create.tcl` creates the design and `build/image.py` prepares the boot files. Inspect tool paths and third-party prerequisites before building on a different PC. A release-signing private key is deliberately absent. An independent build uses a separate trust root and must first be provisioned by SD.

## Ethernet

The signed boot image reads `/sd/data/network.json` before starting the application. New cards use DHCP with a per-card locally administered MAC. Previous installations keep their static IPv4 and MAC. BusyBox udhcpc requests the selected hostname and runs `linux/dhcp-event` when a lease changes. Without a lease, the receiver uses 10.0.9.126/24 (subnet mask 255.255.255.0) and continues to request one.

The receiver answers IPv4 mDNS queries for its name under .local. The router decides whether the short name is registered in local DNS. UPnP discovery uses the active interface prefix. Livewire and SAP follow address changes. Saving a profile stages it for the next boot. A requested reboot is blocked during recording, measurement, scanning and installation.
