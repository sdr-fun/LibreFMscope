// Single boundary between AD9361 l_clk and the 100 MHz DSP domain.
// Carry I and Q together. Overflow is sticky until the receiver stops.
module adc_bridge (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME clk, ASSOCIATED_RESET reset" *)
    input wire clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input wire reset,
    input wire adc_clk,
    input wire adc_valid,
    input wire [15:0] adc_i,
    input wire [15:0] adc_q,
    output wire en,
    output wire overflow,
    output wire signed [11:0] i,
    output wire signed [11:0] q
);
    wire [23:0] samples;

`ifdef VERILATOR
    assign samples = {adc_i[11:0], adc_q[11:0]};
    assign en = adc_valid;
    assign overflow = 0;
`else
    reg clear = 1;
    always @(posedge clk) clear <= reset;
    wire adc_reset, empty, full, wrbusy, rdbusy;
    reg over;
    xpm_cdc_async_rst #(
        .DEST_SYNC_FF(4),
        .RST_ACTIVE_HIGH(1)
    ) sync_clear (
        .src_arst (clear),
        .dest_clk (adc_clk),
        .dest_arst(adc_reset)
    );
    always @(posedge adc_clk) begin
        if (adc_reset || wrbusy) over <= 0;
        else if (full && adc_valid) over <= 1;
    end
    xpm_cdc_single #(
        .DEST_SYNC_FF (3),
        .SRC_INPUT_REG(0)
    ) sync_err (
        .src_in  (over),
        .src_clk (adc_clk),
        .dest_clk(clk),
        .dest_out(overflow)
    );
    assign en = !empty && !rdbusy && !reset;
    xpm_fifo_async #(
        .FIFO_WRITE_DEPTH(1024),
        .WRITE_DATA_WIDTH(24),
        .READ_DATA_WIDTH(24),
        .FIFO_MEMORY_TYPE("block"),
        .READ_MODE("fwft"),
        .FIFO_READ_LATENCY(0),
        .CDC_SYNC_STAGES(3),
        .USE_ADV_FEATURES("0000")
    ) bridge (
        .rst(adc_reset),
        .wr_clk(adc_clk),
        .rd_clk(clk),
        .din({adc_i[11:0], adc_q[11:0]}),
        .wr_en(adc_valid && !full && !wrbusy && !adc_reset),
        .rd_en(en),
        .dout(samples),
        .wr_rst_busy(wrbusy),
        .rd_rst_busy(rdbusy),
        .empty(empty),
        .full(full),
        .sleep(1'b0),
        .injectsbiterr(1'b0),
        .injectdbiterr(1'b0)
    );
`endif

    assign i = samples[23:12];
    assign q = samples[11:0];
endmodule
