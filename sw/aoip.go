package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// One independently paced sender per FPGA demodulator.
// Changes to name, channel or packet time withdraw the previous SAP session.
type audioOutput struct {
	bank      *outputBank
	index     int
	mu        sync.Mutex
	hub       *AudioHub
	path      string
	available bool
	cfg       outputConfig
	running   *audioRun
	issue     string
}
type audioRun struct {
	bank                                                  *outputBank
	index                                                 int
	underflows, overflows                                 atomic.Uint64
	engine                                                *mediaEngine
	failed                                                atomic.Bool
	mediaErr, delay99                                     atomic.Uint64
	buffer                                                atomic.Int32
	pcm                                                   atomic.Bool
	worst, resyncs                                        atomic.Uint64
	cfg                                                   outputConfig
	ip                                                    net.IP
	media, control, meta                                  *net.UDPConn
	sdp                                                   []byte
	in                                                    chan []byte
	stop, done                                            chan struct{}
	packets, gaps, late, errors, announcements, queueLost atomic.Uint64
}

func newOutput(h *AudioHub, enabled bool, dir string) *audioOutput {
	return loadOutput(h, enabled, dir, nil, 0)
}
func loadOutput(h *AudioHub, enabled bool, dir string, bank *outputBank, index int) *audioOutput {
	suffix := []string{"", "-A", "-B"}[index]
	o := &audioOutput{hub: h, available: enabled, path: filepath.Join(dir, "aoip"+suffix+".json"), cfg: outputConfig{Channel: 9126 + index, Name: "LibreFMscope" + suffix, Ptime: 5}, bank: bank, index: index}
	if !enabled {
		return o
	}
	if raw, e := os.ReadFile(o.path); e == nil {
		var saved outputConfig
		if json.Unmarshal(raw, &saved) == nil && saved.valid() {
			o.cfg = saved
			if saved.Enabled {
				if bank != nil && bank.duplicate(index, saved.Channel) {
					o.issue = "Channel already in use"
					o.cfg.Enabled = false
					return o
				}
				if err := o.start(); err != nil {
					o.issue = err.Error()
					log.Print(err)
				}
			}
		}
	}
	return o
}

func outputSocket(ip net.IP, port int) (*net.UDPConn, error) {
	c, e := listenSender(&net.UDPAddr{IP: ip, Port: port})
	if e != nil {
		return nil, e
	}
	if e = configureOutput(c, port != 0); e != nil {
		c.Close()
		return nil, e
	}
	return c, nil
}
func (o *audioOutput) start() error {
	_, addr := ethernet()
	if addr == nil {
		return errors.New("Waiting for Ethernet IPv4")
	}
	r := &audioRun{bank: o.bank, index: o.index, cfg: o.cfg, ip: addr.IP.To4(), in: make(chan []byte, 48), stop: make(chan struct{}), done: make(chan struct{})}
	r.sdp = r.cfg.sdp(r.ip, 1+(rand.Uint64()>>2))
	var e error
	r.media, e = dialSender(&net.UDPAddr{IP: r.ip, Port: 5004}, &net.UDPAddr{IP: r.cfg.group(), Port: 5004})
	if e != nil {
		return e
	}
	if e = configureOutput(r.media, true); e != nil {
		r.media.Close()
		return e
	}
	if r.control, e = outputSocket(r.ip, 5005); e != nil {
		r.media.Close()
		return e
	}
	if r.meta, e = outputSocket(r.ip, 0); e != nil {
		r.media.Close()
		r.control.Close()
		return e
	}
	r.engine, e = startMediaClock(r.media, r.cfg.Ptime)
	if e != nil {
		r.media.Close()
		r.control.Close()
		r.meta.Close()
		return e
	}
	o.running = r
	o.hub.mu.Lock()
	o.hub.output = r
	o.hub.mu.Unlock()
	go r.send()
	return nil
}

// Preserve the channel, but withdraw and re-announce the stream when
// the DHCP client changes the source address.
func (o *audioOutput) rebind(ip net.IP) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.available || !o.cfg.Enabled || (o.running != nil && o.running.ip.Equal(ip)) {
		return
	}
	o.stop()
	o.issue = ""
	if err := o.start(); err != nil {
		o.issue = err.Error()
	}
}
func (o *audioOutput) stop() {
	if r := o.running; r != nil {
		o.hub.mu.Lock()
		o.hub.output = nil
		o.hub.mu.Unlock()
		close(r.stop)
		<-r.done
		o.running = nil
	}
}
func (o *audioOutput) shutdown() { o.mu.Lock(); defer o.mu.Unlock(); o.stop() }

