// All DSP logic after the asynchronous FIFO runs at 100 MHz.
// Five stages, R=40, differential delay 1. Modulo arithmetic is intentional.
// 30.72 MS/s complex input -> 768 kS/s. Enable pulses advance integrators,
// the comb pipeline advances once per decimated pair.
module cic40 (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME clk, ASSOCIATED_RESET reset" *)
    input clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input reset,
    input en,
    input signed [28:0] din,
    output signed [17:0] dout,
    output valid
);
    reg signed [55:0] integ[0:4], comb[0:4], prev[0:4];
    reg [5:0] count;
    reg [5:0] v;
    integer j;
    always @(posedge clk) begin
        v <= {v[4:0], en && count == 39};
        if (en) begin
            count <= count == 39 ? 0 : count + 1'b1;
            integ[0] <= integ[0] + {{27{din[28]}}, din};
            for (j = 1; j < 5; j = j + 1) integ[j] <= integ[j] + integ[j-1];
        end
        if (v[0]) begin
            comb[0] <= integ[4] - prev[0];
            prev[0] <= integ[4];
        end
        for (j = 1; j < 5; j = j + 1)
        if (v[j]) begin
            comb[j] <= comb[j-1] - prev[j];
            prev[j] <= comb[j-1];
        end
        if (reset) begin
            count <= 0;
            v <= 0;
            for (j = 0; j < 5; j = j + 1) begin
                integ[j] <= 0;
                prev[j]  <= 0;
                comb[j]  <= 0;
            end
        end
    end
    assign valid = v[5];
    // Drop mixer and CIC gain bits. Host scaling lives in sw/radio.go.
    assign dout  = comb[4][53:36];
endmodule

// Circular delay line, one DSP MAC. The longest filter finishes in 325 clocks.
// en always pushes a sample. kick only schedules a convolution when en=1.
// Coefficients are signed integers scaled by 2^18. Bias by half a unit
// before truncation. dout is stable one cycle AFTER the valid pulse.
module serial_fir #(
    parameter N = 111,
    parameter FILE = "channel.mem"
) (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME clk, ASSOCIATED_RESET reset" *)
    input clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input reset,
    input en,
    input kick,
    input signed [17:0] din,
    output reg signed [17:0] dout,
    output reg valid
);
    reg signed [17:0] coeff[0:N-1], hist[0:511], tap, x;
    initial $readmemh(FILE, coeff);
    reg [8:0] ptr, rd, k;
    reg run;
    reg [1:0] pipe, done;
    reg signed [35:0] product;
    reg signed [44:0] acc;
    always @(posedge clk) begin
        if (en) begin
            hist[ptr] <= din;
            ptr <= ptr + 1'b1;
        end
        if (en && kick) begin
            run <= 1;
            k   <= 0;
            rd  <= ptr;
            acc <= 45'd131072;
        end
        if (run) begin
            tap <= coeff[k[$clog2(N)-1:0]];
            x   <= hist[rd];
            rd  <= rd - 1'b1;
            k   <= k + 1'b1;
            if (k == N - 1) run <= 0;
        end
        product <= tap * x;
        pipe <= {pipe[0], run};
        done <= {done[0], run && k == N - 1};
        if (pipe[1]) acc <= acc + {{9{product[35]}}, product};
        valid <= done[1];
        if (valid) dout <= acc[35:18];
        if (reset) begin
            ptr   <= 0;
            run   <= 0;
            pipe  <= 0;
            done  <= 0;
            valid <= 0;
            dout  <= 0;
        end
    end
endmodule

// Vectoring CORDIC, 2^22 counts per turn. Signed wrap is the FM discriminator.
module arg_fm (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME clk, ASSOCIATED_RESET reset" *)
    input clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input reset,
    input en,
    input signed [17:0] i,
    input signed [17:0] q,
    output reg [21:0] phase,
    output reg signed [15:0] mpx,
    output reg valid
);
    reg [21:0] atan[0:18], z;
    initial $readmemh("phase.mem", atan);
    reg signed [24:0] x, y;
    wire signed [24:0] ix = {i[17], i, 6'b0}, qx = {q[17], q, 6'b0};
    reg [4:0] k;
    reg run, finish;
    wire [21:0] delta = z - phase + 22'd32;
    always @(posedge clk) begin
        finish <= run && k == 18;
        valid  <= finish;
        if (en) begin
            k   <= 0;
            run <= 1;
            x   <= i[17] ? -ix : ix;
            y   <= i[17] ? -qx : qx;
            z   <= {i[17], 21'd0};
        end else if (run) begin
            k <= k + 1'b1;
            if (k == 18) run <= 0;
            if (y[24]) begin
                x <= x - (y >>> k);
                y <= y + (x >>> k);
                z <= z - atan[k];
            end else begin
                x <= x + (y >>> k);
                y <= y - (x >>> k);
                z <= z + atan[k];
            end
        end
        if (finish) begin
            phase <= z;
            mpx   <= delta[21:6];
        end
        if (reset) begin
            phase <= 0;
            run <= 0;
            finish <= 0;
            valid <= 0;
        end
    end
endmodule

// Signed 32-bit phase step in turns per input sample. lo.mem stores
// {cos, -sin} in Q1.15. rf_valid taps off before channel selection for
// the spectrum and diagnostic demodulator. filtered marks 256 kS/s I/Q.
module tuner (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME clk, ASSOCIATED_RESET reset" *)
    input clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input reset,
    input en,
    input signed [11:0] ai,
    input signed [11:0] aq,
    input [31:0] step,
    output signed [15:0] mpx,
    output valid,
    output rf_valid,
    output signed [17:0] ri,
    output signed [17:0] rq,
    output signed [17:0] fi,
    output signed [17:0] fq,
    output filtered
);
    reg [31:0] osc[0:4095], lo;
    initial $readmemh("lo.mem", osc);
    reg [31:0] phase;
    reg signed [11:0] i, q;
    reg signed [27:0] ic, qs, isn, qc;
    reg signed [28:0] mi, mq;
    reg [2:0] v;
    reg [1:0] div;
    always @(posedge clk) begin
        v <= {v[1:0], en};
        if (en) phase <= phase + step;
        lo  <= osc[phase[31:20]];
        i   <= ai;
        q   <= aq;
        ic  <= i * $signed(lo[31:16]);
        qs  <= q * $signed(lo[15:0]);
        isn <= i * $signed(lo[15:0]);
        qc  <= q * $signed(lo[31:16]);
        mi  <= ic - qs;
        mq  <= isn + qc;
        if (rf_valid) div <= div == 2 ? 0 : div + 1'b1;
        if (reset) begin
            v <= 0;
            phase <= 0;
            div <= 0;
        end
    end
    cic40 ci (
        clk,
        reset,
        v[2],
        mi,
        ri,
        rf_valid
    );
    cic40 cq (
        clk,
        reset,
        v[2],
        mq,
        rq,
    );
    wire ready;
    serial_fir lpi (
        clk,
        reset,
        rf_valid,
        div == 2,
        ri,
        fi,
        ready
    );
    serial_fir lpq (
        clk,
        reset,
        rf_valid,
        div == 2,
        rq,
        fq,
    );
    reg delayed;
    always @(posedge clk) delayed <= ready;
    assign filtered = delayed;
    arg_fm discriminator (
        clk,
        reset,
        delayed,
        fi,
        fq
        ,,
        mpx,
        valid
    );
endmodule

