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
	return checkLocations(data, src, home, cache, os.Getenv("GOCACHE"), os.Getenv("ZIG_GLOBAL_CACHE_DIR"), os.Getenv("RUNNER_TEMP"))
}
