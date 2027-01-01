package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const gainModeAttr = "in_voltage0_gain_control_mode"
const gainDBAttr = "in_voltage0_hardwaregain"

type receiverSettings struct {
	Mode      string `json:"mode"`
	DB        int    `json:"db"`
	Threshold int    `json:"threshold"`
	Demo      bool   `json:"demo"`
}
type receiver struct {
	mu       sync.Mutex
	phy      string
	settings receiverSettings
}

func (rx *receiver) threshold() int {
	rx.mu.Lock()
	defer rx.mu.Unlock()
	if rx.settings.Threshold == 0 {
		return 5
	}
	return rx.settings.Threshold
}
func (rx *receiver) read() (receiverSettings, error) {
	p := rx.settings
	if p.Demo {
		return p, nil
	}
	if rx.phy == "" {
		return p, fmt.Errorf("RX1 недоступен")
	}
	mode, err := os.ReadFile(filepath.Join(rx.phy, gainModeAttr))
	if err != nil {
		return p, err
	}
	p.Mode = strings.TrimSpace(string(mode))
	raw, err := os.ReadFile(filepath.Join(rx.phy, gainDBAttr))
	if err != nil {
		return p, err
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return p, fmt.Errorf("Пустое значение усиления RX1")
	}
	db, err := strconv.ParseFloat(fields[0], 64)
	p.DB = int(db)
	return p, err
}
func (rx *receiver) set(mode string, db int) error {
	if rx.settings.Demo {
		rx.settings.Mode = mode
		rx.settings.DB = db
		return nil
	}
	if err := writeAttr(rx.phy, gainModeAttr, mode); err != nil {
		return err
	}
	if mode == "manual" {
		return writeAttr(rx.phy, gainDBAttr, strconv.Itoa(db))
	}
	return nil
}
func (rx *receiver) change(mode string, db int) (receiverSettings, error) {
	prev, err := rx.read()
	if err != nil {
		return prev, err
	}
	if prev.Mode == mode && (mode != "manual" || prev.DB == db) {
		return prev, nil
	}
	// While dragging a manual gain control the AD9361 mode does not change.
	if prev.Mode == "manual" && mode == "manual" && !prev.Demo {
		err = writeAttr(rx.phy, gainDBAttr, strconv.Itoa(db))
	} else {
		err = rx.set(mode, db)
	}
	if err == nil {
		var next receiverSettings
		next, err = rx.read()
		if err == nil && next.Mode == mode && (mode != "manual" || next.DB == db) {
			return next, nil
		}
		if err == nil {
			err = fmt.Errorf("RX1 не подтвердил заданное усиление")
		}
	}
	if e := rx.set(prev.Mode, prev.DB); e != nil {
		return prev, fmt.Errorf("%v. Не удалось восстановить RX1: %v", err, e)
	}
	return prev, err
}

func (rx *receiver) handle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode      string `json:"mode"`
		DB        *int   `json:"db"`
		Threshold *int   `json:"threshold"`
	}
	switch r.Method {
	case "GET":
	case "POST":
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF ||
			(body.Mode == "" && body.Threshold == nil) ||
			(body.Mode != "" && body.Mode != "slow_attack" && body.Mode != "fast_attack" && body.Mode != "manual") ||
			(body.Mode == "manual" && (body.DB == nil || *body.DB < -1 || *body.DB > 73)) ||
			(body.Threshold != nil && (*body.Threshold < 2 || *body.Threshold > 16)) {
			apiErr(w, 400, "Проверьте режим, усиление от −1 до 73 дБ и порог 2-16 дБ")
			return
		}
	default:
		apiErr(w, 405, "GET/POST only")
		return
	}
	rx.mu.Lock()
	defer rx.mu.Unlock()
	var info receiverSettings
	var err error
	if body.Mode != "" {
		db := rx.settings.DB
		if body.DB != nil {
			db = *body.DB
		}
		info, err = rx.change(body.Mode, db)
	} else {
		info, err = rx.read()
	}
	if err != nil {
		apiErr(w, 503, err.Error())
		return
	}
	if body.Threshold != nil {
		info.Threshold = *body.Threshold
	}
	rx.settings = info
	jsonReply(w, info)
}
