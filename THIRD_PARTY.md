# Components and acknowledgements

Denis Koryakin (Денис Корякин) and OpenAI GPT collaborated on the application and FPGA design. The network sender adapts the transmit and discovery code from the Antminer S9 Digiton E1 project, including `aes67_gateway.c`, `sap_session.py` and `livewire_discovery.py`. The latter credits [read_lw_sources](https://github.com/nick-prater/read_lw_sources) for the Livewire metadata format.

This project builds on work by other authors. Preserve the original notices when preparing a distribution.

| Component | Location or role |
|---|---|
| Analog Devices HDL and board support | `board/library/`, source headers and `board/LICENSE*` |
| Xilinx Zynq platform, build tools and generated IP | Vivado design, boot chain and generated outputs |
| Linux, FSBL and U-Boot | Kernel and SD boot components |
| BusyBox, Dropbear and FFmpeg with MP3 encoding | RAM filesystem and `board/stock/` |
| Go x/net DNS message parser | `sw/vendor/golang.org/x/net/dns/dnsmessage` and the accompanying BSD license |
| Go PDF library and fonts | `sw/vendor/`, `sw/fonts/` and their notices |
| Livewire and AES67 | Names describe intended network interoperability. No vendor approval or certification is claimed. |

See the individual component notices. Licensing and redistribution of build tools, firmware and generated files require a separate release review.
