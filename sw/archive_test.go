package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchivePartLifetime(t *testing.T) {
	a := newRecorder(t.TempDir())
	dir := "20270101-120000Z_A_10440_123"
	if err := os.Mkdir(filepath.Join(a.dir, dir), 0700); err != nil {
		t.Fatal(err)
	}
	names := []string{dir + "/0000.mp3", dir + "/0001.mp3", "A_10440_000003_0000.mp3", "other.mp3", "no-clock_B_10290_125.mp3"}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(a.dir, n), []byte("test audio"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a.jobs[0] = &recordJob{folder: dir}
	a.states[0] = recordState{Active: true, Stopping: true}
	v := httptest.NewRecorder()
	a.handle(v, httptest.NewRequest("GET", "/api/archive", nil))
	var listing struct {
		Files    []string
		Sizes    map[string]int64
		Locked   map[string]bool
		Duration int `json:"segment_seconds"`
	}
	if err := json.Unmarshal(v.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	if len(listing.Files) != 3 || listing.Files[0] != names[1] || len(listing.Locked) != 1 || !listing.Locked[names[1]] || listing.Sizes[names[0]] != 10 || listing.Duration != 3600 {
		t.Fatal(listing)
	}
	check := func(method, n string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		a.download(w, httptest.NewRequest(method, "/api/file?name="+url.QueryEscape(n), nil))
		if w.Code != want {
			t.Fatalf("%s %q HTTP %d want %d", method, n, w.Code, want)
		}
		if method == "GET" && want == 200 && (!strings.HasSuffix(w.Header().Get("Content-Disposition"), strings.ReplaceAll(n, "/", "_")) || w.Body.String() != "test audio") {
			t.Fatal(n)
		}
	}
	for _, n := range names[:3] {
		check("GET", n, 200)
	}
	for _, n := range []string{"../" + names[2], dir, dir + "/../" + names[2], names[3], names[4], dir + "\\0000.mp3", "/0000.mp3", dir + "/0.mp3"} {
		check("DELETE", n, 404)
	}
	if os.Symlink(filepath.Join(a.dir, names[3]), filepath.Join(a.dir, dir, "0002.mp3")) == nil {
		check("DELETE", dir+"/0002.mp3", 404)
		if e := os.Remove(filepath.Join(a.dir, dir, "0002.mp3")); e != nil {
			t.Fatal(e)
		}
	}
	check("DELETE", names[1], 409)
	check("DELETE", names[0], 200)
	check("DELETE", names[0], 404)
	check("POST", names[2], 405)
	a.updating = true
	check("DELETE", names[2], 409)
	a.updating = false
	check("DELETE", names[2], 200)
	check("GET", names[1], 200)
	a.jobs[0] = nil
	check("DELETE", names[1], 200)
	if _, e := os.Stat(filepath.Join(a.dir, dir)); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(a.dir, names[3])); e != nil {
		t.Fatal(e)
	}
}
