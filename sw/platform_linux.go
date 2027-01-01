package main

import (
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"
)

func freeSpace(path string) uint64 {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0
	}
	return uint64(st.Bavail) * uint64(st.Bsize)
}

// App-only updates stay on ext4. Only a verified system update needs
// temporary write access to the first partition on dual-volume cards.
func withBootWritable(install func() error) (err error) {
	if !splitStorage() {
		return install()
	}
	const flags = syscall.MS_REMOUNT | syscall.MS_NOATIME
	if err = syscall.Mount("/dev/mmcblk0p1", "/sd", "vfat", flags, "flush"); err != nil {
		return err
	}
	defer func() {
		syscall.Sync()
		if e := syscall.Mount("/dev/mmcblk0p1", "/sd", "vfat", flags|syscall.MS_RDONLY, ""); e != nil {
			err = fmt.Errorf("restore read-only boot: %v (installation result: %v)", e, err)
		}
	}()
	return install()
}
func rebootBoard() {
	syscall.Sync()
	if splitStorage() {
		flags := uintptr(syscall.MS_REMOUNT | syscall.MS_RDONLY | syscall.MS_NOATIME | syscall.MS_NODEV | syscall.MS_NOSUID | syscall.MS_NOEXEC)
		if e := syscall.Mount("/dev/mmcblk0p2", "/sd/data", "ext4", flags, ""); e != nil {
			fmt.Printf("Data remount before reboot: %v\n", e)
		}
	}
	// Linux restart does not unmount FAT by itself. Mark it clean before
	// rebooting, including when PID 1 has its current directory on /sd.
	if err := syscall.Mount("/dev/mmcblk0p1", "/sd", "vfat", syscall.MS_REMOUNT|syscall.MS_RDONLY|syscall.MS_NOATIME, ""); err != nil {
		fmt.Printf("SD remount before reboot: %v\n", err)
	}
	syscall.Sync()
	if err := syscall.Reboot(syscall.LINUX_REBOOT_CMD_RESTART); err != nil {
		fmt.Printf("Full image written, reboot failed: %v\n", err)
	}
}

//go:noinline
func (p *hardware) get(off int) uint32 { return *(*uint32)(unsafe.Pointer(&p.mem[off])) }

//go:noinline
func (p *hardware) set(off int, x uint32) { *(*uint32)(unsafe.Pointer(&p.mem[off])) = x }
func openHardware(mhz float64) (*hardware, error) {
	if _, err := os.Stat("/proc/device-tree/fpga-axi@0/fmscope@43c80000"); err != nil {
		return nil, fmt.Errorf("Требуется system.dtb FMscope")
	}
	var phy string
	var err error
	for k := 0; k < 40; k++ {
		phy, err = findPhy()
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return nil, err
	}
	for _, kv := range [][2]string{{"out_voltage0_hardwaregain", "-89.75"}, {"out_voltage1_hardwaregain", "-89.75"}, {"out_altvoltage1_TX_LO_powerdown", "1"}, {rxSampleRateAttr, "30720000"}, {rxBandwidthAttr, "26000000"}, {rxLOAttr, "97750000"}, {"in_voltage0_gain_control_mode", "slow_attack"}} {
		if e := writeAttr(phy, kv[0], kv[1]); e != nil {
			return nil, e
		}
	}
	for k, v := range map[string]int{rxSampleRateAttr: 30720000, rxLOAttr: 97750000} {
		n, e := readIntAttr(phy, k)
		if e != nil || n != v {
			return nil, fmt.Errorf("%s = %d, ожидалось %d (%v)", k, n, v, e)
		}
	}
	f, e := os.OpenFile("/dev/mem", os.O_RDWR|syscall.O_SYNC, 0)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	mem, e := syscall.Mmap(int(f.Fd()), 0x43c80000, 0x40000, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if e != nil {
		return nil, e
	}
	p := &hardware{mem: mem}
	if p.get(0) != 0x46534d31 {
		syscall.Munmap(mem)
		return nil, fmt.Errorf("Не найдена ПЛИС FSM1")
	}
	p.set(4, 0)
	time.Sleep(time.Millisecond)
	p.loadClock()
	for o := 8; o <= 16; o += 4 {
		p.set(o, stepFor(mhz))
	}
	// The SPI command is accepted only with run=1. Apply the saved code
	// before capture starts, then flush the transition out of the ring.
	p.set(4, 1)
	if c := p.clock; c != nil {
		c.apply(time.Now(), c.Code, c.Auto)
		time.Sleep(10 * time.Millisecond)
		p.set(4, 0)
		time.Sleep(time.Millisecond)
		p.set(4, 1)
	}
	return p, nil
}
