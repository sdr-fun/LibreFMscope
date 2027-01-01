// 0x43c80000, AXI4-Lite. No DMA into PS memory. All buffers are true
// dual-port block RAM mapped read-only to Linux.
module scope_axi (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME s_axi_aclk, ASSOCIATED_BUSIF s_axi, ASSOCIATED_RESET s_axi_aresetn:reset" *)
    input wire s_axi_aclk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME s_axi_aresetn, POLARITY ACTIVE_LOW" *)
    input wire s_axi_aresetn,
    input wire [17:0] s_axi_awaddr,
    input wire [2:0] s_axi_awprot,
    input wire s_axi_awvalid,
    output wire s_axi_awready,
    input wire [31:0] s_axi_wdata,
    input wire [3:0] s_axi_wstrb,
    input wire s_axi_wvalid,
    output wire s_axi_wready,
    output reg [1:0] s_axi_bresp,
    output reg s_axi_bvalid,
    input wire s_axi_bready,
    input wire [17:0] s_axi_araddr,
    input wire [2:0] s_axi_arprot,
    input wire s_axi_arvalid,
    output wire s_axi_arready,
    output reg [31:0] s_axi_rdata,
    output wire [1:0] s_axi_rresp,
    output reg s_axi_rvalid,
    input wire s_axi_rready,

    input wire en,
    input wire overflow,
    input wire signed [11:0] i,
    input wire signed [11:0] q,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    output wire reset,
    output wire retune,
    output wire fft_start,
    output wire dac_write,
    output wire [11:0] dac_code,
    output wire [12:0] fft_index,
    output reg [31:0] main_step,
    output reg [31:0] a_step,
    output reg [31:0] b_step,
    input wire [31:0] generation,
    input wire [31:0] bin,
    input wire busy,
    input wire mv,
    input wire fv,
    input wire signed [17:0] fi,
    input wire signed [17:0] fq,
    input wire signed [15:0] main,
    input wire [15:0] extra,
    output wire [3:0] slot,
    input wire [31:0] sequence_id,
    input wire [31:0] peaks,
    input wire [31:0] main_over,
    input wire [31:0] guard_over,
    input wire [31:0] ref_status,
    input wire [31:0] ref_samples,
    input wire [31:0] pps_samples,
    input wire [31:0] pps_stamp
);
    wire clk = s_axi_aclk;
    reg got_addr, got_data, read_pending, run;
    reg [17:0] addr, read_addr;
    reg [31:0] data;
    reg [ 3:0] mask;
    assign s_axi_awready = !got_addr && !s_axi_bvalid;
    assign s_axi_wready  = !got_data && !s_axi_bvalid;
    assign s_axi_arready = !read_pending && !s_axi_rvalid;
    assign s_axi_rresp   = 0;
    wire commit = got_addr && got_data && mask == 15;
    assign reset = !s_axi_aresetn || !run;

    // The pre-beta map at offsets 0x00..0x24 is unchanged.
    assign retune = commit && addr == 8;
    assign fft_start = commit && addr == 20;
    assign fft_index = s_axi_araddr[14:2];
    assign dac_write = commit && addr == 76 && data[31:12] == 20'hDAC01 && run;
    assign dac_code = data[11:0];
    reg [31:0] head, adc_count, clipped;
    assign slot = head[3:0];

    // 128 ms circular buffer. Never back-pressure the RF data path.
    reg [31:0] ring[0:32767], outword;
    always @(posedge clk) begin
        if (mv) ring[head[14:0]] <= {extra, main};
        outword <= ring[s_axi_araddr[16:2]];
    end

    // Mean squared magnitude over exactly 1024 filtered complex samples.
    // Keep result scaling compatible with the original receiver.
    reg [35:0] pii, pqq;
    reg [47:0] power_acc;
    reg [31:0] power;
    reg [9:0] pcount;
    reg pv;
    wire [47:0] next_sum = power_acc + {12'b0, pii} + {12'b0, pqq};
    always @(posedge clk) begin
        pv  <= fv;
        pii <= fi * fi;
        pqq <= fq * fq;
        if (pv) begin
            power_acc <= next_sum;
            pcount <= pcount + 1'b1;
            if (&pcount) begin
                power <= next_sum[45:14];
                power_acc <= 0;
            end
        end
        if (mv) head <= head + 1'b1;
        if (en) begin
            adc_count <= adc_count + 1'b1;
            if (i == 2047 || q == 2047 || i == -2048 || q == -2048) clipped <= clipped + 1'b1;
        end
        if (reset) begin
            head <= 0;
            adc_count <= 0;
            clipped <= 0;
            pcount <= 0;
            power <= 0;
            power_acc <= 0;
            pv <= 0;
        end
    end
    // AXI-Lite address and data can arrive in either order. Latch each
    // independently. Commit a full-width write once both are available.
    always @(posedge clk) begin
        if (!s_axi_aresetn) begin
            got_addr <= 0;
            got_data <= 0;
            s_axi_bvalid <= 0;
            s_axi_rvalid <= 0;
            read_pending <= 0;
            run <= 0;
            main_step <= 0;
            a_step <= 0;
            b_step <= 0;
        end else begin
            if (s_axi_awready && s_axi_awvalid) begin
                addr <= s_axi_awaddr;
                got_addr <= 1;
            end
            if (s_axi_wready && s_axi_wvalid) begin
                data <= s_axi_wdata;
                mask <= s_axi_wstrb;
                got_data <= 1;
            end
            if (got_addr && got_data) begin
                got_addr <= 0;
                got_data <= 0;
                s_axi_bvalid <= 1;
                s_axi_bresp <= mask == 15 ? 0 : 2;
            end else if (s_axi_bready) s_axi_bvalid <= 0;
            if (commit)
                case (addr)
                    4:  run <= data[0];
                    8:  main_step <= data;
                    12: a_step <= data;
                    16: b_step <= data;
                endcase
            if (s_axi_arready && s_axi_arvalid) begin
                read_addr <= s_axi_araddr;
                read_pending <= 1;
            end
            if (read_pending) begin
                read_pending <= 0;
                s_axi_rvalid <= 1;
                if (read_addr[17]) s_axi_rdata <= outword;
                else if (read_addr[15]) s_axi_rdata <= bin;
                else
                    case (read_addr)
                        0: s_axi_rdata <= 32'h46534D31;
                        4: s_axi_rdata <= {29'd0, overflow, busy, run};
                        8: s_axi_rdata <= main_step;
                        12: s_axi_rdata <= a_step;
                        16: s_axi_rdata <= b_step;
                        20: s_axi_rdata <= generation;
                        24: s_axi_rdata <= head;
                        28: s_axi_rdata <= adc_count;
                        32: s_axi_rdata <= clipped;
                        36: s_axi_rdata <= power;
                        // Extended bank: identify hardware before using new offsets.
                        40: s_axi_rdata <= 32'h464D0201;
                        44: s_axi_rdata <= sequence_id;
                        48: s_axi_rdata <= peaks;
                        52: s_axi_rdata <= main_over;
                        56: s_axi_rdata <= guard_over;
                        60: s_axi_rdata <= ref_status;
                        64: s_axi_rdata <= ref_samples;
                        68: s_axi_rdata <= pps_samples;
                        72: s_axi_rdata <= pps_stamp;
                        // Read-only feature ID "LED1". Writes here still
                        // require the DAC command key and never drive D10.
                        76: s_axi_rdata <= 32'h4C454431;
                        default: s_axi_rdata <= 0;
                    endcase
            end else if (s_axi_rready) s_axi_rvalid <= 0;
        end
    end
endmodule
