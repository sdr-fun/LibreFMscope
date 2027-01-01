// Diagnostic FM demodulator. Reuse the main tuner's 768 kS/s CIC output.
// Both paths decimate by 3 with identical group delay. No AGC, tuning or
// report parameters are changed by this experiment. clk = 100 MHz.
module channel_check (
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME clk, ASSOCIATED_RESET reset" *)
    input wire clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input wire reset,
    input wire retune,
    input wire rf_valid,
    input wire main_valid,
    input wire signed [17:0] rf_i,
    input wire signed [17:0] rf_q,
    input wire signed [15:0] main_mpx,
    output reg [31:0] sequence_id,
    output reg [31:0] peaks,
    output reg [31:0] main_over,
    output reg [31:0] guard_over
);
    reg [1:0] decimation;
    wire signed [17:0] filtered_i, filtered_q;
    wire ready, guard_valid;
    wire signed [15:0] guard_mpx;
    reg delayed;
    // Keep decimator phase even during an LO change. Only clear the meters.
    always @(posedge clk) begin
        if (rf_valid) decimation <= decimation == 2 ? 0 : decimation + 1'b1;
        delayed <= ready;
        if (reset) begin
            decimation <= 0;
            delayed <= 0;
        end
    end
    serial_fir #(
        .N(111),
        .FILE("guard.mem")
    ) lowpass_i (
        .clk(clk),
        .reset(reset),
        .en(rf_valid),
        .kick(decimation == 2),
        .din(rf_i),
        .dout(filtered_i),
        .valid(ready)
    );
    serial_fir #(
        .N(111),
        .FILE("guard.mem")
    ) lowpass_q (
        .clk(clk),
        .reset(reset),
        .en(rf_valid),
        .kick(decimation == 2),
        .din(rf_q),
        .dout(filtered_q),
        .valid()
    );
    arg_fm fm (
        .clk(clk),
        .reset(reset),
        .en(delayed),
        .i(filtered_i),
        .q(filtered_q),
        .phase(),
        .mpx(guard_mpx),
        .valid(guard_valid)
    );

    // One-second non-overlapping windows after a 500 ms settling period.
    // 1 LSB = 256000/65536 Hz. Counts refer to samples, not peak events.
    wire [15:0] level_main, level_guard;
    reg [2:0] valid_pipe;
    reg [17:0] settling, count;
    reg [15:0] peak_a, peak_b;
    reg [17:0] over_a, over_b;
    wire accepted = main_valid && guard_valid;
    wire clear = reset || retune;
    mpx_magnitude normal (
        clk,
        clear,
        accepted,
        main_mpx,
        level_main
    );
    mpx_magnitude narrow (
        clk,
        clear,
        accepted,
        guard_mpx,
        level_guard
    );
    wire [15:0] max_a = level_main > peak_a ? level_main : peak_a;
    wire [15:0] max_b = level_guard > peak_b ? level_guard : peak_b;
    wire [17:0] next_a = over_a + {17'd0, level_main > 16'd19200};
    wire [17:0] next_b = over_b + {17'd0, level_guard > 16'd19200};
    always @(posedge clk) begin
        valid_pipe <= {valid_pipe[1:0], accepted};
        if (valid_pipe[2]) begin
            if (settling != 0) settling <= settling - 1'b1;
            else if (count == 255999) begin
                peaks <= {max_b, max_a};
                main_over <= {14'b0, next_a};
                guard_over <= {14'b0, next_b};
                sequence_id <= (&sequence_id) ? 1 : sequence_id + 1'b1;
                count <= 0;
                peak_a <= 0;
                peak_b <= 0;
                over_a <= 0;
                over_b <= 0;
            end else begin
                count  <= count + 1'b1;
                peak_a <= max_a;
                peak_b <= max_b;
                over_a <= next_a;
                over_b <= next_b;
            end
        end
        if (clear) begin
            settling <= 128000;
            count <= 0;
            valid_pipe <= 0;
            peak_a <= 0;
            peak_b <= 0;
            over_a <= 0;
            over_b <= 0;
            sequence_id <= 0;
            peaks <= 0;
            main_over <= 0;
            guard_over <= 0;
        end
    end
endmodule

// Remove tuning offset with a 1/16384 IIR (approx. 2.49 Hz corner).
// Signed difference needs 17 bits. The two meters share the same response.
module mpx_magnitude (
    input wire clk,
    (* X_INTERFACE_PARAMETER="XIL_INTERFACENAME reset, POLARITY ACTIVE_HIGH" *)
    input wire reset,
    input wire en,
    input wire signed [15:0] sample,
    output reg [15:0] magnitude
);
    reg signed [29:0] dc;
    reg signed [16:0] difference;
    reg update;
    always @(posedge clk) begin
        update <= en;
        if (en) difference <= $signed({sample[15], sample}) - $signed({dc[29], dc[29:14]});
        if (update) dc <= dc + {{13{difference[16]}}, difference};
        magnitude <= difference[16] ? -difference[15:0] : difference[15:0];
        if (reset) begin
            dc <= 0;
            update <= 0;
            difference <= 0;
        end
    end
endmodule
