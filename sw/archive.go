package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const reserve = 96 << 20
const segmentSeconds = 3600

// Existing cards keep their original, flat names. One directory per new
// session makes the same frequency safe to start again, even without an RTC.
var archiveName = regexp.MustCompile(`^[AB]_[0-9]{5}_[0-9]{6}_[0-9]{4}\.mp3$`)
var sessionName = regexp.MustCompile(`^([0-9]{8}-[0-9]{6}Z|no-clock)_[AB]_[0-9]{5}_[0-9]{1,10}$`)
var partName = regexp.MustCompile(`^[0-9]{4,8}\.mp3$`)

type recordState struct {
	Freq     float64
	Active   bool
	Stopping bool
	Error    string
	Dropped  uint64
	Seconds  int
}
type recordJob struct {
	folder string
	q      chan []byte
	stop   chan struct{}
	done   chan struct{}
	since  time.Time
}
type Recorder struct {
	feeds    [2]*AudioHub
	filters  [2]monoInterpolator
	settle   [2]time.Time
	tuning   string
	tuningMu sync.Mutex
	updating bool
	hw       *hardware
	mu       sync.Mutex
	dir      string
	jobs     [2]*recordJob
	states   [2]recordState
	demo     bool
}

func newRecorder(dir string) *Recorder {
	a := &Recorder{dir: dir, feeds: [2]*AudioHub{NewAudioHub(), NewAudioHub()}}
	a.states[0].Freq = 104.4
	a.states[1].Freq = 100.8
	return a
}
func (a *Recorder) lost() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, j := range a.jobs {
		if j != nil {
			a.states[k].Dropped++
		}
	}
}
func (a *Recorder) send(k int, buf []byte) {
	j := a.jobs[k]
	if j == nil || a.states[k].Stopping || time.Since(j.since) < 160*time.Millisecond {
		return
	}
	select {
	case j.q <- buf:
	default:
		a.states[k].Dropped++
	}
}
func (a *Recorder) audio(words []uint32, dc, de *[2]float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, j := range a.jobs {
		feed := a.feeds[k]
		send := feed != nil && feed.sending() && !time.Now().Before(a.settle[k])
		if !send {
			a.filters[k] = monoInterpolator{}
		}
		if j == nil && !send {
			dc[k] = 0
			de[k] = 0
			continue
		}
		buf := make([]byte, 0, len(words)/4)
		for n := 2 + k; n < len(words); n += 8 {
			x := float64(int16(words[n] >> 16))
			dc[k] += .003 * (x - dc[k])
			de[k] += .46473857 * (x - dc[k] - de[k])
			encodePCM16(&buf, de[k]/19200)
		}
		if send {
			feed.publish(a.filters[k].stereo(buf))
		}
		if j != nil {
			a.send(k, buf)
		}
	}
}
func (a *Recorder) demoPCM(pcm []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, j := range a.jobs {
		if j != nil {
			buf := make([]byte, 0, len(pcm)/4)
			for n := 2 * k; n+1 < len(pcm); n += 8 {
				buf = binary.LittleEndian.AppendUint16(buf, binary.LittleEndian.Uint16(pcm[n:]))
			}
			a.send(k, buf)
		}
	}
}
func (a *Recorder) stop(k int) *recordJob {
	a.mu.Lock()
	defer a.mu.Unlock()
	j := a.jobs[k]
	if j != nil && !a.states[k].Stopping {
		a.states[k].Stopping = true
		close(j.stop)
	}
	return j
}
func (a *Recorder) shutdown() {
	for k := 0; k < 2; k++ {
		if j := a.stop(k); j != nil {
			select {
			case <-j.done:
			case <-time.After(4 * time.Second):
			}
		}
	}
}
func (a *Recorder) start(k int, freq float64) error {
	if !validFreq(freq) {
		return errors.New("Допустимы 87,5-108 МГц")
	}
	if a.hw == nil && !a.demo {
		return errors.New("Нет сигнала ПЛИС")
	}
	if err := os.MkdirAll(a.dir, 0755); err != nil {
		return err
	}
	if freeSpace(a.dir) < reserve+(32<<20) {
		return errors.New("Мало места на карте")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return err
	}
	now := stationTime(time.Now()).UTC()
	stamp := "no-clock"
	if now.Year() >= 2024 && now.Year() < 2100 {
		stamp = now.Format("20060102-150405Z")
	}
	prefix := fmt.Sprintf("%s_%c_%05d_", stamp, 'A'+k, int(freq*100+.5))
	dir, err := os.MkdirTemp(a.dir, prefix)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.updating {
		_ = os.Remove(dir)
		return errors.New("Устанавливается обновление")
	}
	if a.jobs[k] != nil {
		_ = os.Remove(dir)
		return errors.New("Канал уже записывается")
	}
	if err := a.tuneLocked(k, freq); err != nil {
		_ = os.Remove(dir)
		return err
	}
	j := &recordJob{folder: filepath.Base(dir), q: make(chan []byte, 512), stop: make(chan struct{}), done: make(chan struct{}), since: time.Now()}
	a.jobs[k] = j
	a.states[k] = recordState{Freq: freq, Active: true}
	go a.encode(k, j)
	return nil
}
func (a *Recorder) encode(k int, j *recordJob) {
	var fail error
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		s := &a.states[k]
		s.Active = false
		s.Stopping = false
		if fail != nil {
			s.Error = fail.Error()
		}
		a.jobs[k] = nil
		close(j.done)
	}()
	// One long-lived process per channel. MP3 segments stay playable after a power cut.
	cmd := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-n", "-f", "s16le", "-ar", "32000", "-ac", "1", "-i", "pipe:0", "-c:a", "libmp3lame", "-compression_level", "3", "-b:a", "80k", "-threads", "1", "-f", "segment", "-segment_time", fmt.Sprint(segmentSeconds), "-reset_timestamps", "1", "%04d.mp3")
	cmd.Dir = filepath.Join(a.dir, j.folder)
	cmd.Stderr = os.Stderr
	wr, e := cmd.StdinPipe()
	if e != nil {
		fail = e
		return
	}
	if fail = cmd.Start(); fail != nil {
		wr.Close()
		return
	}
	timer := time.NewTicker(2 * time.Second)
	defer timer.Stop()
