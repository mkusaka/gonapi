package build

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCacheGoEnvPolicy(t *testing.T) {
	defaults := map[string]string{"CGO_CFLAGS": "-O2 -g", "CGO_CXXFLAGS": "-O2 -g", "CGO_LDFLAGS": "-O2 -g", "GOFLAGS": "-trimpath -buildvcs=false"}
	if !cacheGoEnvAllowed(defaults) {
		t.Fatal("default effective env should permit reuse")
	}
	for _, pair := range [][2]string{{"CGO_CFLAGS", "-Icustom"}, {"CGO_CPPFLAGS", "-DTEST"}, {"CGO_LDFLAGS", "-Lexternal -llib"}, {"PKG_CONFIG", "custom"}, {"GOCACHEPROG", "external"}, {"GOFLAGS", "-overlay=generated.json"}, {"GOFLAGS", "-toolexec=custom"}} {
		env := make(map[string]string)
		for k, v := range defaults {
			env[k] = v
		}
		env[pair[0]] = pair[1]
		if cacheGoEnvAllowed(env) {
			t.Fatal("unsafe cache input permitted", pair[0])
		}
	}
}

func TestCacheKeyChanges(t *testing.T) {
	env := map[string]string{"GOFLAGS": "-trimpath", "GOARCH": "amd64"}
	files := map[string][]byte{"binding.go": []byte("go"), "binding.c": []byte("c")}
	key := cacheKey("linux", "dep", "zig", "cli", "-s", env, files, nil, nil)
	if key != cacheKey("linux", "dep", "zig", "cli", "-s", map[string]string{"GOARCH": "amd64", "GOFLAGS": "-trimpath"}, map[string][]byte{"binding.c": []byte("c"), "binding.go": []byte("go")}, nil, nil) {
		t.Fatal("unordered inputs changed key")
	}
	for _, changed := range []string{
		cacheKey("windows", "dep", "zig", "cli", "-s", env, files, nil, nil),
		cacheKey("linux", "other-dep", "zig", "cli", "-s", env, files, nil, nil),
		cacheKey("linux", "dep", "other-zig", "cli", "-s", env, files, nil, nil),
		cacheKey("linux", "dep", "zig", "other-cli", "-s", env, files, nil, nil),
		cacheKey("linux", "dep", "zig", "cli", "-w", env, files, nil, nil),
		cacheKey("linux", "dep", "zig", "cli", "-s", map[string]string{"GOARCH": "arm64"}, files, nil, nil),
		cacheKey("linux", "dep", "zig", "cli", "-s", env, map[string][]byte{"binding.go": []byte("changed")}, nil, nil),
		cacheKey("linux", "dep", "zig", "cli", "-s", env, files, []string{"tag"}, nil),
		cacheKey("linux", "dep", "zig", "cli", "-s", env, files, nil, []string{"Export"}),
	} {
		if changed == key {
			t.Fatal("cache key failed to track an input")
		}
	}
}

func TestCacheReceiptRequiresDigestAndIdentity(t *testing.T) {
	first, next := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(first, "addon.node"), []byte("fixture binary"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := recordNative(first, "key"); err != nil {
		t.Fatal(err)
	}
	o := Options{Source: t.TempDir()}
	if hit, err := o.reuseNative(first, next, "wrong"); err != nil || hit {
		t.Fatal("wrong identity reused", err)
	}
	if hit, err := o.reuseNative(first, next, "key"); err != nil || !hit {
		t.Fatal("verified bytes were not reused", err)
	}
	if err := os.WriteFile(filepath.Join(first, "addon.node"), []byte("altered"), 0644); err != nil {
		t.Fatal(err)
	}
	if hit, err := o.reuseNative(first, t.TempDir(), "key"); err != nil || hit {
		t.Fatal("corrupt binary reused", err)
	}
}

func TestUnmanagedCacheCompiler(t *testing.T) {
	t.Setenv("GONAPI_ZIG", "custom")
	if managedCacheCompiler([]string{`CC="/managed/zig" cc -target x86_64-linux-gnu`}) != "" {
		t.Fatal("external override reused")
	}
}

func TestCacheTracksLinkOnlyModuleAndWorkspaceInputs(t *testing.T) {
	dir := t.TempDir()
	mod := filepath.Join(dir, "go.mod")
	work := filepath.Join(dir, "go.work")
	if err := os.WriteFile(mod, []byte("module example.test\n\ngo 1.27.5\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work, []byte("go 1.27.5\n\nuse .\n"), 0600); err != nil {
		t.Fatal(err)
	}
	key := func() string {
		env := map[string]string{"GOMOD": mod, "GOWORK": work}
		if !cacheModuleInputs(env) {
			t.Fatal("module evidence unavailable")
		}
		return cacheKey("linux", "same-package-build-id", "zig", "cli", "-s", env, nil, nil, nil)
	}
	start := key()
	// A Go compile BuildID can remain unchanged when this link default changes.
	if err := os.WriteFile(mod, []byte("module example.test\n\ngo 1.27.5\ngodebug panicnil=1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	changed := key()
	if changed == start {
		t.Fatal("godebug change did not invalidate native link")
	}
	if err := os.WriteFile(work, []byte("go 1.27.5\n\nuse .\ngodebug panicnil=0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if next := key(); next == changed {
		t.Fatal("workspace link default not tracked")
	}
}
