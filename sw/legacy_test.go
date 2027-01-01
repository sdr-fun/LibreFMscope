// Legacy AD936x filters are retained for 0.9.3 regression tests only.
package main

import (
	_ "embed"

	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

//go:embed filters/fm768k_dec4.ftr
var fmFIR []byte

//go:embed filters/fm768k_dec4_wide_legacy.ftr
var fmFIRWide []byte

const (
	defaultFS  = 2100000
	fallbackFS = 2400000
	narrowFS   = 768000
	firPreRate = 3072000
	defaultBW  = 500000
	scanBW     = 1500000
)

func checkReceiverAttrs(phy string) error {
	for _, name := range []string{rxSampleRateAttr, rxBandwidthAttr, rxLOAttr} {
		path := filepath.Join(phy, name)
		if _, err := os.ReadFile(path); err != nil {
			return fmt.Errorf("missing/unreadable AD936x IIO attribute %s: %w (run: ls -l %s)", name, err, path)
		}
	}
	return nil
}

// prepareNarrowFIR loads an embedded, verified 128-tap AD9361 filter.
// It must run while DMA/iio_readdev is stopped, before launching capture.
// TX FIR interpolation is paired with RX decimation because RX/TX rates
// are coupled by default on AD9361, but this does NOT activate RF TX.
func prepareNarrowFIR(phy string, profile string) (int, error) {
	config := fmFIRWide
	if profile == "selective" {
		config = fmFIR
	}
	if profile != "wide" && profile != "selective" {
		return 0, fmt.Errorf("unknown FIR profile %q", profile)
	}

	for _, a := range []string{"filter_fir_config", "in_voltage_filter_fir_en", "out_voltage_filter_fir_en"} {
		if _, err := os.ReadFile(filepath.Join(phy, a)); err != nil {
			return 0, fmt.Errorf("FIR attribute %s unavailable: %w", a, err)
		}
	}
	// A valid non-FIR rate allows us to disable previously enabled filters.
	if err := writeAttr(phy, rxSampleRateAttr, strconv.Itoa(firPreRate)); err != nil {
		return 0, fmt.Errorf("set 3.072 MSPS before FIR update: %w", err)
	}
	if err := writeFIRSwitch(phy, false); err != nil {
		return 0, fmt.Errorf("disable old FIR: %w", err)
	}
	if err := writeAttr(phy, "filter_fir_config", string(config)); err != nil {
		return 0, fmt.Errorf("upload 128-tap FIR: %w", err)
	}
	conf, err := os.ReadFile(filepath.Join(phy, "filter_fir_config"))
	if err != nil {
		return 0, fmt.Errorf("FIR readback: %w", err)
	}
	// ADI sysfs readback is a compact summary: FIR Rx: 128,4 Tx: 128,4.
	// Check it when the device provides the actual summary (not our test file).
	summary := strings.TrimSpace(string(conf))
	if strings.HasPrefix(summary, "FIR ") && (!strings.Contains(summary, "128,4") || !strings.Contains(summary, "Rx")) {
		return 0, fmt.Errorf("unexpected FIR readback: %q", summary)
	}
	if err := writeFIRSwitch(phy, true); err != nil {
		return 0, fmt.Errorf("enable RX/TX FIR: %w", err)
	}
	if err := writeAttr(phy, rxSampleRateAttr, strconv.Itoa(narrowFS)); err != nil {
		return 0, fmt.Errorf("set 768 kSPS with enabled FIR: %w", err)
	}
	actual, err := readIntAttr(phy, rxSampleRateAttr)
	if err != nil {
		return 0, err
	}
	if actual < 760000 || actual > 776000 {
		return 0, fmt.Errorf("FIR output sample rate mismatch: %d Hz (expected ~768000)", actual)
	}
	rxOn, err := readIntAttr(phy, "in_voltage_filter_fir_en")
	if err != nil || rxOn != 1 {
		return 0, fmt.Errorf("RX FIR not enabled after write: read=%d err=%v", rxOn, err)
	}
	txOn, err := readIntAttr(phy, "out_voltage_filter_fir_en")
	if err != nil || txOn != 1 {
		return 0, fmt.Errorf("TX FIR not enabled after write: read=%d err=%v", txOn, err)
	}
	summaryShort := strings.SplitN(summary, "\n", 2)[0]
	log.Printf("AD936x FIR %s: %s, RX %.3f kSPS", profile, summaryShort, float64(actual)/1000)
	for _, name := range []string{"rx_path_rates", "tx_path_rates"} {
		if rates, err := os.ReadFile(filepath.Join(phy, name)); err == nil {
			log.Printf("%s = %s", name, strings.TrimSpace(string(rates)))
		}
	}
	return actual, nil
}
func writeFIRSwitch(phy string, on bool) error {
	val := "0"
	if on {
		val = "1"
	}
	// Combined write is important with coupled RX/TX rates.
	if _, err := os.Stat(filepath.Join(phy, "in_out_voltage_filter_fir_en")); err == nil {
		return writeAttr(phy, "in_out_voltage_filter_fir_en", val)
	}
	// Older drivers may expose only the separate switches.
	if err := writeAttr(phy, "out_voltage_filter_fir_en", val); err != nil {
		return err
	}
	return writeAttr(phy, "in_voltage_filter_fir_en", val)
}
func rollbackWideband(phy string) error {
	// Best effort rollback to a known non-FIR receive configuration.
	// Keep LO untouched so current station frequency isn't lost.
	var errorsList []string
	if err := writeAttr(phy, rxSampleRateAttr, strconv.Itoa(firPreRate)); err != nil {
		errorsList = append(errorsList, err.Error())
	}
	if err := writeFIRSwitch(phy, false); err != nil {
		errorsList = append(errorsList, err.Error())
	}
	if err := writeAttr(phy, rxSampleRateAttr, strconv.Itoa(defaultFS)); err != nil {
		errorsList = append(errorsList, err.Error())
	}
	if err := writeAttr(phy, rxBandwidthAttr, strconv.Itoa(defaultBW)); err != nil {
		errorsList = append(errorsList, err.Error())
	}
	if len(errorsList) > 0 {
		return fmt.Errorf("rollback issues: %s", strings.Join(errorsList, "; "))
	}
	return nil
}
func setReceiverDefaults(s *State, fs, bandwidth int, useFIR bool) error {
	if err := checkReceiverAttrs(s.phy); err != nil {
		return err
	}
	var actual int
	var err error
	if useFIR {
		if s.firProfile == "" {
			s.firProfile = "wide"
		}
		if fs != narrowFS {
			return fmt.Errorf("768-kSPS FIR profile requires -fs %d; got %d", narrowFS, fs)
		}
		actual, err = prepareNarrowFIR(s.phy, s.firProfile)
		if err != nil {
			rb := rollbackWideband(s.phy)
			return fmt.Errorf("load FM FIR: %w (rollback: %v). Run with -fir=false -fs=2100000 or disable via recovery script", err, rb)
		}
		s.firEnabled = true
		s.firStatus = "RX/TX DEC/INT 4 · 128 taps · " + s.firProfile + " (" + map[string]string{"wide": "±190 kHz", "selective": "±135 kHz"}[s.firProfile] + ")"
	} else {
		// Ensure a previously enabled low-rate FIR does not affect wide mode.
		if _, err = os.Stat(filepath.Join(s.phy, "in_voltage_filter_fir_en")); err == nil {
			enabled, e := readIntAttr(s.phy, "in_voltage_filter_fir_en")
			if e == nil && enabled != 0 {
				if err = rollbackWideband(s.phy); err != nil {
					return fmt.Errorf("disable old FIR: %w", err)
				}
			}
		}
		if err = writeAttr(s.phy, rxSampleRateAttr, strconv.Itoa(fs)); err != nil {
			if fs != defaultFS {
				return err
			}
			log.Printf("NOTE: %d SPS rejected, trying %d SPS: %v", fs, fallbackFS, err)
			if err2 := writeAttr(s.phy, rxSampleRateAttr, strconv.Itoa(fallbackFS)); err2 != nil {
				return fmt.Errorf("sample rate %d and fallback %d failed: %v; %w", fs, fallbackFS, err, err2)
			}
		}
		actual, err = readIntAttr(s.phy, rxSampleRateAttr)
		if err != nil {
			return err
		}
		s.firStatus = "off"
	}
	if err := writeAttr(s.phy, rxBandwidthAttr, strconv.Itoa(bandwidth)); err != nil {
		return err
	}
	s.sampleRate = actual
	s.rxBandwidth = bandwidth
	s.dsp = NewDSP(float64(actual))
	log.Printf("AD936x configured: sample rate %d Hz, RX bandwidth %d Hz, FIR=%v", actual, bandwidth, s.firEnabled)
	return nil
}
