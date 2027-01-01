package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkusaka/gonapi/internal/pack"
	"time"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestFullScaffold(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := run(t.Context(), []string{"new", "sample project", "-module", "example.com/demo/v2", "-name", "@example/demo"}); err != nil {
		t.Fatal(err)
	}
	t.Chdir("sample project")
	for _, name := range []string{"addon.go", "addon_test.go", "addon.test.cjs", "types.check.ts", "tsconfig.json", ".gitignore", "README.md", "package.json", "gonapi.toml"} {
		if _, err := os.Stat(name); err != nil {
			t.Fatal(err)
		}
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil || !strings.Contains(string(mod), "module example.com/demo/v2") || !strings.Contains(string(mod), "go "+minimumGoVersion) {
		t.Fatalf("unexpected go.mod: %s %v", mod, err)
	}
	data, err := os.ReadFile("package.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Name    string
		Private bool
		Scripts map[string]string
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "@example/demo" || !manifest.Private || manifest.Scripts["test"] != "gonapi test" {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	cwd, _ := os.Getwd()
	spec, err := parseOptions("build", nil, cwd)
	if err != nil || spec.build.Meta.Name != "@example/demo" {
		t.Fatalf("scaffold config: %+v %v", spec, err)
	}
	if err := run(t.Context(), []string{"init"}); err == nil {
		t.Fatal("overwrote config")
	}
	t.Chdir("..")
	if err := run(t.Context(), []string{"new", "bad", "-name", "INVALID"}); err == nil {
		t.Fatal("accepted invalid name")
	}
	if _, err := os.Stat("bad"); !os.IsNotExist(err) {
		t.Fatal("invalid project should not create output")
	}
}

func TestConfigDiscoveryAndOverrides(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "apps", "consumer")
	if err := os.MkdirAll(cwd, 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "gonapi.toml"), `[package]
source = "native"
name = "@example/mono"
description = "A native module"
[build]
out = "js"
compiler = "zig"
offline = true
jobs = 2
[pack]
out = "packages"
[test]
node_dir = "apps/consumer"
node_args = ["sample.test.cjs"]
go_args = ["-count=1"]
[dev]
interval_ms = 150
watch = ["../shared"]
`)
	spec, err := parseOptions("test", []string{"-node-arg", "--test-only"}, cwd)
	if err != nil {
		t.Fatal(err)
	}
	if spec.root != root || spec.build.Source != filepath.Join(root, "native") || spec.build.Out != filepath.Join(root, "js") ||
		spec.build.Compiler != "zig" || spec.build.Jobs != 2 || !spec.build.Offline || spec.build.Meta.Description != "A native module" ||
		spec.nodeDir != cwd || !slices.Equal(spec.nodeArgs, []string{"sample.test.cjs", "--test-only"}) ||
		!slices.Equal(spec.goArgs, []string{"-count=1"}) || spec.interval != 150*time.Millisecond ||
		!slices.Equal(spec.watch, []string{filepath.Join(root, "../shared")}) {
		t.Fatalf("unexpected config: %+v", spec)
	}
	spec, err = parseOptions("build", []string{"-source", ".", "-out", "local", "-offline=false", "-jobs=1"}, cwd)
	if err != nil || spec.build.Source != cwd || spec.build.Out != filepath.Join(cwd, "local") || spec.build.Offline || spec.build.Jobs != 1 {
		t.Fatalf("unexpected overrides: %+v %v", spec, err)
	}
	spec, err = parseOptions("pack", nil, cwd)
	if err != nil || spec.build.Out != filepath.Join(root, "packages") {
		t.Fatalf("unexpected pack output: %+v %v", spec, err)
	}
	writeFile(t, filepath.Join(cwd, "alternate.toml"), "[package]\nname=\"override\"\n")
	spec, err = parseOptions("test", []string{"-node-arg", "-config", "-config=alternate.toml"}, cwd)
	if err != nil || spec.root != cwd || spec.build.Meta.Name != "override" || !slices.Equal(spec.nodeArgs, []string{"-config"}) {
		t.Fatalf("unexpected explicit config: %+v %v", spec, err)
	}
}

func TestDoctorVersionAndCompilerPath(t *testing.T) {
	for _, test := range []struct{ actual, cli, status string }{
		{"go1.27.4", "go1.27.5", "error"},
		{"go1.27.5", "go1.27.5", "ok"},
		{"go1.27.6", "go1.27.5", "warning"},
		{"go1.28.0", "go1.27.5", "error"},
		{"go1.27.5", "devel unrelated", "warning"},
	} {
		status, _ := checkGoVersion(test.actual, test.cli)
		if status != test.status {
			t.Errorf("%+v: %s", test, status)
		}
	}
	for input, want := range map[string]string{
		`"tool with spaces" cc -target native`: "tool with spaces",
		`'tool with spaces' -flags`:            "tool with spaces",
		" gcc -O2 ":                            "gcc",
		" ":                                    "",
		`"unterminated`:                        "",
	} {
		if got := compilerExecutable(input); got != want {
			t.Errorf("compilerExecutable(%q) = %q, want %q", input, got, want)
		}
	}
	report := doctorReport{Ready: true}
	report.add("optional", "warning", "", "", "")
	if !report.Ready {
		t.Fatal("warning blocked readiness")
	}
	report.add("required", "error", "", "", "")
	if report.Ready {
		t.Fatal("required check did not block readiness")
	}
}

func TestWatchFingerprint(t *testing.T) {
	root := t.TempDir()
	configPath := filepath.Join(root, "gonapi.toml")
	writeFile(t, configPath, "# abc\n")
	spec, err := parseOptions("dev", nil, root)
	if err != nil {
		t.Fatal(err)
	}
	dep := t.TempDir()
	deps := watchPaths{dirs: []string{dep}}
	fingerprint := func() string {
		t.Helper()
		s, err := watchFingerprint(spec, deps)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	previous := fingerprint()
	for _, path := range []string{
		filepath.Join(root, "header.h"), filepath.Join(root, "data.bin"),
		filepath.Join(dep, "cgo.c"), filepath.Join(root, "go.work"),
	} {
		writeFile(t, path, "changed")
		next := fingerprint()
		if next == previous {
			t.Fatalf("missed change in %s", filepath.Base(path))
		}
		previous = next
	}
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, configPath, "# xyz\n")
	if err := os.Chtimes(configPath, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	next := fingerprint()
	if next == previous {
		t.Fatal("missed configuration edit with same size and mtime")
	}
	previous = next
	for _, dir := range []string{"dist", "node_modules", ".gonapi-build-linux-x64-gnu", ".gonapi-stage-1", "dist.gonapi-lock", ".git"} {
		writeFile(t, filepath.Join(root, dir, "file"), "not watched")
		if actual := fingerprint(); actual != previous {
			t.Fatalf("tracked excluded directory %s", dir)
		}
	}
}

func TestLocalDependencyDiscovery(t *testing.T) {
	mk := func(name string) string { return filepath.Join(t.TempDir(), name) }
	root, replacement, remote, standard := mk("main"), mk("replacement"), mk("downloaded"), mk("stdlib")
	var b strings.Builder
	for _, pkg := range []listedPackage{
		{Dir: root, Module: &listedModule{Main: true, GoMod: filepath.Join(root, "go.mod")}},
		{Dir: replacement, Module: &listedModule{Version: "v1.0.0", Replace: &listedModule{GoMod: filepath.Join(replacement, "go.mod")}}},
		{Dir: remote, Module: &listedModule{Version: "v1.0.0"}},
		{Dir: standard, Standard: true},
	} {
		_ = json.NewEncoder(&b).Encode(pkg)
	}
	paths := appendLocalDependencies(watchPaths{}, []byte(b.String()))
	if len(paths.dirs) != 2 || !slices.Contains(paths.dirs, root) || !slices.Contains(paths.dirs, replacement) ||
		!slices.Contains(paths.files, filepath.Join(replacement, "go.sum")) || len(paths.files) != 4 {
		t.Fatalf("unexpected local dependencies: %+v", paths)
	}
}

func TestWatchReloadsConfiguration(t *testing.T) {
	root := t.TempDir()
	configPath := filepath.Join(root, "gonapi.toml")
	change := func(name string) {
		writeFile(t, configPath, "[package]\nname = \""+name+"\"\n[dev]\ninterval_ms = 100\n")
	}
	change("first")
	spec, err := parseOptions("dev", []string{"-quiet"}, root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	built := make(chan string, 8)
	done := make(chan error, 1)
	go func() {
		done <- watchLoop(ctx, root, []string{"-quiet"}, spec,
			func(_ context.Context, _ string, o commandOptions) error {
				built <- o.build.Meta.Name
				return nil
			},
			func(context.Context, commandOptions) watchPaths { return watchPaths{} })
	}()
	receive := func(want string) {
		t.Helper()
		for {
			select {
			case got := <-built:
				if got == want {
					return
				}
			case <-ctx.Done():
				t.Fatalf("did not build configuration %q", want)
			}
		}
	}
	receive("first")
	change("second")
	receive("second")
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("watch loop did not stop")
	}
}

// Native CI enables this on its real host and Node matrix. The ordinary Go
// unit suite does not require an installed Node executable.
func TestOnboardingE2E(t *testing.T) {
	if os.Getenv("GONAPI_E2E") != "1" {
		t.Skip("requires Go, Node.js and a native compiler; set GONAPI_E2E=1")
	}
	t.Chdir(t.TempDir())
	t.Setenv("GOWORK", "off")
	if err := run(t.Context(), []string{"new", "native app", "-module", "example.com/native", "-name", "@example/onboarding"}); err != nil {
		t.Fatal(err)
	}
	t.Chdir("native app")
	if err := os.Mkdir("native", 0755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"go.mod", "addon.go", "addon_test.go"} {
		if err := os.Rename(file, filepath.Join("native", file)); err != nil {
			t.Fatal(err)
		}
	}
	compiler := or(os.Getenv("GONAPI_E2E_COMPILER"), "auto")
	writeFile(t, "gonapi.toml", "[package]\nname = \"@example/onboarding\"\nsource = \"native\"\n[build]\ncompiler = \""+compiler+"\"\n[test]\nnode_dir = \".\"\nnode_args = [\"addon.test.cjs\"]\n")
	if err := os.Mkdir("consumer", 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir("consumer")
	for _, args := range [][]string{
		{"build", "-quiet"},
		{"doctor", "-offline", "-check", "-json"},
		{"test", "-offline", "-quiet"},
	} {
		if err := run(t.Context(), args); err != nil {
			t.Fatalf("%s: %v", args[0], err)
		}
	}
	if _, err := os.Stat(filepath.Join("..", "dist", "addon.node")); err != nil {
		t.Fatal(err)
	}
}

func FuzzScaffoldName(f *testing.F) {
	for _, seed := range []string{"My new project", "fs", "...", "日本語", strings.Repeat("a", 250)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, base string) {
		name := scaffoldName(base)
		if err := (pack.Meta{Name: name, Version: "0.1.0"}).Validate(); err != nil {
			t.Fatal("invalid inferred project name")
		}
		if scaffoldName(name) != name {
			t.Fatal("inferred project name is not stable")
		}
	})
}
