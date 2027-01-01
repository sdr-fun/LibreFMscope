// Exercise production main, guard and reference logic without a 30.72 MS/s mixer.
// Drive the 768 kS/s CIC tap and shorten the clock gates in this fixture only.
module diagnostics(
    input wire clk,reset,en,retune,
    input wire signed [17:0] i,q,
    input wire ext10,pps,write,
    input wire [11:0] code,
    output wire cs,sck,sdi,led_10mhz,
    output wire [31:0] status,ref_count,pps_count,stamp,
    output wire [31:0] seq,peaks,over_a,over_b
);
    reg [1:0] div;
    reg delayed;
    wire valid,ready;
    wire signed [17:0] fi,fq;
    wire signed [15:0] main;
    always @(posedge clk) begin
        if(en) div<=div==2 ? 0 : div+1'b1;
        delayed<=ready;
        if(reset) begin div<=0;delayed<=0; end
    end
    serial_fir lp_i(clk,reset,en,div==2,i,fi,ready);
    serial_fir lp_q(clk,reset,en,div==2,q,fq,);
    arg_fm fm(clk,reset,delayed,fi,fq,,main,valid);
    channel_check meter(clk,reset,retune,en,valid,i,q,main,seq,peaks,over_a,over_b);
    reference_monitor #(.REF_EDGES(100),.SECOND(1000)) timebase(
        .clk(clk),.reset(reset),.sample_valid(en),.ref_in(ext10),.pps_in(pps),
        .dac_write(write),.dac_code(code),.dac_cs_n(cs),.dac_sclk(sck),.dac_sdi(sdi),
        .led_10mhz(led_10mhz),.status(status),.ref_samples(ref_count),.pps_samples(pps_count),.pps_stamp(stamp));
endmodule
