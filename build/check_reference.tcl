# Run in the PL build directory after build/create.tcl completes.
# Inspect what was actually routed, without adding constraints to the DCP.
set impl vivado/FMscope.runs/impl_1
set checkpoint $impl/system_top_routed.dcp
if {[file exists $impl/system_top_optimized.dcp] && [file mtime $impl/system_top_optimized.dcp] >= [file mtime $checkpoint]} {
    set checkpoint $impl/system_top_optimized.dcp
}
open_checkpoint $checkpoint
foreach {name pin} {ref_10mhz K17 led_10mhz J20 pps_in K18 dac_cs_n H18 dac_sclk F19 dac_sdi F20} {
    set port [get_ports $name]
    if {[get_property PACKAGE_PIN $port] ne $pin || [get_property IOSTANDARD $port] ne "LVCMOS33"} {
        error "Unexpected pin or IO standard for $name"
    }
    puts "VERIFIED $name $pin LVCMOS33"
}
set led [get_ports led_10mhz]
if {[get_property DRIVE $led] ne "4" || [get_property SLEW $led] ne "SLOW"} {
    error "Unexpected LED output drive"
}
set src [all_fanin -flat -startpoints_only -to $led]
puts "D10 startpoint: $src"
if {[llength $src] != 1 || ![string match "*Reference_PPS*/ref_ok_reg*/C" $src]} {
    error "D10 must be driven by one reference monitor register"
}
report_timing -from $src -to $led -max_paths 1 -file led_timing.rpt
foreach name {led_10mhz dac_cs_n dac_sclk dac_sdi} {
    set out [get_ports $name]
    set path [get_timing_paths -to $out -max_paths 1]
    if {[llength $path] != 1} {error "No constrained path to $name"}
    set slack [get_property SLACK $path]
    set req [get_property REQUIREMENT $path]
    puts "VERIFIED $name max_delay=$req slack=$slack ns"
    if {![string is double -strict $slack] || $slack < 0 || $req != 15} {error "Check delay to $name"}
}
report_io -file io.rpt
report_bus_skew -file skew.rpt
report_route_status -file routes.rpt
report_timing -to [get_ports {dac_cs_n dac_sclk dac_sdi}] -max_paths 4 -file dac_timing.rpt
foreach check {max min} {
    set worst [get_timing_paths -delay_type $check -max_paths 1]
    if {[llength $worst] != 1} {error "Missing $check timing path"}
    set margin [get_property SLACK $worst]
    puts "VERIFIED design $check slack=$margin ns"
    if {![string is double -strict $margin] || $margin < 0} {error "Failed $check timing"}
}
puts "PASS Rev.5 reference pins and timing"
exit
