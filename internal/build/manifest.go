package build

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const stamp = ".gonapi-output"

func manifest(dir string) ([]byte, error) {
	hashes := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unexpected special file in output")
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == stamp {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		if _, err = io.Copy(h, f); err != nil {
			return err
		}
		hashes[filepath.ToSlash(rel)] = fmt.Sprintf("%x", h.Sum(nil))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(hashes)
}
func seal(dir string) error {
	b, err := manifest(dir)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, stamp), b, 0644)
}
func owned(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return false
	}
	if len(entries) == 0 {
		return true
	}
	want, err := os.ReadFile(filepath.Join(dir, stamp))
	if err != nil {
		return false
	}
	got, err := manifest(dir)
	return err == nil && bytes.Equal(want, got)
}

// Clean refuses untracked or edited outputs.
func Clean(dir string) (retErr error) {
	dir, lock, err := reserveOutput(dir)
	if err != nil {
		return err
	}
	defer func() {
		if err := os.Remove(lock); err != nil {
			retErr = errors.Join(retErr, err)
		}
	}()
	if _, err := os.Lstat(filepath.Join(dir, stamp)); err != nil || !owned(dir) {
		return fmt.Errorf("not an unchanged gonapi output")
	}
	return os.RemoveAll(dir)
}
