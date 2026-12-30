package build

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	write := func(path string) error { return os.WriteFile(filepath.Join(path, "file"), []byte("initial"), 0644) }
	for range 2 {
		if err := Snapshot(dir, write); err != nil {
			t.Fatal(err)
		}
	}
	fail := errors.New("failed generation")
	if err := Snapshot(dir, func(string) error { return fail }); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "file")
	if b, err := os.ReadFile(file); err != nil || string(b) != "initial" {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	if Snapshot(dir, write) == nil || Clean(dir) == nil {
		t.Fatal("modified output was accepted")
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "custom" {
		t.Fatal("lost edits")
	}
}
