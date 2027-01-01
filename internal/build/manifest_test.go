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

func TestSnapshotReservation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dist")
	entered := make(chan struct{})
	resume := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- Snapshot(dir, func(stage string) error {
			close(entered)
			<-resume
			return os.WriteFile(filepath.Join(stage, "file"), []byte("new"), 0644)
		})
	}()
	<-entered
	if err := Snapshot(dir, func(string) error { t.Error("second writer entered"); return nil }); err == nil {
		t.Error("concurrent output accepted")
	}
	if err := Clean(dir); err == nil {
		t.Error("cleanup while publishing accepted")
	}
	close(resume)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir + ".gonapi-lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("reservation leaked", err)
	}
	if err := Clean(dir); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptedOutputPreserved(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dist")
	backup := filepath.Join(dir+".gonapi-lock", "previous")
	if err := os.MkdirAll(backup, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(backup, "sentinel")
	if err := os.WriteFile(file, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Snapshot(dir, func(string) error { return nil }); err == nil {
		t.Fatal("recovery data overwritten")
	}
	if err := Clean(dir); err == nil {
		t.Fatal("recovery data removed")
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "old" {
		t.Fatal("recovery data lost", err)
	}
}

func TestCheckOutputDoesNotCreateDirectories(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "absent")
	dir := filepath.Join(parent, "out")
	if err := CheckOutput(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(parent); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("check created a directory")
	}
	if err := Snapshot(dir, func(stage string) error {
		if err := CheckOutput(dir); err == nil {
			t.Error("check did not report reservation")
		}
		return os.WriteFile(filepath.Join(stage, "file"), []byte("test"), 0600)
	}); err != nil {
		t.Fatal(err)
	}
	if err := CheckOutput(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := CheckOutput(dir); err == nil {
		t.Fatal("edited output accepted")
	}
}
