package main

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestTwoRecorders(t *testing.T) {
	dir := os.Getenv("MP3_TEST")
	if dir == "" {
		t.Skip("Set MP3_TEST for a scratch directory")
	}
	raw, e := os.ReadFile(os.Getenv("RTL_VECTORS") + "/samples.bin")
	if e != nil {
		t.Fatal(e)
	}
	a := newRecorder(dir)
	a.demo = true
	var dc, de [2]float64
	for k, f := range []float64{88.8, 107.9} {
		if e := a.start(k, f); e != nil {
			t.Fatal(e)
		}
	}
	time.Sleep(200 * time.Millisecond)
	words := make([]uint32, 4096)
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(raw[4*(8192+i):])
	}
	for k := 0; k < 200; k++ {
		a.audio(words, &dc, &de)
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond)
	a.shutdown()
	files, _ := filepath.Glob(dir + "/*/*.mp3")
	if len(files) != 2 {
		t.Fatalf("files %v, states %v", files, a.states)
	}
	for k, name := range files {
		info, e := os.Stat(name)
		if e != nil || info.Size() < 20000 || a.states[k].Dropped != 0 || a.states[k].Error != "" {
			t.Fatalf("archive %s %v", name, a.states[k])
		}
		if out, e := exec.Command("ffmpeg", "-v", "error", "-i", name, "-f", "null", "-").CombinedOutput(); e != nil || len(out) > 0 {
			t.Fatal(string(out), e)
		}
		t.Log(name, info.Size(), "bytes, MP3 decode OK")
	}
}