loop:
	for {
		select {
		case <-j.stop:
			// stop() disables producers while holding a.mu before closing this channel.
			for len(j.q) > 0 {
				if _, fail = wr.Write(<-j.q); fail != nil {
					break
				}
			}
			break loop
		case <-timer.C:
			if freeSpace(a.dir) < reserve {
				fail = errors.New("Запись остановлена, осталось менее 96 МиБ")
				break loop
			}
		case buf := <-j.q:
			if _, fail = wr.Write(buf); fail != nil {
				break loop
			}
		}
	}
	wr.Close()
	if e = cmd.Wait(); e != nil && fail == nil {
		fail = e
	}
}
func (a *Recorder) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var body struct {
			Channel int
			Tune    bool
			Freq    float64
			Active  bool
		}
		if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&body) != nil || body.Channel < 0 || body.Channel > 1 {
			apiErr(w, 400, "Неверный канал")
			return
		}
		if body.Tune {
			a.mu.Lock()
			err := a.tuneLocked(body.Channel, body.Freq)
			a.mu.Unlock()
			if err != nil {
				apiErr(w, 409, err.Error())
				return
			}
		} else if body.Active {
			if err := a.start(body.Channel, body.Freq); err != nil {
				apiErr(w, 409, err.Error())
				return
			}
		} else {
			a.stop(body.Channel)
		}
		if body.Tune || body.Active {
			if err := a.saveTuners(); err != nil {
				apiErr(w, 500, "Tuned but could not save frequency")
				return
			}
		}
		jsonReply(w, map[string]bool{"ok": true})
		return
	}
	if r.Method != "GET" {
		apiErr(w, 405, "GET / POST")
		return
	}
	a.mu.Lock()
	ch := a.states
	for k, j := range a.jobs {
		if j != nil {
			ch[k].Seconds = int(time.Since(j.since).Seconds())
		}
	}
	a.mu.Unlock()
	files := []string{}
	sizes := make(map[string]int64)
	locked := make(map[string]bool)
	add := func(name string, f os.DirEntry) {
		if info, err := f.Info(); err == nil && info.Mode().IsRegular() {
			files = append(files, name)
			sizes[name] = info.Size()
		}
	}
	// Never hold the audio producer lock across a card directory scan.
	list, _ := os.ReadDir(a.dir)
	for _, f := range list {
		name := f.Name()
		if archiveName.MatchString(name) {
			add(name, f)
		} else if f.IsDir() && sessionName.MatchString(name) {
			parts, _ := os.ReadDir(filepath.Join(a.dir, name))
			last := ""
			for _, p := range parts {
				if p.Type().IsRegular() && partName.MatchString(p.Name()) {
					add(name+"/"+p.Name(), p)
					if newerPart(p.Name(), last) {
						last = p.Name()
					}
				}
			}
			if last != "" && a.isWriting(name) {
				locked[name+"/"+last] = true
			}
		}
	}
	sort.Slice(files, func(i, j int) bool {
		l, x, _ := strings.Cut(files[i], "/")
		r, y, _ := strings.Cut(files[j], "/")
		if l == r {
			return newerPart(x, y)
		}
		if (x == "") != (y == "") {
			return x != ""
		}
		return l > r
	})
	jsonReply(w, map[string]any{"channels": ch, "files": files, "sizes": sizes, "locked": locked, "segment_seconds": segmentSeconds, "free": freeSpace(filepath.Dir(a.dir)), "demo": a.demo})
}

