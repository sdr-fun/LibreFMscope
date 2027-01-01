// Time-shared radix-2 DIT. Acquire one coherent snapshot per source and
// freeze all three power spectra until the CPU requests the next set.
module spectra (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME clk, ASSOCIATED_RESET reset" *)
    input clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input reset,
    input start,
    input iqv,
    input rfv,
    input mv,
    input signed [11:0] ai,
    input signed [11:0] aq,
    input signed [17:0] ri,
    input signed [17:0] rq,
    input signed [15:0] mpx,
    output reg busy,
    output reg [31:0] generation,
    input [12:0] read_index,
    output reg [31:0] result
);
    reg [31:0] power_ram[0:8191];
    reg [47:0] mem[0:4095], mr;
    reg [15:0] hann[0:4095];
    reg [31:0] tw[0:4095], w;
    initial begin
        $readmemh("hann.mem", hann);
        $readmemh("lo.mem", tw);
    end
    reg [1:0] source;
    reg [11:0] pos, base, lane, span, stride, theta;
    reg [4:0] state;
    wire [11:0] last = source == 0 ? 12'd4095 : 12'd2047;
    wire [11:0] winaddr = source == 0 ? pos : {pos[10:0], 1'b0};
    wire take = state == 1 && (source == 0 ? iqv : source == 1 ? rfv : mv);
    reg signed [15:0] xi, xq, win;
    reg signed [31:0] wi, wq;
    reg [11:0] dest, dest2;
    reg  [ 1:0] pipe;
    wire [11:0] reverse;
    genvar j;
    generate
        for (j = 0; j < 12; j = j + 1) begin : rev
            assign reverse[j] = winaddr[11-j];
        end
    endgenerate
    reg signed [23:0] ar, aj;
    wire signed [23:0] br = mr[47:24], bj = mr[23:0];
    reg signed [39:0] rr, jj, jr, rj;
    reg signed [40:0] xr, xj;
    reg signed [25:0] sumr, sumj, difr, difj;
    wire signed [25:0] tr = xr[40:15], tj = xj[40:15];
    wire [11:0] addr_a = base | lane;
    wire [11:0] addr_b = addr_a | span;
    wire [11:0] read_addr = state == 4 ? addr_a : (state >= 5 && state <= 11) ? addr_b : pos;
    wire [11:0] write_addr = state == 10 ? addr_a : state == 11 ? addr_b : dest2;
    wire [47:0] write_data=state==10 ? {sumr[24:1],sumj[24:1]} :
                            state==11 ? {difr[24:1],difj[24:1]} : {wi[31:8],wq[31:8]};
    reg signed [35:0] re2, im2;
    wire [36:0] power = {1'b0, re2} + {1'b0, im2};
    wire [12:0] outaddr = source == 0 ? {1'b0, pos} : {1'b1, source[1], pos[10:0]};
    always @(posedge clk) begin
        result <= power_ram[read_index];
        if (state == 14) power_ram[outaddr] <= |power[36:32] ? 32'hffffffff : power[31:0];
        mr <= mem[read_addr];
        if (pipe[1] || state == 10 || state == 11) mem[write_addr] <= write_data;
        w <= tw[theta];
        win <= hann[winaddr];
        dest <= reverse;
        dest2 <= dest;
        xi <= source == 0 ? {ai, 4'd0} : source == 1 ? ri[17:2] : mpx;
        xq <= source == 0 ? {aq, 4'd0} : source == 1 ? rq[17:2] : 16'd0;
        wi <= xi * win;
        wq <= xq * win;
        pipe <= {pipe[0], take};
        rr <= br * $signed(w[31:16]);
        jj <= bj * $signed(w[15:0]);
        jr <= bj * $signed(w[31:16]);
        rj <= br * $signed(w[15:0]);
        xr <= rr - jj;
        xj <= jr + rj;
        sumr <= $signed({{2{ar[23]}}, ar}) + tr + 26'sd1;
        sumj <= $signed({{2{aj[23]}}, aj}) + tj + 26'sd1;
        difr <= $signed({{2{ar[23]}}, ar}) - tr + 26'sd1;
        difj <= $signed({{2{aj[23]}}, aj}) - tj + 26'sd1;
        re2 <= $signed(br[23:6]) * $signed(br[23:6]);
        im2 <= $signed(bj[23:6]) * $signed(bj[23:6]);
        // 0 idle, 1 capture in bit-reversed order, 2..3 pipeline flush.
        // 4..11 one complex butterfly, one-bit scaling per stage.
        // 12..14 read, square, saturate and write a power bin. The CPU
        // sees a new generation only when all 4096+2048+2048 bins are ready.
        case (state)
            0:
            if (start) begin
                state <= 1;
                busy <= 1;
                source <= 0;
                pos <= 0;
            end
            1:
            if (take) begin
                pos <= pos + 1'b1;
                if (pos == last) state <= 2;
            end
            2: begin
                span   <= 1;
                base   <= 0;
                lane   <= 0;
                theta  <= 0;
                stride <= 2048;
                state  <= 3;
            end
            3: state <= 4;
            4: state <= 5;
            5: begin
                ar <= br;
                aj <= bj;
                state <= 6;
            end
            6, 7, 8, 9, 10: state <= state + 1'b1;
            11: begin
                state <= 4;
                if (lane == span - 1'b1) begin
                    lane  <= 0;
                    theta <= 0;
                    if (addr_b == last) begin
                        base   <= 0;
                        span   <= span << 1;
                        stride <= stride >> 1;
                        if (span == ((last >> 1) + 1'b1)) begin
                            state <= 12;
                            pos   <= 0;
                        end
                    end else base <= addr_b + 1'b1;
                end else begin
                    lane  <= lane + 1'b1;
                    theta <= theta + stride;
                end
            end
            12, 13: state <= state + 1'b1;
            14:
            if (pos == last) begin
                if (source == 2) begin
                    state <= 0;
                    busy <= 0;
                    generation <= generation + 1'b1;
                end else begin
                    pos <= 0;
                    source <= source + 1'b1;
                    state <= 1;
                end
            end else begin
                pos   <= pos + 1'b1;
                state <= 12;
            end
            default: state <= 0;
        endcase
        if (reset) begin
            generation <= 0;
            state <= 0;
            busy <= 0;
            pipe <= 0;
            pos <= 0;
            source <= 0;
        end
    end
endmodule


