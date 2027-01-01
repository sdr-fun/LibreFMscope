// Verilator regression with the production 100 MHz clock and real gate length.
// Build from a work directory with tests/compile.py reference_monitor reference_led.cpp.
#include "Vreference_monitor.h"
#include <cstdio>
#include <cstdlib>

static Vreference_monitor d;
static void tick() {
    d.clk = 0;
    d.eval();
    d.clk = 1;
    d.eval();
    if (d.led_10mhz != (d.status & 1) || !d.dac_cs_n) std::abort();
}
static void expect(bool on, int cycle) {
    if (bool(d.led_10mhz) != on) {
        std::fprintf(stderr, "D10 at clock %d: expected %d, status %08x\n", cycle, on, d.status);
        std::exit(1);
    }
}
int main() {
    d.reset = 1;
    d.dac_write = 0;
    d.ref_in = d.pps_in = d.sample_valid = 0;
    for (int i = 0; i < 10; ++i) tick();
    d.reset = 0;
    // 3 synchronizer stages. The first rising edge starts a window,
    // the next 10,000,000 rising edges complete it.
    const int first = 3, valid = first + 100000000;
    const int expired = valid + 125000001;
    int frac = 0;
    for (int n = 0; n <= expired; ++n) {
        d.ref_in = n <= valid && n % 10 < 5;
        frac += 3072;
        d.sample_valid = frac >= 10000;
        if (d.sample_valid) frac -= 10000;
        tick();
        expect(n >= valid && n < expired, n);
        if (n == valid && d.ref_samples != 30720000) return 2;
    }
    std::printf("PASS D10 qualified after 10000000 periods, RX count %u, timeout 1.25 s\n", d.ref_samples);
}
double sc_time_stamp() { return 0; }
