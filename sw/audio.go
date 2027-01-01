package main

// A dependency-free binary WebSocket PCM stream for listening in the LAN.
// The frames are interleaved signed 16-bit little-endian L/R audio, with
// a JSON format message sent once per connection. No lossy encoder or
// external audio utility is required on the ARMv7 board.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxAudioListeners = 4

type AudioHub struct {
	output    *audioRun
	mu        sync.RWMutex
	listeners map[*audioListener]struct{}
	recorders map[chan []byte]struct{}
}

type audioListener struct {
	hub    *AudioHub
	conn   net.Conn
	reader *bufio.Reader
	queue  chan []byte
	done   chan struct{}
	once   sync.Once
}

func NewAudioHub() *AudioHub {
	return &AudioHub{listeners: make(map[*audioListener]struct{}), recorders: make(map[chan []byte]struct{})}
}

func (h *AudioHub) publish(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if r := h.output; r != nil {
		select {
		case r.in <- chunk:
		default:
			r.queueLost.Add(1)
		}
	}
	for ch := range h.recorders {
		select {
		case ch <- chunk:
		default:
			// Avoid blocking SDR acquisition if a slow WAV downloader falls behind.
		}
	}
	for c := range h.listeners {
		select {
		case c.queue <- chunk:
		default:
			// On a congested browser, drop stale audio rather than increase latency
			// or block DSP/iio_readdev. The browser will play silence on underrun.
			select {
			case <-c.queue:
			default:
			}
			select {
			case c.queue <- chunk:
			default:
			}
		}
	}
}

// flush discards queued PCM from the previous station without disconnecting
// listeners. New audio will arrive as soon as the receiver has settled.
func (h *AudioHub) flush() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r := h.output; r != nil {
		for len(r.in) > 0 {
			select {
			case <-r.in:
			default:
			}
		}
		r.in <- nil
	}
	for c := range h.listeners {
		for {
			select {
			case <-c.queue:
			default:
				goto nextListener
			}
		}
	nextListener:
	}
}

func (h *AudioHub) count() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.listeners)
}

func (c *audioListener) close() {
	c.once.Do(func() {
		close(c.done)
		c.hub.mu.Lock()
		delete(c.hub.listeners, c)
		c.hub.mu.Unlock()
		_ = c.conn.Close()
	})
}

func validateWebSocketOrigin(r *http.Request) error {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return errors.New("browser Origin header required")
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, r.Host) {
		return errors.New("WebSocket Origin must match this monitor's address")
	}
	return nil
}

func (h *AudioHub) serveHTTP(w http.ResponseWriter, r *http.Request, sampleRate float64) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	if err := validateWebSocketOrigin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || !strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade") || r.Header.Get("Sec-WebSocket-Version") != "13" {
		http.Error(w, "WebSocket version 13 required", http.StatusBadRequest)
		return
	}
	rawKey, err := base64.StdEncoding.DecodeString(r.Header.Get("Sec-WebSocket-Key"))
	if err != nil || len(rawKey) != 16 {
		http.Error(w, "bad WebSocket key", http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	if len(h.listeners) >= maxAudioListeners {
		h.mu.Unlock()
		http.Error(w, "too many audio listeners", http.StatusTooManyRequests)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		h.mu.Unlock()
		http.Error(w, "WebSocket unsupported", 500)
		return
	}
	conn, brw, err := hijacker.Hijack()
	if err != nil {
		h.mu.Unlock()
		return
	}
	c := &audioListener{hub: h, conn: conn, reader: brw.Reader, queue: make(chan []byte, 12), done: make(chan struct{})}
	h.listeners[c] = struct{}{}
	h.mu.Unlock()
	guidKey := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key")) + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	digest := sha1.Sum([]byte(guidKey))
	accept := base64.StdEncoding.EncodeToString(digest[:])
	_, err = fmt.Fprintf(brw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept)
	if err == nil {
		err = brw.Flush()
	}
	if err != nil {
		c.close()
		return
	}

	go func() {
		defer c.close()
		if err := c.sendJSON(map[string]any{"type": "format", "sample_rate": sampleRate, "channels": 2, "codec": "pcm_s16le", "deemphasis_us": 50}); err != nil {
			return
		}
		ticker := time.NewTicker(12 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-c.done:
				return
			case chunk := <-c.queue:
				if err := c.writeFrame(2, chunk); err != nil {
					return
				}
			case <-ticker.C:
				if err := c.writeFrame(9, []byte("ping")); err != nil {
					return
				}
			}
		}
	}()
	// A browser automatically replies to server Ping frames with masked Pong.
	// Read control frames to detect disconnect and avoid orphaned listeners.
	go func() {
		defer c.close()
		for {
			opcode, err := c.readFrame()
			if err != nil || opcode == 8 {
				return
			}
		}
	}()
}

func (c *audioListener) sendJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.writeFrame(1, b)
}

