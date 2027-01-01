package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestMatchingSystemAfterAppOnly(t *testing.T) {
	for _, test := range []struct {
		rev  string
		want bool
	}{{"", false}, {strconv.Itoa(appRevision - 1), false}, {strconv.Itoa(appRevision), true}} {
		t.Setenv("FMSCOPE_REVISION", test.rev)
		if needsSystemImage() != test.want {
			t.Fatalf("app revision %q, want needsSystem=%v", test.rev, test.want)
		}
	}
}

func TestSystemRollback(t *testing.T) {
	dir := t.TempDir()
	var next bootFiles
	for i, name := range bootNames {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("previous "+name), 0600); err != nil {
			t.Fatal(err)
		}
		next[i] = []byte("new " + name)
	}
	if err := os.MkdirAll(filepath.Join(dir, "data", "archive"), 0700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(dir, "data", "archive", "test.mp3")
	if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	injected := errors.New("simulated failure committing boot.bin")
	err := installSystem(dir, next, func(a, b string) error {
		if filepath.Base(b) == "boot.bin" {
			return injected
		}
		return os.Rename(a, b)
	})
	if !errors.Is(err, injected) {
		t.Fatal(err)
	}
	check := func(f, want string) {
		t.Helper()
		b, err := os.ReadFile(f)
		if err != nil || string(b) != want {
			t.Fatalf("%s: %v %q", f, err, b)
		}
	}
	for _, name := range bootNames {
		check(filepath.Join(dir, name), "previous "+name)
		if _, e := os.Stat(filepath.Join(dir, ".next-"+name)); !os.IsNotExist(e) {
			t.Fatal(name)
		}
	}
	if err := installSystem(dir, next, os.Rename); err != nil {
		t.Fatal(err)
	}
	for i, name := range bootNames {
		check(filepath.Join(dir, name), string(next[i]))
		check(filepath.Join(dir, "data", "previous-system", name), "previous "+name)
	}
	check(sentinel, "keep")
}

func TestSignedSystem(t *testing.T) {
	path := os.Getenv("SIGNED_SYSTEM")
	if path == "" {
		t.Skip("Set SIGNED_SYSTEM to the .fms package")
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	payload, v, e := verifiedPackage(b, appPublic, appRevision-1, true)
	if e != nil || v != appRevision {
		t.Fatal(e, v)
	}
	files, e := decodeSystem(payload)
	if e != nil {
		t.Fatal(e)
	}
	for i, name := range bootNames {
		expected, e := os.ReadFile(filepath.Join("..", "sd", name))
		if e != nil || !bytes.Equal(expected, files[i]) {
			t.Fatal(name, e)
		}
	}
	for _, part := range [][]byte{nil, payload[:10], payload[1:], payload[:len(payload)-1]} {
		if _, e := decodeSystem(part); e == nil {
			t.Fatal("truncated or wrong target")
		}
	}
	if _, _, e := verifiedPackage(b, appPublic, appRevision, true); e == nil {
		t.Fatal("repeat")
	}
	if _, _, e := verifiedRelease(b, appPublic, appRevision-1); e == nil {
		t.Fatal("accepted as application")
	}
	b[len(b)-90] ^= 1
	if _, _, e := verifiedPackage(b, appPublic, appRevision-1, true); e == nil {
		t.Fatal("modified system")
	}
}
