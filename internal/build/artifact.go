package build

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// Reject accidental embedding of build locations before the output can be
// packed. Diagnostics intentionally omit both the path and its source.
func checkLocations(data []byte, paths ...string) error {
	for _, dir := range paths {
		if !filepath.IsAbs(dir) || len(dir) <= 3 {
			continue
		}
		for _, name := range []string{dir, strings.ReplaceAll(dir, "\\", "/")} {
			wide, err := binary.Append(nil, binary.LittleEndian, utf16.Encode([]rune(name)))
			if err != nil {
				return err
			}
			if bytes.Contains(data, []byte(name)) || bytes.Contains(data, wide) {
				return errors.New("native artifact includes a build location, check compiler debug settings and embedded application data")
			}
		}
	}
	return nil
}

func checkRelease(data []byte, source string) error {
	src, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	cache, _ := os.UserCacheDir()
	paths := []string{src, home, cache}
	for _, key := range []string{"GOCACHE", "GOMODCACHE", "GOROOT", "ZIG_GLOBAL_CACHE_DIR", "RUNNER_TEMP", "TMPDIR", "TEMP", "TMP"} {
		paths = append(paths, os.Getenv(key))
	}
	paths = append(paths, filepath.SplitList(os.Getenv("GOPATH"))...)
	// Common shared directories are not identifying locations. A binary
	// may legitimately refer to /tmp or /usr as an OS convention.
	for i, path := range paths {
		switch strings.ToLower(filepath.ToSlash(filepath.Clean(path))) {
		case "/tmp", "/usr", "/var/tmp", "/private/tmp", "/var", "/opt", "/home", "/users", "c:/temp", "c:/tmp":
			paths[i] = ""
		}
	}
	return checkLocations(data, paths...)
}
