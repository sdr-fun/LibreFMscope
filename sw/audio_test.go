package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAudioPCMSamplesAndRate(t *testing.T) {
	for _, tc := range []struct{ fs, rate float64 }{{768000, 64000}, {240000, 60000}, {2100000, 2100000.0 / 9 / 4}} {
		p := NewDSP(tc.fs)
		if math.Abs(p.AudioSampleRate()-tc.rate) > 0.001 {
			t.Fatalf("fs %.0f: audio rate %.3f want %.3f", tc.fs, p.AudioSampleRate(), tc.rate)
		}
	}
	pcm := []byte{}
	encodePCM16(&pcm, 2)
	encodePCM16(&pcm, -2)
	encodePCM16(&pcm, 0.25)
	if len(pcm) != 6 || int16(binary.LittleEndian.Uint16(pcm)) != 32767 || int16(binary.LittleEndian.Uint16(pcm[2:])) != -32767 || int16(binary.LittleEndian.Uint16(pcm[4:])) < 8000 {
		t.Fatalf("PCM encoder: %v", pcm)
	}
}

func TestAudioWebSocketAndOrigin(t *testing.T) {
	hub := NewAudioHub()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hub.serveHTTP(w, r, 32000) }))
	defer server.Close()
	resp, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing Origin: %d", resp.StatusCode)
	}
	host := strings.TrimPrefix(server.URL, "http://")
	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 16))
	fmt.Fprintf(conn, "GET /api/audio HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %s\r\n\r\n", host, server.URL, key)
	br := bufio.NewReader(conn)
	first, _ := br.ReadString('\n')
	if !strings.Contains(first, "101 Switching Protocols") {
		t.Fatalf("response: %s", first)
	}
	for {
		line, e := br.ReadString('\n')
		if e != nil {
			t.Fatal(e)
		}
		if line == "\r\n" {
			break
		}
	}
	op, body := readServerFrame(t, br)
	if op != 1 {
		t.Fatalf("first frame opcode %d", op)
	}
	var format struct {
		SampleRate int `json:"sample_rate"`
		Channels   int `json:"channels"`
	}
	if e := json.Unmarshal(body, &format); e != nil {
		t.Fatal(e)
	}
	if format.SampleRate != 32000 || format.Channels != 2 {
		t.Fatalf("format: %+v", format)
	}
	hub.publish([]byte{42, 0, 43, 0})
	op, body = readServerFrame(t, br)
	if op != 2 || !bytes.Equal(body, []byte{42, 0, 43, 0}) {
		t.Fatalf("PCM frame: opcode=%d data=%v", op, body)
	}
}

func readServerFrame(t *testing.T, br *bufio.Reader) (byte, []byte) {
	t.Helper()
	var head [2]byte
	if _, err := io.ReadFull(br, head[:]); err != nil {
		t.Fatal(err)
	}
	if head[1]&128 != 0 {
		t.Fatal("server must not mask")
	}
	size := int(head[1] & 127)
	if size == 126 {
		var n [2]byte
		if _, err := io.ReadFull(br, n[:]); err != nil {
			t.Fatal(err)
		}
		size = int(binary.BigEndian.Uint16(n[:]))
	}
	if size == 127 {
		t.Fatal("unexpected large server frame")
	}
	p := make([]byte, size)
	if _, err := io.ReadFull(br, p); err != nil {
		t.Fatal(err)
	}
	return head[0] & 15, p
}

func TestCapturedWAVPreservesDistinctChannels(t *testing.T) {
	hub := NewAudioHub()
	done := make(chan []byte, 1)
	errors := make(chan error, 1)
	go func() {
		wav, e := hub.recordWAV(context.Background(), 2, 32000)
		if e != nil {
			errors <- e
			return
		}
		done <- wav
	}()
	deadline := time.Now().Add(time.Second)
	for {
		hub.mu.RLock()
		n := len(hub.recorders)
		hub.mu.RUnlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("recorder did not subscribe")
		}
		time.Sleep(time.Millisecond)
	}
	// Distinct left/right PCM values for 0.6 s; the recording lasts 2 s.
	chunk := make([]byte, 320*4)
	for i := 0; i < 320; i++ {
		binary.LittleEndian.PutUint16(chunk[4*i:], 10000)
		binary.LittleEndian.PutUint16(chunk[4*i+2:], uint16(0xd8f1))
	}
	for i := 0; i < 60; i++ {
		hub.publish(chunk)
		time.Sleep(9 * time.Millisecond)
	}
	select {
	case e := <-errors:
		t.Fatal(e)
	case wav := <-done:
		if len(wav) < 44+32000 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
			t.Fatalf("bad WAV length=%d", len(wav))
		}
		if rate := binary.LittleEndian.Uint32(wav[24:28]); rate != 32000 {
			t.Fatalf("rate %d", rate)
		}
		if ch := binary.LittleEndian.Uint16(wav[22:24]); ch != 2 {
			t.Fatalf("channels %d", ch)
		}
		left := int16(binary.LittleEndian.Uint16(wav[44:46]))
		right := int16(binary.LittleEndian.Uint16(wav[46:48]))
		if left != 10000 || right != -9999 {
			t.Fatalf("channels merged? %d, %d", left, right)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("WAV capture timeout")
	}
}
