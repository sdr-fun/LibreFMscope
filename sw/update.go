package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// Increase for each new signed application. The embedded fallback retains this floor.
const appRevision = 141
const maxRelease = 20 << 20

func splitStorage() bool { return os.Getenv("FMSCOPE_SPLIT") == "1" }
func packageFile() string {
	if splitStorage() {
		return "/sd/data/fmscope.fmu"
	}
	return "/sd/fmscope.fmu"
}

//go:embed update.pub
var appPublic []byte

func verifiedRelease(data, public []byte, floor uint32) ([]byte, uint32, error) {
	app, version, err := verifiedPackage(data, public, floor, false)
	if err != nil {
		return nil, 0, err
	}
	if !bytes.HasPrefix(app, []byte{127, 'E', 'L', 'F', 1, 1, 1}) || binary.LittleEndian.Uint16(app[18:20]) != 40 {
		return nil, 0, errors.New("Нужен подписанный пакет LibreFMscope для ARM")
	}
	return app, version, nil
}

func verifiedPackage(data, public []byte, floor uint32, system bool) ([]byte, uint32, error) {
	invalid := errors.New("Нужен подписанный пакет LibreFMscope для ARM")
	magic, limit := "FMSCOPE1", maxRelease
	if system {
		magic, limit = "FMSCOPE2", maxSystem
	}
	if len(data) < 12+64+52 || len(data) > limit || string(data[:8]) != magic {
		return nil, 0, invalid
	}
	parsed, e := x509.ParsePKIXPublicKey(public)
	pk, ok := parsed.(*ecdsa.PublicKey)
	if e != nil || !ok {
		return nil, 0, invalid
	}
	end := len(data) - 64
	h := sha256.Sum256(data[:end])
	if !ecdsa.Verify(pk, h[:], new(big.Int).SetBytes(data[end:end+32]), new(big.Int).SetBytes(data[end+32:])) {
		return nil, 0, invalid
	}
	version := binary.LittleEndian.Uint32(data[8:12])
	if version <= floor {
		return nil, 0, errors.New("Уже установлена эта или более новая версия")
	}
	return data[12:end], version, nil
}
func extractApp() error {
	f, err := os.Open(packageFile())
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxRelease+1))
	if err != nil {
		return err
	}
	payload, version, err := verifiedRelease(data, appPublic, appRevision)
	if err != nil {
		return err
	}
	if err = os.WriteFile("/run/fmscope", payload, 0700); err != nil {
		return err
	}
	return os.WriteFile("/run/revision", []byte(fmt.Sprint(version)), 0600)
}
func syncFolder(path string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	d, e := os.Open(filepath.Dir(path))
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func storeFile(name string, data []byte, history bool) error {
	tmp := name + ".tmp"
	f, e := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if e != nil {
		return e
	}
	defer os.Remove(tmp)
	if _, e = f.Write(data); e == nil {
		e = f.Sync()
	}
	if closed := f.Close(); e == nil {
		e = closed
	}
	if e != nil {
		return e
	}
	if history {
		if e = os.Rename(name, name+".bak"); e != nil && !os.IsNotExist(e) {
			return e
		}
		if e = syncFolder(name); e != nil {
			return e
		}
	}
	if e = os.Rename(tmp, name); e != nil {
		return e
	}
	return syncFolder(name)
}

// A network reboot must respect the same archive and measurement locks as an update.
func (s *State) prepareRestart(w http.ResponseWriter) bool {
	s.mu.Lock()
	s.reports.mu.RLock()
	saving := s.reports.writing
	s.reports.mu.RUnlock()
	if s.audit.active != nil || s.scanning || s.installing || saving {
		s.mu.Unlock()
		apiErr(w, 409, "Завершите замер или обход")
		return false
	}
	s.installing = true
	s.mu.Unlock()
	a := s.archive
	a.mu.Lock()
	if a.jobs[0] != nil || a.jobs[1] != nil || a.updating {
		a.mu.Unlock()
		s.mu.Lock()
		s.installing = false
		s.mu.Unlock()
		apiErr(w, 409, "Завершите запись A/B")
		return false
	}
	a.updating = true
	a.mu.Unlock()
	return true
}

// /init sets this only when it has extracted a newer app from an FMU.
// Allow the matching signed FMS so an app-only update can be completed
// with its FPGA and boot image. Older revisions are still rejected.
func needsSystemImage() bool {
	return os.Getenv("FMSCOPE_REVISION") == fmt.Sprint(appRevision)
}
func (s *State) updater(shutdown chan<- os.Signal) http.HandlerFunc {
	var busy atomic.Bool
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			jsonReply(w, map[string]any{"revision": appRevision, "model": "LibreFMscope", "version": publicVersion, "full": true, "needsSystem": needsSystemImage(), "protected": splitStorage(), "available": !s.demo && s.archive.dir == "data/archive"})
			return
		}
		if r.Method != "POST" || s.demo || s.archive.dir != "data/archive" {
			apiErr(w, 403, "Нужна установленная SD")
			return
		}
		if r.Header.Get("Content-Type") != "application/octet-stream" || r.ContentLength <= 0 || r.ContentLength > maxSystem || !busy.CompareAndSwap(false, true) {
			apiErr(w, 400, "Проверьте размер и формат пакета")
			return
		}
		success := false
		defer func() {
			if !success {
				busy.Store(false)
			}
		}()
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(120 * time.Second))
		data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSystem))
		if e != nil || int64(len(data)) != r.ContentLength {
			apiErr(w, 400, "Ошибка приёма пакета")
			return
		}
		system := bytes.HasPrefix(data, []byte("FMSCOPE2"))
		var ver uint32
		var files bootFiles
		if system {
			var payload []byte
			floor := uint32(appRevision)
			if needsSystemImage() {
				floor--
			}
			payload, ver, e = verifiedPackage(data, appPublic, floor, true)
			if e == nil {
				files, e = decodeSystem(payload)
			}
		} else {
			_, ver, e = verifiedRelease(data, appPublic, appRevision)
		}
		if e != nil {
			apiErr(w, 400, e.Error())
			return
		}
		if freeSpace("/sd/data") < reserve+uint64(len(data)) {
			apiErr(w, 409, "Нужно больше места на SD")
			return
		}
		if !s.prepareRestart(w) {
			return
		}
		a := s.archive
		defer func() {
			if !success {
				s.mu.Lock()
				s.installing = false
				s.mu.Unlock()
			}
		}()
		if system {
			e = withBootWritable(func() error { return installSystem("/sd", files, os.Rename) })
		} else {
			e = storeFile(packageFile(), data, false)
		}
		if e != nil {
			fmt.Printf("Update failed: %v\n", e)
			a.mu.Lock()
			a.updating = false
			a.mu.Unlock()
			apiErr(w, 500, "Не удалось записать обновление")
			return
		}
		success = true
		s.reboot.Store(system)
		jsonReply(w, map[string]any{"revision": ver, "restarting": true, "system": system})
		_ = http.NewResponseController(w).Flush()
		time.AfterFunc(750*time.Millisecond, func() { shutdown <- os.Interrupt })
	}
}
func managedRevision() bool {
	expected := strings.TrimSpace(os.Getenv("FMSCOPE_REVISION"))
	return expected == "" || expected == fmt.Sprint(appRevision)
}
