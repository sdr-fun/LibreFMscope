// LibreSDR Rev.5, bank 35. External inputs are sampled as asynchronous
// data at 100 MHz. Neither pin is used as a fabric clock or a clock mux.
// Compare RX sample counts over 10,000,000 rising edges and/or one PPS.
// The sample stream after the FIFO introduces a small boundary jitter.
module reference_monitor #(
    parameter REF_EDGES = 10000000,
    parameter SECOND = 100000000
) (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME clk, ASSOCIATED_RESET reset" *)
    input wire clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input wire reset,
    input wire sample_valid,
    input wire ref_in,
    input wire pps_in,
    output wire led_10mhz,
    input wire dac_write,
    input wire [11:0] dac_code,
    output wire dac_cs_n,
    output wire dac_sclk,
    output wire dac_sdi,
    output reg [31:0] ref_samples,
    output reg [31:0] pps_samples,
    output reg [31:0] pps_stamp,
    output wire [31:0] status
);
    (* ASYNC_REG="TRUE", SHREG_EXTRACT="NO" *) reg [2:0] ref_sync, pps_sync;
    reg ref_d, pps_d;
    always @(posedge clk) begin
        ref_sync <= {ref_sync[1:0], ref_in};
        pps_sync <= {pps_sync[1:0], pps_in};
        ref_d <= ref_sync[2];
        pps_d <= pps_sync[2];
    end
    wire tick10 = ref_sync[2] && !ref_d;
    wire tick_pps = pps_sync[2] && !pps_d;
    reg [31:0] samples, ref_last;
    reg [27:0] ref_age, pps_age;
    reg [23:0] edges;
    reg [7:0] ref_seq, pps_seq;
    reg ref_ok, pps_ok, ref_started, pps_started;
    localparam TIMEOUT = SECOND + SECOND / 4;
    localparam EARLY = SECOND - SECOND / 100;
    localparam LATE = SECOND + SECOND / 100;
    always @(posedge clk) begin
        if (sample_valid) samples <= samples + 1'b1;
        if (ref_age < TIMEOUT) ref_age <= ref_age + 1'b1;
        if (pps_age < TIMEOUT) pps_age <= pps_age + 1'b1;
        if (ref_age == TIMEOUT) begin
            ref_ok <= 0;
            ref_started <= 0;
        end
        if (pps_age == TIMEOUT) begin
            pps_ok <= 0;
            pps_started <= 0;
        end
        if (tick10) begin
            if (!ref_started || edges == REF_EDGES - 1) begin
                ref_samples <= samples - ref_last;
                ref_last <= samples;
                ref_ok <= ref_started && ref_age >= EARLY && ref_age <= LATE;
                ref_seq <= ref_seq + 1'b1;
                edges <= 0;
                ref_age <= 0;
                ref_started <= 1;
            end else edges <= edges + 1'b1;
        end
        if (tick_pps) begin
            pps_samples <= samples - pps_stamp;
            pps_stamp <= samples;
            pps_ok <= pps_started && pps_age >= EARLY && pps_age <= LATE;
            pps_seq <= pps_seq + 1'b1;
            pps_age <= 0;
            pps_started <= 1;
        end
        if (reset) begin
            samples <= 0;
            edges <= 0;
            ref_last <= 0;
            pps_stamp <= 0;
            ref_age <= 0;
            pps_age <= 0;
            ref_seq <= 0;
            pps_seq <= 0;
            ref_started <= 0;
            pps_started <= 0;
            ref_ok <= 0;
            pps_ok <= 0;
            ref_samples <= 0;
            pps_samples <= 0;
        end
    end
    wire busy;
    reg [11:0] last_code;
    reg written;
    initial begin
        written   = 0;
        last_code = 0;
    end
    always @(posedge clk)
        if (dac_write && !busy) begin
            last_code <= dac_code;
            written   <= 1;
        end
    // Rev.5 D10 (PL_LED0) is active high. Use the same registered gate
    // validity as AXI status[0]. No PPS, DAC or CPU action is required.
    assign led_10mhz = ref_ok;
    assign status = {pps_seq, ref_seq, last_code, written, busy, pps_ok, ref_ok};
    clock_dac trim (
        .clk  (clk),
        .write(dac_write),
        .code (dac_code),
        .busy (busy),
        .cs_n (dac_cs_n),
        .sclk (dac_sclk),
        .sdi  (dac_sdi)
    );
endmodule

// DAC7311 frame: 00 (normal operation), 12 data bits, 00. A DAC5311
// takes the eight most significant data bits. No writes on boot or tune.
// At 100 MHz each half-period is 500 ns. DIN settles before falling edges.
module clock_dac (
    input wire clk,
    input wire write,
    input wire [11:0] code,
    output wire busy,
    output reg cs_n,
    output reg sclk,
    output wire sdi
);
    reg [15:0] shift;
    reg [ 5:0] divider;
    reg [ 4:0] remaining;
    initial begin
        cs_n = 1;
        sclk = 1;
        shift = 0;
        divider = 0;
        remaining = 0;
    end
    assign busy = !cs_n || divider != 0;
    assign sdi  = shift[15];
    always @(posedge clk) begin
        if (divider != 0) divider <= divider - 1'b1;
        else if (!cs_n) begin
            divider <= 49;
            if (remaining == 0) cs_n <= 1;
            else if (sclk) sclk <= 0;
            else begin
                sclk <= 1;
                remaining <= remaining - 1'b1;
                shift <= {shift[14:0], 1'b0};
            end
        end else if (write) begin
            divider <= 49;
            remaining <= 16;
            cs_n <= 0;
            shift <= {2'b00, code, 2'b00};
        end
    end
endmodule
