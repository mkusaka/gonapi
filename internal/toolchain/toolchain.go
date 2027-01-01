// Package toolchain selects the Go and C build environment for a native target.
package toolchain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const ZigVersion = "0.14.1"

var ErrZigNotInstalled = errors.New("managed Zig missing in offline mode")

type Target struct{ OS, Arch, Triple, Platform, CPU, ID string }

func Host() string { return runtime.GOOS + "-" + runtime.GOARCH }
func Parse(id string) (Target, error) {
	if id == "" {
		id = Host()
	}
	osname, arch, ok := strings.Cut(strings.TrimSuffix(id, "-gnu"), "-")
	if !ok {
		return Target{}, fmt.Errorf("invalid target %q", id)
	}
	platform := osname
	if osname == "win32" || osname == "windows" {
		osname = "windows"
		platform = "win32"
	}
	if arch == "x64" {
		arch = "amd64"
	}
	cpu, zig := "x64", "x86_64"
	if arch == "arm64" {
		cpu, zig = "arm64", "aarch64"
	} else if arch != "amd64" {
		return Target{}, fmt.Errorf("unsupported architecture %q", arch)
	}
	suffix := map[string]string{"linux": "linux-gnu.2.28", "windows": "windows-gnu", "darwin": "macos"}[osname]
	if suffix == "" {
		return Target{}, fmt.Errorf("unsupported platform %q", osname)
	}
	name := platform + "-" + cpu
	if osname == "linux" {
		name += "-gnu"
	}
	return Target{osname, arch, zig + "-" + suffix, platform, cpu, name}, nil
}

func (t Target) Env(ctx context.Context, mode string, offline bool) ([]string, error) {
	env := []string{"CGO_ENABLED=1", "GOOS=" + t.OS, "GOARCH=" + t.Arch}
	switch mode {
	case "", "auto":
		if t.OS == runtime.GOOS && t.Arch == runtime.GOARCH {
			if os.Getenv("CC") != "" {
				return env, nil
			}
			if _, err := exec.LookPath("gcc"); err == nil && t.OS != "darwin" {
				return append(env, "CC=gcc"), nil
			}
			if _, err := exec.LookPath("clang"); err == nil && t.OS != "windows" {
				return append(env, "CC=clang"), nil
			}
		}
	case "system":
		return env, nil
	case "zig":
	default:
		return nil, fmt.Errorf("compiler must be auto, system or zig")
	}
	z, err := Zig(ctx, offline)
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(z, "\"\r\n") {
		return nil, fmt.Errorf("invalid zig executable path")
	}
	return append(env, "CC=\""+z+"\" cc -target "+t.Triple, "CXX=\""+z+"\" c++ -target "+t.Triple), nil
}

// Checksums from the Zig release index. The online index never selects the binary.
var sums = map[string]string{
	"x86_64-linux":    "24aeeec8af16c381934a6cd7d95c807a8cb2cf7df9fa40d359aa884195c4716c",
	"aarch64-linux":   "f7a654acc967864f7a050ddacfaa778c7504a0eca8d2b678839c21eea47c992b",
	"x86_64-macos":    "b0f8bdfb9035783db58dd6c19d7dea89892acc3814421853e5752fe4573e5f43",
	"aarch64-macos":   "39f3dc5e79c22088ce878edc821dedb4ca5a1cd9f5ef915e9b3cc3053e8faefa",
	"x86_64-windows":  "554f5378228923ffd558eac35e21af020c73789d87afeabf4bfd16f2e6feed2c",
	"aarch64-windows": "b5aac0ccc40dd91e8311b1f257717d8e3903b5fefb8f659de6d65a840ad1d0e7",
}

func Zig(ctx context.Context, offline bool) (string, error) {
	if z := os.Getenv("GONAPI_ZIG"); z != "" {
		path, err := exec.LookPath(z)
		if err != nil {
			return "", err
		}
		return filepath.Abs(path)
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	host := arch + "-" + strings.ReplaceAll(runtime.GOOS, "darwin", "macos")
	sum, ok := sums[host]
	if !ok {
		return "", fmt.Errorf("unsupported Zig host %s", host)
	}
	name := "zig-" + host + "-" + ZigVersion
	ext, bin := ".tar.xz", "zig"
	if runtime.GOOS == "windows" {
		ext, bin = ".zip", "zig.exe"
	}
	dir, err = filepath.Abs(filepath.Join(dir, "gonapi"))
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, name)
	path := filepath.Join(dest, bin)
	ready := func() bool { st, e := os.Stat(path); return e == nil && st.Mode().IsRegular() }
	if ready() {
		return path, nil
	}
	if offline {
		return "", ErrZigNotInstalled
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(dir, "stage-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	archive := filepath.Join(tmp, name+ext)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://ziglang.org/download/"+ZigVersion+"/"+name+ext, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("Zig download returned %s", res.Status)
	}
	f, err := os.Create(archive)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, hash), io.LimitReader(res.Body, 128<<20))
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if hex.EncodeToString(hash.Sum(nil)) != sum {
		return "", fmt.Errorf("Zig archive checksum mismatch")
	}
	// Windows ships bsdtar, which also handles the official zip archive.
	cmd := exec.CommandContext(ctx, "tar", "-xf", archive, "-C", tmp)
	if err = cmd.Run(); err != nil {
		return "", fmt.Errorf("extract Zig with tar: %w", err)
	}
	// Concurrent installers may race to publish a complete directory.
	if err = os.Rename(filepath.Join(tmp, name), dest); err != nil && !ready() {
		return "", err
	}
	if !ready() {
		return "", fmt.Errorf("Zig executable missing")
	}
	return path, nil
}
