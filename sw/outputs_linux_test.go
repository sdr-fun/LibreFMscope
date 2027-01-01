package main

import (
	"os"
	"testing"
	"time"
)

// Only in tests/arm.py, with QEMU -nic none. Never announce test sources on a real LAN.
func TestGuestThreeOutputs(t *testing.T) {
	if os.Getenv("ISOLATED_GUEST") != "1" {
		t.Skip("isolated QEMU only")
	}
	dir := t.TempDir()
	rec := newRecorder(dir)
	b := newOutputBank(NewAudioHub(), rec, true, dir)
	defer b.shutdown()
	for _, o := range b.items {
		cfg := o.cfg
		cfg.Enabled = true
		if e := o.apply(cfg); e != nil {
			t.Fatal(e)
		}
	}
	b.refresh()
	if len(b.listing.Load().sources) != 3 {
		t.Fatal("incomplete listing")
	}
	var dc, de [2]float64
	var words [4096]uint32
	for i := range words {
		words[i] = 0x12340000
	}
	for i := 0; i < 32; i++ {
		b.items[0].hub.publish(make([]byte, 4096))
		rec.audio(words[:], &dc, &de)
		time.Sleep(time.Millisecond * 12)
	}
	time.Sleep(time.Second)
	for _, o := range b.items {
		r := o.running
		t.Log(o.index, r.packets.Load(), r.mediaErr.Load(), r.errors.Load())
		if r.failed.Load() || r.packets.Load() == 0 || r.mediaErr.Load() > 0 {
			t.Fatal("RTP worker", o.index)
		}
	}
}
