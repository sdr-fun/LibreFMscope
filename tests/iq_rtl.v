// Verification wrapper: original receiver and MPX RTL, no FIFO or archive channels.
module iq_rtl(input wire clk,reset,en,input wire signed [11:0] i,q,input wire[31:0] step,
 output wire signed [17:0] ri,rq,fi,fq,output wire rv,mv,fv,output wire[31:0] wordout);
 wire signed [15:0] baseband; wire [15:0] extra;
 reg[3:0] slot;
 tuner rx(clk,reset,en,i,q,step,baseband,mv,rv,ri,rq,fi,fq,fv);
 multiplex decoder(clk,reset,mv,baseband,16'd0,16'd0,slot,extra);
 always @(posedge clk) if(reset)slot<=0;else if(mv)slot<=slot+1;
 assign wordout={extra,baseband};
endmodule
