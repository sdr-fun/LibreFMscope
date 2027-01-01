// Both archive channels receive the full band and run continuously.
// The main LO can be changed without interrupting either archive.
module archive_pair (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME clk, ASSOCIATED_RESET reset" *)
    input wire clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input wire reset,
    input wire en,
    input wire signed [11:0] i,
    input wire signed [11:0] q,
    input wire [31:0] step_a,
    input wire [31:0] step_b,
    output wire signed [15:0] a,
    output wire signed [15:0] b
);
    tuner archive_a (
        .clk(clk),
        .reset(reset),
        .en(en),
        .ai(i),
        .aq(q),
        .step(step_a),
        .mpx(a),
        .valid(),
        .rf_valid(),
        .ri(),
        .rq(),
        .fi(),
        .fq(),
        .filtered()
    );
    tuner archive_b (
        .clk(clk),
        .reset(reset),
        .en(en),
        .ai(i),
        .aq(q),
        .step(step_b),
        .mpx(b),
        .valid(),
        .rf_valid(),
        .ri(),
        .rq(),
        .fi(),
        .fq(),
        .filtered()
    );
endmodule
