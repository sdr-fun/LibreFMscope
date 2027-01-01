package main

import (
	"encoding/binary"
	"errors"
	"syscall"
	"unsafe"
)

func openHardware(f float64) (*hardware, error) {
	return nil, errors.New("Для просмотра на ПК используйте -demo")
}
func withBootWritable(install func() error) error { return install() }
func rebootBoard()                                {}
func (p *hardware) get(off int) uint32            { return binary.LittleEndian.Uint32(p.mem[off:]) }
func (p *hardware) set(off int, x uint32)         { binary.LittleEndian.PutUint32(p.mem[off:], x) }
func freeSpace(path string) uint64 {
	name, e := syscall.UTF16PtrFromString(path)
	if e != nil {
		return 0
	}
	var free uint64
	syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&free)), 0, 0)
	return free
}
