# Run in the PL build directory after implementation, with the routed checkpoint.
open_checkpoint vivado/FMscope.runs/impl_1/system_top_routed.dcp
set outs [get_ports {dac_cs_n dac_sclk dac_sdi}]
set starts [all_fanin -flat -startpoints_only -to $outs]
puts "DAC start points: $starts"
if {[llength $outs]!=3 || [llength $starts]<3} {error "missing DAC registers"}
set_max_delay 15 -datapath_only -from [all_fanin -flat -startpoints_only -to [get_ports {dac_cs_n dac_sclk dac_sdi}]] -to [get_ports {dac_cs_n dac_sclk dac_sdi}]
report_timing -from $starts -to $outs -max_paths 4 -file dac_timing.rpt
report_timing_summary -file timing.rpt
report_bus_skew -file skew.rpt
foreach port $outs {
    set sl [get_property SLACK [get_timing_paths -from $starts -to $port -max_paths 1]]
    puts "$port slack $sl"
    if {![string is double -strict $sl] || $sl<0} {error "DAC delay"}
}
exit
