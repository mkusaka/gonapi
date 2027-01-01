package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkusaka/gonapi/internal/pack"
	"github.com/mkusaka/gonapi/internal/toolchain"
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
	if manifest.Name != "@example/demo" || !manifest.Private || manifest.Scripts["test"] != "gonapi test" ||
		manifest.Scripts["pack:native"] != "gonapi pack" {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	cwd, _ := os.Getwd()
	spec, err := parseOptions("build", nil, cwd)
	if err != nil || spec.build.Meta.Name != "@example/demo" {
		t.Fatalf("scaffold config: %+v %v", spec, err)
	}
	host, err := toolchain.Parse(toolchain.Host())
	if err != nil {
		t.Fatal(err)
	}
	spec, err = parseOptions("pack", nil, cwd)
	if err != nil || len(spec.targets) != 1 || spec.targets[0].ID != host.ID {
		t.Fatalf("scaffold pack must default to the host: %+v %v", spec.targets, err)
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
license_file = "LICENSE"
[build]
out = "js"
compiler = "zig"
offline = true
cache = true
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
		spec.build.Compiler != "zig" || spec.build.Jobs != 2 || !spec.build.Offline || !spec.build.Cache || spec.build.Meta.Description != "A native module" || spec.build.LicenseFile != filepath.Join(root, "LICENSE") ||
		spec.nodeDir != cwd || !slices.Equal(spec.nodeArgs, []string{"sample.test.cjs", "--test-only"}) ||
		!slices.Equal(spec.goArgs, []string{"-count=1"}) || spec.interval != 150*time.Millisecond ||
		!slices.Equal(spec.watch, []string{filepath.Join(root, "../shared")}) {
		t.Fatalf("unexpected config: %+v", spec)
	}
	spec, err = parseOptions("build", []string{"-source", ".", "-out", "local", "-offline=false", "-cache=false", "-jobs=1", "-license-file", "COPYING"}, cwd)
	if err != nil || spec.build.Source != cwd || spec.build.Out != filepath.Join(cwd, "local") || spec.build.Offline || spec.build.Cache || spec.build.Jobs != 1 || spec.build.LicenseFile != filepath.Join(cwd, "COPYING") {
		t.Fatalf("unexpected overrides: %+v %v", spec, err)
	}
	spec, err = parseOptions("pack", nil, cwd)
	if err != nil || spec.build.Out != filepath.Join(root, "packages") {
		t.Fatalf("unexpected pack output: %+v %v", spec, err)
	}
	spec, err = parseOptions("doctor", []string{"-all"}, cwd)
	if err != nil || spec.build.Out != filepath.Join(root, "packages") {
		t.Fatalf("unexpected doctor pack output: %+v %v", spec, err)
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
		{"go1.27.5", "go1.28.0", "warning"},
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
	for _, dir := range []string{"dist", "node_modules", ".gonapi-stage-1", ".git"} {
		writeFile(t, filepath.Join(root, dir, "file"), "not watched")
		if actual := fingerprint(); actual != previous {
			t.Fatalf("tracked excluded directory %s", dir)
		}
	}
	for _, reservation := range reservations(spec) {
		if err := os.Mkdir(reservation, 0755); err != nil {
			t.Fatal(err)
		}
		current := fingerprint()
		if current == previous {
			t.Fatal("missed reservation creation")
		}
		writeFile(t, filepath.Join(reservation, "internal"), "not watched")
		if fingerprint() != current {
			t.Fatal("tracked reservation content")
		}
		if err := os.RemoveAll(reservation); err != nil {
			t.Fatal(err)
		}
		if fingerprint() != previous {
			t.Fatal("reservation removal did not restore fingerprint")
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
	// Exercise a local imported module outside the selected Go source.
	writeFile(t, filepath.Join("shared", "go.mod"), "module example.com/shared\n\ngo "+minimumGoVersion+"\n")
	writeFile(t, filepath.Join("shared", "shared.go"), "package shared\nfunc Add(a,b float64) float64 { return a+b }\n")
	mod, err := os.ReadFile(filepath.Join("native", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join("native", "go.mod"), string(mod)+"\nrequire example.com/shared v0.0.0\nreplace example.com/shared => ../shared\n")
	writeFile(t, filepath.Join("native", "addon.go"), "package addon\nimport \"example.com/shared\"\n//napi:export\nfunc Add(a,b float64) float64 { return shared.Add(a,b) }\n")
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
		{"pack", "-offline", "-quiet"},
	} {
		if err := run(t.Context(), args); err != nil {
			t.Fatalf("%s: %v", args[0], err)
		}
	}
	if _, err := os.Stat(filepath.Join("..", "dist", "addon.node")); err != nil {
		t.Fatal(err)
	}
	host, err := toolchain.Parse(toolchain.Host())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join("..", "npm", host.ID, "addon.node")); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join("..", "npm", "main", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var loader struct{ OptionalDependencies map[string]string }
	if err := json.Unmarshal(manifest, &loader); err != nil ||
		len(loader.OptionalDependencies) != 1 || loader.OptionalDependencies["@example/onboarding-"+host.ID] == "" {
		t.Fatalf("host-default package manifest did not select one target: %v", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := parseOptions("dev", []string{"-offline", "-quiet"}, cwd)
	if err != nil {
		t.Fatal(err)
	}
	deps := dependencyPaths(t.Context(), spec)
	found := false
	want, err := os.Stat(filepath.Join(spec.root, "shared"))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range deps.dirs {
		if got, err := os.Stat(dir); err == nil && os.SameFile(got, want) {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("local replaced external module was not discovered")
	}
	before, err := watchFingerprint(spec, deps)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join("..", "shared", "shared.go"), "package shared\nfunc Add(a,b float64) float64 { return a+b }\n// changed\n")
	after, err := watchFingerprint(spec, deps)
	if err != nil || before == after {
		t.Fatal("local replaced external module changes were missed", err)
	}
	if err := run(t.Context(), []string{"build", "-offline", "-quiet", "-import", "example.com/shared", "-include", "Add"}); err != nil {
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

func TestHelpAndDoctorOnInvalidConfig(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "gonapi.toml"), "broken = [")
	if _, err := parseOptions("build", []string{"-h"}, root); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("help depended on config validity: %v", err)
	}
	if doctorJSONRequested([]string{"-name", "-json"}) || doctorJSONRequested([]string{"-json", "-json=false"}) || !doctorJSONRequested([]string{"--json"}) {
		t.Fatal("doctor JSON flag discovery confused an argument with an option")
	}
}

func TestDoctorBuildPaths(t *testing.T) {
	root := t.TempDir()
	spec, err := parseOptions("doctor", nil, root)
	if err != nil {
		t.Fatal(err)
	}
	report := newDoctorReport()
	checkBuildPaths(spec, &report)
	if !report.Ready {
		t.Fatal("empty project output should not be conflicting")
	}
	for _, reservation := range reservations(spec) {
		if err := os.MkdirAll(reservation, 0755); err != nil {
			t.Fatal(err)
		}
		report = newDoctorReport()
		checkBuildPaths(spec, &report)
		if report.Ready {
			t.Fatal("a current build reservation was not reported")
		}
		if err := os.Remove(reservation); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(root, "dist", "user-file"), "preserve this")
	report = newDoctorReport()
	checkBuildPaths(spec, &report)
	if report.Ready {
		t.Fatal("unowned output was not reported")
	}
	if _, err := os.Stat(filepath.Join(root, "dist", "user-file")); err != nil {
		t.Fatal("doctor altered user output")
	}
}

func TestDoctorManagedCacheMiss(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CACHE_HOME", root)
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("GONAPI_ZIG", "")
	spec, err := parseOptions("doctor", []string{"-compiler", "zig"}, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, offline := range []bool{false, true} {
		spec.build.Offline = offline
		report := newDoctorReport()
		checkCompiler(t.Context(), spec, spec.targets[0], &report)
		want := "warning"
		if offline {
			want = "error"
		}
		if len(report.Checks) == 0 || report.Checks[0].Code != "compiler" || report.Checks[0].Status != want {
			t.Fatalf("unexpected uncached compiler state: offline %v; %+v", offline, report)
		}
	}
}

func TestDoctorDarwinSDKCaveat(t *testing.T) {
	darwin, err := toolchain.Parse("darwin-arm64")
	if err != nil {
		t.Fatal(err)
	}
	linux, err := toolchain.Parse("linux-x64-gnu")
	if err != nil {
		t.Fatal(err)
	}
	report := newDoctorReport()
	checkDarwinSDK(linux, true, &report)
	if len(report.Checks) != 0 {
		t.Fatal("SDK caveat is Darwin-specific")
	}
	checkDarwinSDK(darwin, true, &report)
	if !report.Ready || len(report.Checks) != 1 || report.Checks[0].Code != "darwin-sdk" ||
		report.Checks[0].Target != darwin.ID || report.Checks[0].Status != "warning" ||
		!strings.Contains(report.Checks[0].Hint, "-compiler system") {
		t.Fatalf("unexpected SDK caveat: %+v", report)
	}
}

func TestWatchRetriesAfterReservationRecovery(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "gonapi.toml"), "[dev]\ninterval_ms = 100\n")
	spec, err := parseOptions("dev", []string{"-quiet"}, root)
	if err != nil {
		t.Fatal(err)
	}
	lock := spec.build.Out + ".gonapi-lock"
	if err := os.Mkdir(lock, 0755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	attempts := make(chan bool, 4)
	done := make(chan error, 1)
	go func() {
		done <- watchLoop(ctx, root, []string{"-quiet"}, spec,
			func(_ context.Context, _ string, o commandOptions) error {
				_, err := os.Lstat(o.build.Out + ".gonapi-lock")
				blocked := !os.IsNotExist(err)
				attempts <- blocked
				if blocked {
					return errors.New("output is reserved")
				}
				return nil
			},
			func(context.Context, commandOptions) watchPaths { return watchPaths{} })
	}()
	wait := func(want bool) {
		t.Helper()
		for {
			select {
			case got := <-attempts:
				if got == want {
					return
				}
			case <-ctx.Done():
				t.Fatalf("watch did not make expected attempt (blocked: %v)", want)
			}
		}
	}
	wait(true)
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	wait(false)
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
