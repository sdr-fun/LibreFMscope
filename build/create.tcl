# Vivado 2021.1. Run in an empty build folder, not the source tree.
set root [file dirname [file dirname [file normalize [info script]]]]
set board $root/board
set sys_zynq 1
source $board/adi_board.tcl
create_project FMscope ./vivado -part xc7z020clg400-1 -force
set_property ip_repo_paths $board/library [current_project]
set_property XPM_LIBRARIES {XPM_CDC XPM_FIFO XPM_MEMORY} [current_project]
update_ip_catalog
add_files -norecurse [glob $root/rtl/*.v $root/rtl/*.mem]
create_bd_design system
source $board/base.tcl
source $board/receiver.tcl
validate_bd_design
foreach pin {s_axi_aclk s_axi_aresetn} { if {![llength [get_bd_nets -of_objects [get_bd_pins FMscope/$pin]]]} {error "Missing AXI connection $pin"} }
regenerate_bd_layout
save_bd_design
set bd [get_files system.bd]
set_property synth_checkpoint_mode None $bd
generate_target all $bd
add_files -norecurse [make_wrapper -files $bd -top]
add_files -norecurse [list $board/system_top.v $board/library/common/ad_iobuf.v]
add_files -fileset constrs_1 -norecurse $board/system_constr.xdc
set_property top system_top [current_fileset]
update_compile_order -fileset sources_1
if {[info exists argv] && [lsearch -exact $argv build]>=0} {
    set_property strategy Performance_Explore [get_runs impl_1]
    launch_runs synth_1 -jobs 3
    wait_on_run synth_1
    if {[get_property PROGRESS [get_runs synth_1]] ne "100%"} {error "Synthesis failed"}
    launch_runs impl_1 -to_step write_bitstream -jobs 3
    wait_on_run impl_1
    if {[get_property PROGRESS [get_runs impl_1]] ne "100%"} {error "Implementation failed"}
    open_run impl_1
    report_timing_summary -file timing.rpt
    report_utilization -hierarchical -file resources.rpt
    report_drc -file drc.rpt
    report_cdc -details -file cdc.rpt
    write_hw_platform -fixed -include_bit -force -file FMscope.xsa
    puts "SETUP [get_property STATS.WNS [get_runs impl_1]] HOLD [get_property STATS.WHS [get_runs impl_1]]"
}




