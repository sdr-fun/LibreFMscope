// Pilot recovery and coherent 38 kHz L-R demodulation, synchronous RDS I/Q.
// One word per MPX sample. High halves use a repeating 16-slot schedule.
module multiplex (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME clk, ASSOCIATED_RESET reset" *)
    input clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input reset,
    input en,
    input signed [15:0] mpx,
    input signed [15:0] a,
    input signed [15:0] b,
    input [3:0] slot,
    output reg [15:0] extra
);
    reg [31:0] lut[0:4095], p, d, r;
    initial $readmemh("lo.mem", lut);
    reg [11:0] nco;
    reg signed [31:0] pi1, pq1, pi2, pq2;
    reg signed [31:0] pc, ps, ds, rc, rs;
    wire [21:0] angle;
    wire [11:0] doubled = {nco[10:0], 1'b0};
    wire [11:0] stereo_phase = doubled + angle[20:9];
    wire [11:0] rds_phase = doubled + nco;
    // 19 kHz is exactly 304/4096 cycles at 256 kHz.
    reg  [ 2:0] pipe;
    reg  [ 3:0] idx;
    reg signed [17:0] m, aa, bb;
    wire signed [17:0] pilot_i = pi2[31:14], pilot_q = pq2[31:14];
    reg [35:0] amp;
    always @(posedge clk) begin
        p <= lut[nco];
        d <= lut[stereo_phase];
        r <= lut[rds_phase];
        pipe <= {pipe[1:0], en};
        if (en) begin
            idx <= slot;
            nco <= nco + 12'd304;
            m   <= {{2{mpx[15]}}, mpx};
            aa  <= {{2{a[15]}}, a};
            bb  <= {{2{b[15]}}, b};
            pc  <= mpx * $signed(p[31:16]);
            ps  <= mpx * $signed(p[15:0]);
            ds  <= mpx * $signed(d[15:0]);
            rc  <= mpx * $signed(r[31:16]);
            rs  <= mpx * $signed(r[15:0]);
        end
        if (pipe[0]) begin
            pi1 <= pi1 + ((pc - pi1) >>> 8);
            pq1 <= pq1 + ((ps - pq1) >>> 8);
            pi2 <= pi2 + ((pi1 - pi2) >>> 8);
            pq2 <= pq2 + ((pq1 - pq2) >>> 8);
        end
        amp <= pilot_i * pilot_i + pilot_q * pilot_q;
        if (reset) begin
            nco  <= 0;
            pipe <= 0;
            pi1  <= 0;
            pq1  <= 0;
            pi2  <= 0;
            pq2  <= 0;
        end
    end
    arg_fm pll (
        clk,
        reset,
        pipe[2],
        pilot_i,
        pilot_q,
        angle
        ,,
    );
    wire signed [17:0] sum, diff, ar, br, ri, rq;
    wire signed [17:0] mx = amp > 36'd147456 ? {ds[31], ds[31:15]} : 18'd0;
    wire stereo_tick = &idx[1:0], mono_tick = &idx[2:0], rds_tick = &idx;
    serial_fir #(321, "stereo.mem") s0 (
        clk,
        reset,
        pipe[1],
        stereo_tick,
        m,
        sum,
    );
    serial_fir #(321, "stereo.mem") s1 (
        clk,
        reset,
        pipe[1],
        stereo_tick,
        mx,
        diff,
    );
    serial_fir #(321, "mono.mem") ma (
        clk,
        reset,
        pipe[1],
        mono_tick,
        aa,
        ar,
    );
    serial_fir #(321, "mono.mem") mb (
        clk,
        reset,
        pipe[1],
        mono_tick,
        bb,
        br,
    );
    serial_fir #(321, "rds.mem") r0 (
        clk,
        reset,
        pipe[1],
        rds_tick,
        rc[31:14],
        ri,
    );
    serial_fir #(321, "rds.mem") r1 (
        clk,
        reset,
        pipe[1],
        rds_tick,
        rs[31:14],
        rq,
    );
    function [15:0] clip;
        input signed [17:0] v;
        begin
            clip = (v > 32767) ? 16'h7fff : (v < -32768) ? 16'h8000 : v[15:0];
        end
    endfunction
    // ABI shared with sw/radio.go and sw/archive.go. Each 16-word packet
    // carries 4 sum/difference pairs, 2 archive samples per channel,
    // one pilot vector and one RDS vector. Slot 15 is the RDS Q sample.
    always @*
        case (slot)
            0, 4, 8, 12: extra = clip(sum);
            1, 5, 9, 13: extra = clip(diff);
            2, 10: extra = clip(ar);
            3, 11: extra = clip(br);
            6: extra = clip(pilot_i);
            7: extra = clip(pilot_q);
            14: extra = clip(ri);
            default: extra = clip(rq);
        endcase
endmodule
