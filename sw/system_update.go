package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// FMSCOPE2 is signed by the same offline key as FMSCOPE1. The signed
// revision and target are followed by six LE lengths and six raw files.
// No network-supplied names, paths, commands or archive extraction.
const maxSystem = 64 << 20
const systemTarget = "LIBRE-R5-Z020-V1"

var bootNames = [...]string{"system.dtb", "devicetree.dtb", "uImage", "uEnv.txt", "uramdisk.image.gz", "boot.bin"}

type bootFiles [len(bootNames)][]byte

func decodeSystem(payload []byte) (bootFiles, error) {
	var files bootFiles
	invalid := errors.New("Invalid LibreSDR Rev.5 system image")
	const header = len(systemTarget) + 4*len(bootNames)
	if len(payload) < header || !bytes.HasPrefix(payload, []byte(systemTarget)) {
		return files, invalid
	}
	rest := payload[header:]
	for k := range files {
		n := int(binary.LittleEndian.Uint32(payload[len(systemTarget)+4*k:]))
		if n < 64 || n > len(rest) {
			return bootFiles{}, invalid
		}
		files[k] = rest[:n]
		rest = rest[n:]
	}
	if len(rest) != 0 || !bytes.Equal(files[0], files[1]) || binary.BigEndian.Uint32(files[0]) != 0xd00dfeed ||
		!bytes.Contains(files[0], []byte("fmscope@43c80000")) ||
		!bytes.Contains(files[3], []byte("kernel_image=uImage")) ||
		len(files[5]) < 4000000 || string(files[5][36:40]) != "XNLX" {
		return bootFiles{}, invalid
	}
	for i, kind := range map[int]byte{2: 2, 4: 3} {
		if binary.BigEndian.Uint32(files[i]) != 0x27051956 || int(binary.BigEndian.Uint32(files[i][12:])) != len(files[i])-64 || files[i][30] != kind {
			return bootFiles{}, invalid
		}
	}
	return files, nil
}

func checkedWrite(path string, data []byte) error {
	if err := storeFile(path, data, false); err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if sha256.Sum256(b) != sha256.Sum256(data) {
		return fmt.Errorf("readback mismatch: %s", filepath.Base(path))
	}
	return nil
}

// All staged files and recovery copies are synced before the first rename.
// The FPGA image is committed last. This is not a power-loss-proof A/B boot.
func installSystem(dir string, files bootFiles, replace func(string, string) error) error {
	backup := filepath.Join(dir, "data", "previous-system")
	if e := os.MkdirAll(backup, 0700); e != nil {
		return e
	}
	var oldBytes, newBytes uint64
	for i, name := range bootNames {
		st, e := os.Stat(filepath.Join(dir, name))
		if e != nil || !st.Mode().IsRegular() || st.Size() > maxSystem {
			return fmt.Errorf("missing system file %s", name)
		}
		oldBytes += uint64(st.Size())
		newBytes += uint64(len(files[i]))
	}
	if freeSpace(dir) < reserve+oldBytes+newBytes {
		return errors.New("insufficient free SD space for recovery")
	}
	var changed []string
	defer func() {
		for _, name := range changed {
			_ = os.Remove(filepath.Join(dir, ".next-"+name))
		}
	}()
	for i, name := range bootNames {
		old, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil {
			return e
		}
		if e = checkedWrite(filepath.Join(backup, name), old); e != nil {
			return e
		}
		if bytes.Equal(files[i], old) {
			continue
		}
		changed = append(changed, name)
		if e = checkedWrite(filepath.Join(dir, ".next-"+name), files[i]); e != nil {
			return e
		}
	}
	for k, name := range changed {
		dst := filepath.Join(dir, name)
		err := replace(filepath.Join(dir, ".next-"+name), dst)
		count := k
		if err == nil {
			count++
			err = syncFolder(dst)
		}
		if err == nil {
			continue
		}
		for j := count - 1; j >= 0; j-- {
			prev, readErr := os.ReadFile(filepath.Join(backup, changed[j]))
			if readErr != nil || checkedWrite(filepath.Join(dir, changed[j]), prev) != nil {
				return errors.New("manual recovery required from data/previous-system")
			}
		}
		return err
	}
	return nil
}
