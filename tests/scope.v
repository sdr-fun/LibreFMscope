// Simulation top for the modules in board/receiver.tcl
// 0x43c80000, AXI4-Lite. No DMA into PS memory. All buffers are true
// dual-port block RAM mapped read-only to Linux.
module scope (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME s_axi_aclk, ASSOCIATED_BUSIF s_axi, ASSOCIATED_RESET s_axi_aresetn" *)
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
    output wire [1:0] s_axi_bresp,
    output wire s_axi_bvalid,
    input wire s_axi_bready,
    input wire [17:0] s_axi_araddr,
    input wire [2:0] s_axi_arprot,
    input wire s_axi_arvalid,
    output wire s_axi_arready,
    output wire [31:0] s_axi_rdata,
    output wire [1:0] s_axi_rresp,
    output wire s_axi_rvalid,
    input wire s_axi_rready,
    input wire adc_clk,
    input wire adc_valid,
    input wire [15:0] adc_i,
    input wire [15:0] adc_q,
    input wire ref_10mhz,
    input wire pps_in,
    output wire led_10mhz,
    output wire dac_cs_n,
    output wire dac_sclk,
    output wire dac_sdi
);
    wire clk = s_axi_aclk;
    wire reset, en, overflow, mv, rv, fv, fft_start, busy, retune, dac_write;
    wire [31:0] main_step, a_step, b_step, generation, bin;
    wire [31:0] sequence_id,peaks,main_over,guard_over,ref_samples,pps_samples,pps_stamp,ref_status;
    wire [11:0] dac_code;
    wire [12:0] fft_index;
    wire [ 3:0] slot;
    wire signed [11:0] i, q;
    wire signed [17:0] ri, rq, fi, fq;
    wire signed [15:0] main, a, b;
    wire [15:0] extra;
    scope_axi FMscope (
        .s_axi_aclk(s_axi_aclk),
        .s_axi_aresetn(s_axi_aresetn),
        .s_axi_awaddr(s_axi_awaddr),
        .s_axi_awprot(s_axi_awprot),
        .s_axi_awvalid(s_axi_awvalid),
        .s_axi_awready(s_axi_awready),
        .s_axi_wdata(s_axi_wdata),
        .s_axi_wstrb(s_axi_wstrb),
        .s_axi_wvalid(s_axi_wvalid),
        .s_axi_wready(s_axi_wready),
        .s_axi_bresp(s_axi_bresp),
        .s_axi_bvalid(s_axi_bvalid),
        .s_axi_bready(s_axi_bready),
        .s_axi_araddr(s_axi_araddr),
        .s_axi_arprot(s_axi_arprot),
        .s_axi_arvalid(s_axi_arvalid),
        .s_axi_arready(s_axi_arready),
        .s_axi_rdata(s_axi_rdata),
        .s_axi_rresp(s_axi_rresp),
        .s_axi_rvalid(s_axi_rvalid),
        .s_axi_rready(s_axi_rready),
        .en(en),
        .overflow(overflow),
        .i(i),
        .q(q),
        .reset(reset),
        .retune(retune),
        .fft_start(fft_start),
        .dac_write(dac_write),
        .dac_code(dac_code),
        .fft_index(fft_index),
        .main_step(main_step),
        .a_step(a_step),
        .b_step(b_step),
        .generation(generation),
        .bin(bin),
        .busy(busy),
        .mv(mv),
        .fv(fv),
        .fi(fi),
        .fq(fq),
        .main(main),
        .extra(extra),
        .slot(slot),
        .sequence_id(sequence_id),
        .peaks(peaks),
        .main_over(main_over),
        .guard_over(guard_over),
        .ref_status(ref_status),
        .ref_samples(ref_samples),
        .pps_samples(pps_samples),
        .pps_stamp(pps_stamp)
    );
    adc_bridge RX_samples (
        .clk(clk),
        .reset(reset),
        .adc_clk(adc_clk),
        .adc_valid(adc_valid),
        .adc_i(adc_i),
        .adc_q(adc_q),
        .en(en),
        .overflow(overflow),
        .i(i),
        .q(q)
    );
    tuner Main_FM (
        .clk(clk),
        .reset(reset),
        .en(en),
        .ai(i),
        .aq(q),
        .step(main_step),
        .mpx(main),
        .valid(mv),
        .rf_valid(rv),
        .ri(ri),
        .rq(rq),
        .fi(fi),
        .fq(fq),
        .filtered(fv)
    );
    archive_pair Archive_AB (
        .clk(clk),
        .reset(reset),
        .en(en),
        .i(i),
        .q(q),
        .step_a(a_step),
        .step_b(b_step),
        .a(a),
        .b(b)
    );
    multiplex Stereo_RDS (
        .clk(clk),
        .reset(reset),
        .en(mv),
        .mpx(main),
        .a(a),
        .b(b),
        .slot(slot),
        .extra(extra)
    );
    spectra Band_RF_MPX_FFT (
        .clk(clk),
        .reset(reset),
        .start(fft_start),
        .iqv(en),
        .rfv(rv),
        .mv(mv),
        .ai(i),
        .aq(q),
        .ri(ri),
        .rq(rq),
        .mpx(main),
        .busy(busy),
        .generation(generation),
        .read_index(fft_index),
        .result(bin)
    );
    channel_check Filter_comparison (
        .clk(clk),
        .reset(reset),
        .retune(retune),
        .rf_valid(rv),
        .main_valid(mv),
        .rf_i(ri),
        .rf_q(rq),
        .main_mpx(main),
        .sequence_id(sequence_id),
        .peaks(peaks),
        .main_over(main_over),
        .guard_over(guard_over)
    );
    reference_monitor Reference_PPS (
        .clk(clk),
        .reset(reset),
        .sample_valid(en),
        .ref_in(ref_10mhz),
        .pps_in(pps_in),
        .led_10mhz(led_10mhz),
        .dac_write(dac_write),
        .dac_code(dac_code),
        .dac_cs_n(dac_cs_n),
        .dac_sclk(dac_sclk),
        .dac_sdi(dac_sdi),
        .ref_samples(ref_samples),
        .pps_samples(pps_samples),
        .pps_stamp(pps_stamp),
        .status(ref_status)
    );
endmodule
