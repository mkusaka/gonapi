package build

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const nativeReceipt = ".gonapi-native-cache.json"

// A receipt is local output metadata. It is covered by the snapshot manifest
// and deliberately absent from the npm file allowlist.
type nativeReceiptRecord struct {
	Key          string `json:"key"`
	BinarySHA256 string `json:"binarySha256"`
}

// Native linkers and C preprocessors can inspect inputs Go's package build ID
// does not cover. Reuse is opt-in and declines unmanaged compiler commands,
// caller-selected sysroots and custom native-link environment.
func managedCacheCompiler(env []string) string {
	if os.Getenv("GONAPI_ZIG") != "" {
		return ""
	}
	for _, name := range []string{
		"CC", "CXX", "CPATH", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH",
		"LIBRARY_PATH", "LD_LIBRARY_PATH", "DYLD_LIBRARY_PATH", "SDKROOT",
		"MACOSX_DEPLOYMENT_TARGET", "CFLAGS", "CPPFLAGS", "CXXFLAGS", "LDFLAGS",
		"CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_FFLAGS", "CGO_LDFLAGS",
		"PKG_CONFIG", "PKG_CONFIG_PATH", "PKG_CONFIG_LIBDIR", "PKG_CONFIG_SYSROOT_DIR",
		"ZIG_LIB_DIR", "GOCACHEPROG",
	} {
		if os.Getenv(name) != "" {
			return ""
		}
	}
	for _, setting := range env {
		if strings.HasPrefix(setting, `CC="`) {
			path, _, ok := strings.Cut(strings.TrimPrefix(setting, `CC="`), `" cc -target `)
			if ok && filepath.IsAbs(path) {
				return path
			}
		}
	}
	return ""
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func (o Options) nativeCacheKey(ctx context.Context, target, identity, zig string, env []string, files map[string][]byte) string {
	if identity == "" || zig == "" || o.Debug {
		return ""
	}
	// Discover Go's effective settings including settings written with go env
	// -w. Do not rely on the shell environment for the custom-linker checks.
	cmd := exec.CommandContext(ctx, "go", "env", "-json", "GOVERSION", "GOOS", "GOARCH",
		"GOAMD64", "GOARM64", "GOEXPERIMENT", "GOFIPS140", "GOROOT", "GOTOOLDIR", "GOMOD", "GOWORK",
		"GOTOOLCHAIN", "GOFLAGS", "CGO_ENABLED", "CGO_CFLAGS", "CGO_CPPFLAGS",
		"CGO_CXXFLAGS", "CGO_FFLAGS", "CGO_LDFLAGS", "CC", "CXX", "PKG_CONFIG", "GOCACHEPROG")
	cmd.Dir = o.Source
	cmd.Env = append(os.Environ(), env...)
	raw, err := cmd.Output()
	if err != nil {
		return ""
	}
	var selected map[string]string
	if err := json.Unmarshal(raw, &selected); err != nil || !cacheGoEnvAllowed(selected) {
		return ""
	}
	if !cacheModuleInputs(selected) {
		return ""
	}
	zigDigest, err := hashFile(zig)
	if err != nil {
		return ""
	}
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	cliDigest, err := hashFile(executable)
	if err != nil {
		return ""
	}
	return cacheKey(target, identity, zigDigest, cliDigest, releaseFlags(target, env), selected, files, o.Tags, o.Include)
}

func cacheGoEnvAllowed(env map[string]string) bool {
	for _, key := range []string{"CGO_CFLAGS", "CGO_CXXFLAGS", "CGO_FFLAGS", "CGO_LDFLAGS"} {
		if env[key] != "-O2 -g" && env[key] != "" {
			return false
		}
	}
	if env["CGO_CPPFLAGS"] != "" || env["GOCACHEPROG"] != "" {
		return false
	}
	if env["PKG_CONFIG"] != "" && env["PKG_CONFIG"] != "pkg-config" {
		return false
	}
	for _, flag := range strings.Fields(env["GOFLAGS"]) {
		if flag != "-trimpath" && flag != "-buildvcs=false" {
			return false
		}
	}
	return true
}

func cacheKey(target, identity, zigDigest, cliDigest, flags string, env map[string]string, files map[string][]byte, tags, include []string) string {
	// JSON map keys are sorted, so generation order cannot change the receipt.
	// Paths and environment values are only hashed, never written to the output.
	data := struct {
		Schema                                        int
		Target, Identity, ZigDigest, CLIDigest, Flags string
		Env                                           map[string]string
		Files                                         map[string][]byte
		Tags, Include                                 []string
	}{1, target, identity, zigDigest, cliDigest, flags, env, files, tags, include}
	h := sha256.New()
	if err := json.NewEncoder(h).Encode(data); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (o Options) reuseNative(previous, staged, key string) (bool, error) {
	if key == "" {
		return false, nil
	}
	raw, err := os.ReadFile(filepath.Join(previous, nativeReceipt))
	if err != nil {
		return false, nil
	}
	var record nativeReceiptRecord
	if json.Unmarshal(raw, &record) != nil || record.Key != key {
		return false, nil
	}
	bin, err := os.ReadFile(filepath.Join(previous, "addon.node"))
	if err != nil || record.BinarySHA256 != fmt.Sprintf("%x", sha256.Sum256(bin)) {
		return false, nil
	}
	if err := checkRelease(bin, o.Source); err != nil {
		return false, nil
	}
	if err := os.WriteFile(filepath.Join(staged, "addon.node"), bin, 0644); err != nil {
		return false, err
	}
	return true, os.WriteFile(filepath.Join(staged, nativeReceipt), raw, 0600)
}

func recordNative(staged, key string) error {
	if key == "" {
		return nil
	}
	digest, err := hashFile(filepath.Join(staged, "addon.node"))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(nativeReceiptRecord{Key: key, BinarySHA256: digest})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(staged, nativeReceipt), raw, 0600)
}

// Include module and workspace files to invalidate a cached link when
// linker-only defaults (for example go.mod godebug) change. Package BuildIDs
// capture dependency compiles, not every executable-link input.
func cacheModuleInputs(env map[string]string) bool {
	mod := env["GOMOD"]
	if !filepath.IsAbs(mod) || filepath.Base(mod) != "go.mod" {
		return false
	}
	paths := map[string]string{"modSHA256": mod}
	optional := map[string]string{"sumSHA256": filepath.Join(filepath.Dir(mod), "go.sum")}
	if work := env["GOWORK"]; work != "" && work != "off" {
		if !filepath.IsAbs(work) {
			return false
		}
		paths["workSHA256"] = work
		optional["workSumSHA256"] = work + ".sum"
	}
	for k, p := range paths {
		d, err := hashFile(p)
		if err != nil {
			return false
		}
		env[k] = d
	}
	for k, p := range optional {
		d, err := hashFile(p)
		if err != nil && !os.IsNotExist(err) {
			return false
		}
		if err == nil {
			env[k] = d
		} else {
			env[k] = ""
		}
	}
	return true
}