func (c *audioListener) writeFrame(opcode byte, payload []byte) error {
	if err := c.conn.SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return err
	}
	header := []byte{0x80 | opcode, 0}
	n := len(payload)
	switch {
	case n <= 125:
		header[1] = byte(n)
	case n <= 65535:
		header[1] = 126
		header = append(header, byte(n>>8), byte(n))
	default:
		header[1] = 127
		v := uint64(n)
		for i := 7; i >= 0; i-- {
			header = append(header, byte(v>>(8*i)))
		}
	}
	if _, err := c.conn.Write(header); err != nil {
		return err
	}
	for len(payload) > 0 {
		n, err := c.conn.Write(payload)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		payload = payload[n:]
	}
	return nil
}

func (c *audioListener) readFrame() (byte, error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(c.reader, head); err != nil {
		return 0, err
	}
	if head[0]&0x70 != 0 {
		return 0, errors.New("WebSocket extensions unsupported")
	}
	if head[1]&0x80 == 0 {
		return 0, errors.New("unmasked client frame")
	}
	size := uint64(head[1] & 0x7f)
	if size == 126 {
		var b [2]byte
		if _, err := io.ReadFull(c.reader, b[:]); err != nil {
			return 0, err
		}
		size = uint64(binary.BigEndian.Uint16(b[:]))
	}
	if size == 127 {
		var b [8]byte
		if _, err := io.ReadFull(c.reader, b[:]); err != nil {
			return 0, err
		}
		size = binary.BigEndian.Uint64(b[:])
	}
	if size > 2048 {
		return 0, errors.New("oversized client frame")
	}
	var mask [4]byte
	if _, err := io.ReadFull(c.reader, mask[:]); err != nil {
		return 0, err
	}
	p := make([]byte, int(size))
	if _, err := io.ReadFull(c.reader, p); err != nil {
		return 0, err
	}
	for i := range p {
		p[i] ^= mask[i&3]
	}
	return head[0] & 0x0f, nil
}

// recordWAV captures the same 2-channel PCM stream that is sent to the
// browser. It does not re-demodulate, resample or merge stereo channels;
// this makes WAV an independent diagnostic for browser playback issues.
func (h *AudioHub) recordWAV(ctx context.Context, seconds int, sampleRate float64) ([]byte, error) {
	if seconds < 2 || seconds > 10 || sampleRate < 8000 || sampleRate > 100000 {
		return nil, errors.New("invalid WAV capture parameters")
	}
	ch := make(chan []byte, 64)
	h.mu.Lock()
	if len(h.recorders) >= 2 {
		h.mu.Unlock()
		return nil, errors.New("too many simultaneous WAV captures")
	}
	h.recorders[ch] = struct{}{}
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.recorders, ch); h.mu.Unlock() }()
	timer := time.NewTimer(time.Duration(seconds) * time.Second)
	defer timer.Stop()
	var pcm bytes.Buffer
	maxBytes := int(math.Ceil(sampleRate)) * 4 * (seconds + 1)
loop:
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			break loop
		case block := <-ch:
			if pcm.Len()+len(block) > maxBytes {
				break loop
			}
			pcm.Write(block)
		}
	}
	data := pcm.Bytes()
	data = data[:len(data)/4*4]
	if len(data) < 4*int(sampleRate)/4 {
		return nil, errors.New("not enough audio captured; check I/Q stream")
	}
	wav := make([]byte, 44+len(data))
	copy(wav[:4], "RIFF")
	binary.LittleEndian.PutUint32(wav[4:8], uint32(len(wav)-8))
	copy(wav[8:12], "WAVE")
	copy(wav[12:16], "fmt ")
	binary.LittleEndian.PutUint32(wav[16:20], 16)
	binary.LittleEndian.PutUint16(wav[20:22], 1)
	binary.LittleEndian.PutUint16(wav[22:24], 2)
	rate := uint32(math.Round(sampleRate))
	binary.LittleEndian.PutUint32(wav[24:28], rate)
	binary.LittleEndian.PutUint32(wav[28:32], rate*4)
	binary.LittleEndian.PutUint16(wav[32:34], 4)
	binary.LittleEndian.PutUint16(wav[34:36], 16)
	copy(wav[36:40], "data")
	binary.LittleEndian.PutUint32(wav[40:44], uint32(len(data)))
	copy(wav[44:], data)
	return wav, nil
}

func (h *AudioHub) serveWAV(w http.ResponseWriter, r *http.Request, sampleRate float64) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	seconds := 6
	if raw := r.URL.Query().Get("seconds"); raw != "" {
		val, err := strconv.Atoi(raw)
		if err != nil || val < 2 || val > 10 {
			http.Error(w, "seconds must be 2..10", http.StatusBadRequest)
			return
		}
		seconds = val
	}
	pcm, err := h.recordWAV(r.Context(), seconds, sampleRate)
	if err != nil {
		http.Error(w, "WAV capture: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Content-Disposition", `attachment; filename="librefm-stereo.wav"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(pcm)))
	_, _ = w.Write(pcm)
}
