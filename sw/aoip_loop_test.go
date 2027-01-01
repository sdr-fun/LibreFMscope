package main

import (
	"encoding/binary"
	"net"
	"os"
	"strconv"
	"testing"
	"time"
)

// This optional real-time test uses only ephemeral loopback ports. It can
// coexist with a production TX. No SAP or Livewire ads leave the test.
func TestAoIPLoopback(t *testing.T) {
	seconds, _ := strconv.Atoi(os.Getenv("SCOPE_TX_SECONDS"))
	if seconds < 1 || seconds > 900 {
		t.Skip("Set SCOPE_TX_SECONDS for local timing check")
	}
	for _, ptime := range []int{5, 1} {
		t.Run(strconv.Itoa(ptime)+"ms", func(t *testing.T) {
			addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}
			rx, err := net.ListenUDP("udp4", addr)
			if err != nil {
				t.Fatal(err)
			}
			defer rx.Close()
			tx, err := net.DialUDP("udp4", addr, rx.LocalAddr().(*net.UDPAddr))
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Close()
			r := &audioRun{media: tx, in: make(chan []byte, 48), stop: make(chan struct{}), done: make(chan struct{}), cfg: outputConfig{true, 9126, "Loopback", ptime}}
			const frames = 256
			block := make([]byte, 0, frames*4)
			for i := 0; i < frames; i++ {
				block = binary.LittleEndian.AppendUint16(block, 12000)
				block = binary.LittleEndian.AppendUint16(block, 65536-3500)
			}
			for i := 0; i < pcmPrefill/frames; i++ {
				r.in <- block
			}
			// Pause only the synthetic producer, never the active receiver.
			// The production reader sees a similar burst after a scheduling pause.
			stall := os.Getenv("SCOPE_TX_STALL") == "1"
			go func() {
				// Refill in blocks of 256 frames when the clock advances, preserving
				// long-term rate even if the test data producer wakes up late.
				start := time.Now()
				tick := time.NewTicker(4 * time.Millisecond)
				defer tick.Stop()
				count := 0
				for {
					select {
					case <-r.stop:
						return
					case <-tick.C:
						elapsed := time.Since(start)
						if stall && elapsed >= 3*time.Second && elapsed%(3*time.Second) < 60*time.Millisecond {
							continue
						}
						for want := int(elapsed / (4 * time.Millisecond)); count < want; count++ {
							select {
							case r.in <- block:
							case <-r.stop:
								return
							}
						}
					}
				}
			}()
			engine, err := startMediaClock(tx, ptime)
			if err != nil {
				close(r.stop)
				t.Fatal(err)
			}
			go func() {
				defer close(r.done)
				engine.serve(r, func(time.Time, *streamID) {})
			}()
			defer func() { close(r.stop); <-r.done }()
			var seq uint16
			var ts, ssrc uint32
			var msg [1600]byte
			var prev time.Time
			var worst time.Duration
			var hist [41]int
			start := time.Now()
			end := start.Add(time.Duration(seconds) * time.Second)
			rx.SetReadDeadline(end.Add(time.Second))
			count, discontinuities, empty := 0, 0, 0
			for time.Now().Before(end) {
				n, _, err := rx.ReadFromUDP(msg[:])
				now := time.Now()
				if err != nil {
					t.Fatal(err)
				}
				if n != 12+ptime*288 || msg[0] != 128 || msg[1]&127 != 96 {
					t.Fatal("payload", n)
				}
				a, b, c := binary.BigEndian.Uint16(msg[2:]), binary.BigEndian.Uint32(msg[4:]), binary.BigEndian.Uint32(msg[8:])
				if count > 0 {
					if seq+1 != a || ts+uint32(48*ptime) != b || ssrc != c {
						discontinuities++
					}
					gap := now.Sub(prev)
					hist[min(len(hist)-1, int(gap.Microseconds()/250))]++
					worst = max(worst, gap)
				}
				seq, ts, ssrc = a, b, c
				prev = now
				l, rgt := int16(binary.BigEndian.Uint16(msg[n-6:])), int16(binary.BigEndian.Uint16(msg[n-3:]))
				if l < 11998 || l > 12001 || rgt < -3502 || rgt > -3499 {
					if count*ptime > 80 {
						empty++
					}
				}
				count++
			}
			p99, total := 0, 0
			for i, n := range hist {
				total += n
				if total >= count*99/100 {
					p99 = (i + 1) * 250
					break
				}
			}
			t.Logf("60 ms producer stalls: %t, input drops %d, underflow %d, overflow %d", stall, r.queueLost.Load(), r.underflows.Load(), r.overflows.Load())
			t.Logf("ptime %d ms · packets %d · discontinuity %d · underflow %d · invalid audio %d · late %d · resync %d · worst delay %d us · recent p99 send %d us · p99 spacing < %d us · max spacing %v · depth %d ms", ptime, count, discontinuities, r.gaps.Load(), empty, r.late.Load(), r.resyncs.Load(), r.worst.Load(), r.delay99.Load(), p99, worst, r.buffer.Load())
			if discontinuities > 0 || r.gaps.Load()+r.queueLost.Load() != 0 || empty > 0 || r.errors.Load()+r.mediaErr.Load() != 0 || count < seconds*990/ptime {
				t.Error("stream integrity")
			}
		})
	}
}
