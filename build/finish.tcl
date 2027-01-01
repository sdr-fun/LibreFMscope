# Complete the implementation in the Vivado project. Run from the build
# directory. Can also be run in a fresh Vivado process after implementation.
if {![llength [get_projects -quiet]]} {
    open_project ./vivado/FMscope.xpr
}
open_run impl_1
set impl [get_property DIRECTORY [get_runs impl_1]]
proc fmscope_slack {kind} {
    set path [get_timing_paths -delay_type $kind -max_paths 1]
    if {[llength $path] != 1} {error "Missing $kind timing path"}
    set margin [get_property SLACK $path]
    if {![string is double -strict $margin]} {error "Invalid $kind slack"}
    return $margin
}

# Post-route physical optimization can recover small negative setup slack.
# Keep the real clocks and constraints. Never export an image with violations.
set optimized 0
foreach directive {AggressiveExplore Explore} {
    set setup [fmscope_slack max]
    set hold [fmscope_slack min]
    puts "SETUP $setup HOLD $hold"
    if {$setup >= 0 && $hold >= 0} {break}
    puts "Post-route physical optimization: $directive"
    phys_opt_design -directive $directive
    set optimized 1
}
set setup [fmscope_slack max]
set hold [fmscope_slack min]
puts "FINAL SETUP $setup HOLD $hold"
report_timing_summary -file timing.rpt
if {$setup < 0 || $hold < 0} {error "Timing failed after routing"}
if {$optimized} {
    write_checkpoint -force $impl/system_top_optimized.dcp
    write_bitstream -force $impl/system_top.bit
}
report_utilization -hierarchical -file resources.rpt
report_drc -file drc.rpt
report_cdc -details -file cdc.rpt
report_methodology -file methodology.rpt
write_hw_platform -fixed -include_bit -force -file FMscope.xsa
puts "PASS hardware handoff"