func (o *audioOutput) apply(cfg outputConfig) error {
	old := o.cfg
	if cfg == old && (o.running != nil) == cfg.Enabled && o.issue == "" && (o.running == nil || !o.running.failed.Load()) {
		return nil
	}
	o.stop()
	o.cfg = cfg
	o.issue = ""
	var e error
	if cfg.Enabled {
		e = o.start()
	}
	if e == nil {
		data, _ := json.Marshal(cfg)
		if e = os.MkdirAll(filepath.Dir(o.path), 0755); e == nil {
			e = storeFile(o.path, data, false)
		}
	}
	if e != nil {
		o.stop()
		o.cfg = old
		if old.Enabled {
			if err := o.start(); err != nil {
				o.issue = err.Error()
			}
		}
	}
	return e
}
func (o *audioOutput) handle(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if r.URL.Path == "/api/aoip.sdp" && r.Method == "GET" {
		if o.running == nil || o.running.failed.Load() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/sdp")
		w.Header().Set("Content-Disposition", "attachment; filename=LibreFMscope.sdp")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(o.running.sdp)
		return
	}
	switch r.Method {
	case "POST":
		if !o.available {
			apiErr(w, 409, "Выход RX1 недоступен")
			return
		}
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || (r.Header.Get("Origin") != "" && validateWebSocketOrigin(r) != nil) {
			apiErr(w, 403, "HTTP 403")
			return
		}
		var cfg outputConfig
		b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
		if e != nil || json.Unmarshal(b, &cfg) != nil || !cfg.valid() {
			apiErr(w, 400, "Проверьте канал, имя и профиль")
			return
		}
		if cfg.Enabled && o.bank != nil && o.bank.duplicate(o.index, cfg.Channel) {
			apiErr(w, 409, "Channel already in use")
			return
		}
		if e = o.apply(cfg); e != nil {
			apiErr(w, 409, e.Error())
			return
		}
	case "GET":
	default:
		apiErr(w, 405, "GET / POST")
		return
	}
	v := map[string]any{"config": o.cfg, "available": o.available, "running": o.running != nil, "error": o.issue, "group": o.cfg.group().String()}
	if s := o.running; s != nil {
		v["packets"] = s.packets.Load()
		v["buffer_ms"] = s.buffer.Load()
		v["pcm"] = s.pcm.Load()
		v["worst_us"] = s.worst.Load()
		v["resyncs"] = s.resyncs.Load()
		v["underflows"] = s.underflows.Load()
		v["overflows"] = s.overflows.Load()
		v["queue_lost"] = s.queueLost.Load()
		v["gaps"] = s.gaps.Load() + s.queueLost.Load()
		v["late"] = s.late.Load()
		v["errors"] = s.errors.Load() + s.mediaErr.Load()
		v["p99_us"] = s.delay99.Load()
		if s.failed.Load() {
			v["running"] = false
			v["error"] = "RTP stopped"
		}
		v["announcements"] = s.announcements.Load()
	}
	jsonReply(w, v)
}

func (r *audioRun) write(c *net.UDPConn, b []byte, addr *net.UDPAddr) bool {
	if _, err := c.WriteToUDP(b, addr); err != nil {
		r.errors.Add(1)
		return false
	}
	return true
}
func (r *audioRun) sap(withdraw bool) {
	msg := sapMessage(r.ip, r.sdp, withdraw)
	for _, group := range []string{"224.2.127.254", "239.255.255.255", "239.195.255.255"} {
		if r.write(r.meta, msg, &net.UDPAddr{IP: net.ParseIP(group), Port: 9875}) {
			r.announcements.Add(1)
		}
	}
}

func (r *audioRun) send() {
	defer close(r.done)
	defer r.media.Close()
	defer r.control.Close()
	defer r.meta.Close()
	defer r.sap(true)
	c := r.cfg
	dst := &net.UDPAddr{IP: c.group(), Port: 5004}
	control := &net.UDPAddr{IP: dst.IP, Port: 5005}
	adv := &net.UDPAddr{IP: net.IPv4(239, 192, 255, 3), Port: 4001}
	version, seq := rand.Uint32(), rand.Uint32()
	var metaAt, sapAt time.Time
	bursts := 2
	r.engine.serve(r, func(now time.Time, id *streamID) {
		if !now.Before(metaAt) {
			if c.Ptime == 5 {
				seq++
				var ad []byte
				if r.bank == nil {
					ad = c.livewire(r.ip, seq, version)
				} else if listing := r.bank.listing.Load(); listing != nil && listing.leader == r.index {
					ad = livewireSources(listing.sources, r.ip, r.bank.sequence.Add(1), listing.version)
				}
				if len(ad) != 0 && r.write(r.meta, ad, adv) {
					r.announcements.Add(1)
				}
			}
			r.write(r.control, id.report(stationTime(now)), control)
			metaAt = now.Add(5 * time.Second)
		}
		if !now.Before(sapAt) {
			r.sap(false)
			if bursts > 0 {
				bursts--
				sapAt = now.Add(5 * time.Second)
			} else {
				sapAt = now.Add(time.Duration(200+rand.IntN(201)) * time.Second)
			}
		}
	})
}
