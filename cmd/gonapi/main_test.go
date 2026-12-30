package main

import (
	"os"
	"testing"
)

func TestScaffold(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := run(t.Context(), []string{"new", "app"}); err != nil {
		t.Fatal(err)
	}
	t.Chdir("app")
	if err := run(t.Context(), []string{"init"}); err == nil {
		t.Fatal("replaced configuration")
	}
	if err := run(t.Context(), []string{"gen", "-offline", "-compiler", "system"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dist/package.json", "dist/index.d.ts", "dist/index.mjs"} {
		if _, err := os.Stat(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(t.Context(), []string{"clean"}); err != nil {
		t.Fatal(err)
	}
}
func TestBadFlags(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, a := range [][]string{{"build", "-target", "bad"}, {"pack", "-target", "linux-amd64,linux-x64"}, {"pack", "-target", "darwin-arm64", "-all"}, {"bogus"}, {"init", "extra"}} {
		if run(t.Context(), a) == nil {
			t.Fatal(a)
		}
	}
	for _, cfg := range []string{"[build]\nnapi_version=9", "[package]\nunknown=true"} {
		if err := os.WriteFile("gonapi.toml", []byte(cfg), 0644); err != nil {
			t.Fatal(err)
		}
		if run(t.Context(), []string{"gen"}) == nil {
			t.Fatal(cfg)
		}
	}
}

func TestListFlags(t *testing.T) {
	t.Chdir(t.TempDir())
	names, err := splitList("include", " TrimSpace, HasPrefix ")
	if err != nil || len(names) != 2 || names[0] != "TrimSpace" || names[1] != "HasPrefix" {
		t.Fatalf("invalid parsed functions %v %v", names, err)
	}
	for _, args := range [][]string{
		{"test", "-all"},
		{"dev", "-all"},
		{"explain", "-target", "linux-x64,darwin-arm64"},
		{"pack", "-target", "linux-x64,"},
		{"build", "-include", "foo,,bar"},
		{"gen", "-tags", "a, "},
	} {
		if err := run(t.Context(), args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestCustomTags(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := run(t.Context(), []string{"new", "sample"}); err != nil {
		t.Fatal(err)
	}
	t.Chdir("sample")
	const tagged = "//go:build custom\n\npackage addon\n\n//napi:export\nfunc Tagged() {}\n"
	if err := os.WriteFile("tagged.go", []byte(tagged), 0644); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), []string{"gen", "-offline", "-compiler", "system", "-tags", "custom", "-include", "Tagged"}); err != nil {
		t.Fatal(err)
	}
	dts, err := os.ReadFile("dist/index.d.ts")
	if err != nil || string(dts) != "export declare function tagged(): void;\n" {
		t.Fatalf("unexpected declarations %q %v", dts, err)
	}
}
