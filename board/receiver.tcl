# LibreFMscope RX-only instrument. The DSP blocks run on PS FCLK0.
# Each signal has one explicit producer. ADC l_clk ends at RX_samples.
foreach {name reference} {
    FMscope                 scope_axi
    RX_samples              adc_bridge
    Main_FM                 tuner
    Archive_AB              archive_pair
    Stereo_RDS              multiplex
    Band_RF_MPX_FFT         spectra
    Filter_comparison       channel_check
    Reference_PPS           reference_monitor
} {
    create_bd_cell -type module -reference $reference $name
}
ad_cpu_interconnect 0x43C80000 FMscope
if {![llength [get_bd_nets -quiet -of_objects [get_bd_pins FMscope/s_axi_aresetn]]]} {
    connect_bd_net [get_bd_pins sys_rstgen/peripheral_aresetn] [get_bd_pins FMscope/s_axi_aresetn]
}
foreach {src dest} {l_clk adc_clk adc_valid_i0 adc_valid adc_data_i0 adc_i adc_data_q0 adc_q} {
    connect_bd_net [get_bd_pins axi_ad9361/$src] [get_bd_pins RX_samples/$dest]
}
proc rx_net {args} {
    set pins {}
    foreach pin $args {
        set obj [get_bd_pins $pin]
        if {![llength $obj]} {error "Unknown pin $pin"}
        lappend pins $obj
    }
    connect_bd_net {*}$pins
}

# One line per fanout. Net directions are inferred by Vivado.
rx_net FMscope/en RX_samples/en Main_FM/en Archive_AB/en Band_RF_MPX_FFT/iqv Reference_PPS/sample_valid
rx_net FMscope/overflow RX_samples/overflow
rx_net FMscope/i RX_samples/i Main_FM/ai Archive_AB/i Band_RF_MPX_FFT/ai
rx_net FMscope/q RX_samples/q Main_FM/aq Archive_AB/q Band_RF_MPX_FFT/aq
rx_net FMscope/reset RX_samples/reset Main_FM/reset Archive_AB/reset Stereo_RDS/reset Band_RF_MPX_FFT/reset Filter_comparison/reset Reference_PPS/reset
rx_net FMscope/retune Filter_comparison/retune
rx_net FMscope/fft_start Band_RF_MPX_FFT/start
rx_net FMscope/dac_write Reference_PPS/dac_write
rx_net FMscope/dac_code Reference_PPS/dac_code
rx_net FMscope/fft_index Band_RF_MPX_FFT/read_index
rx_net FMscope/main_step Main_FM/step
rx_net FMscope/a_step Archive_AB/step_a
rx_net FMscope/b_step Archive_AB/step_b
rx_net FMscope/generation Band_RF_MPX_FFT/generation
rx_net FMscope/bin Band_RF_MPX_FFT/result
rx_net FMscope/busy Band_RF_MPX_FFT/busy
rx_net FMscope/mv Main_FM/valid Stereo_RDS/en Band_RF_MPX_FFT/mv Filter_comparison/main_valid
rx_net FMscope/fv Main_FM/filtered
rx_net FMscope/fi Main_FM/fi
rx_net FMscope/fq Main_FM/fq
rx_net FMscope/main Main_FM/mpx Stereo_RDS/mpx Band_RF_MPX_FFT/mpx Filter_comparison/main_mpx
rx_net FMscope/extra Stereo_RDS/extra
rx_net FMscope/slot Stereo_RDS/slot
rx_net FMscope/sequence_id Filter_comparison/sequence_id
rx_net FMscope/peaks Filter_comparison/peaks
rx_net FMscope/main_over Filter_comparison/main_over
rx_net FMscope/guard_over Filter_comparison/guard_over
rx_net FMscope/ref_status Reference_PPS/status
rx_net FMscope/ref_samples Reference_PPS/ref_samples
rx_net FMscope/pps_samples Reference_PPS/pps_samples
rx_net FMscope/pps_stamp Reference_PPS/pps_stamp
rx_net sys_ps7/FCLK_CLK0 RX_samples/clk Main_FM/clk Archive_AB/clk Stereo_RDS/clk Band_RF_MPX_FFT/clk Filter_comparison/clk Reference_PPS/clk
rx_net Main_FM/rf_valid Band_RF_MPX_FFT/rfv Filter_comparison/rf_valid
rx_net Main_FM/ri Band_RF_MPX_FFT/ri Filter_comparison/rf_i
rx_net Main_FM/rq Band_RF_MPX_FFT/rq Filter_comparison/rf_q
rx_net Archive_AB/a Stereo_RDS/a
rx_net Archive_AB/b Stereo_RDS/b

# Keep PS, I/O, host registers and timebase outside the sample pipeline.
group_bd_cells FM_DSP [get_bd_cells {Main_FM Archive_AB Stereo_RDS Band_RF_MPX_FFT Filter_comparison}]

# Reference inputs, D10 valid indicator and clock trim DAC on bank 35.
foreach {port pin dir} {ref_10mhz ref_in I pps_in pps_in I led_10mhz led_10mhz O dac_cs_n dac_cs_n O dac_sclk dac_sclk O dac_sdi dac_sdi O} {
    create_bd_port -dir $dir $port
    connect_bd_net [get_bd_ports $port] [get_bd_pins Reference_PPS/$pin]
}

# Do not route the DSP output to the transmitter.
ad_ip_instance xlconstant TX_muted
set_property -dict {CONFIG.CONST_WIDTH 16 CONFIG.CONST_VAL 0} [get_bd_cells TX_muted]
foreach pin {dac_data_i0 dac_data_q0 dac_data_i1 dac_data_q1} {
    connect_bd_net [get_bd_pins TX_muted/dout] [get_bd_pins axi_ad9361/$pin]
}
ad_connect axi_ad9361/dac_dunf GND
ad_connect axi_ad9361/adc_dovf GND