// FFmpeg numbers files in increasing order and closes each before opening
// its successor. %04d grows to five digits for sessions longer than 9999 h.
func newerPart(x, y string) bool { return len(x) > len(y) || (len(x) == len(y) && x > y) }

func (a *Recorder) isWriting(folder string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, job := range a.jobs {
		if job != nil && job.folder == folder {
			return true
		}
	}
	return false
}

// Only the two MP3 layouts above are part of the HTTP API. Never follow a
// link placed on a removable card, and never accept a directory as a file.
func (a *Recorder) lookup(name string) (string, string, bool) {
	dir, part, nested := strings.Cut(name, "/")
	if nested {
		if !sessionName.MatchString(dir) || !partName.MatchString(part) {
			return "", "", false
		}
		stat, err := os.Lstat(filepath.Join(a.dir, dir))
		if err != nil || !stat.IsDir() {
			return "", "", false
		}
	} else if !archiveName.MatchString(name) {
		return "", "", false
	}
	path := filepath.Join(a.dir, filepath.FromSlash(name))
	stat, err := os.Lstat(path)
	if err != nil || !stat.Mode().IsRegular() {
		return "", "", false
	}
	return path, strings.ReplaceAll(name, "/", "_"), true
}

func (a *Recorder) download(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	path, label, ok := a.lookup(name)
	if !ok {
		apiErr(w, 404, "Запись не найдена")
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Content-Disposition", "attachment; filename="+label)
		http.ServeFile(w, r, path)
	case http.MethodDelete:
		a.mu.Lock()
		updating := a.updating
		a.mu.Unlock()
		if updating {
			apiErr(w, 409, "Устанавливается обновление")
			return
		}
		dir, part, nested := strings.Cut(name, "/")
		if nested && a.isWriting(dir) {
			// Recheck on the board, including while the encoder drains on stop.
			parts, err := os.ReadDir(filepath.Dir(path))
			done := false
			for _, p := range parts {
				if p.Type().IsRegular() && partName.MatchString(p.Name()) && newerPart(p.Name(), part) {
					done = true
					break
				}
			}
			if err != nil || !done {
				apiErr(w, 409, "Файл ещё записывается")
				return
			}
		}
		if err := os.Remove(path); err != nil {
			apiErr(w, 500, "Не удалось удалить запись")
			return
		}
		if nested && !a.isWriting(dir) {
			// Non-recursive. This succeeds only after removing the last part.
			_ = os.Remove(filepath.Dir(path))
		}
		jsonReply(w, map[string]bool{"ok": true})
	default:
		apiErr(w, 405, "GET / HEAD / DELETE")
	}
}
