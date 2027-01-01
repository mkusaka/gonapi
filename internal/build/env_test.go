package build

import (
	"slices"
	"testing"

	"github.com/mkusaka/gonapi/internal/toolchain"
)

func TestOfflineEnv(t *testing.T) {
	target, err := toolchain.Parse("")
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Compiler: "system", Offline: true}
	env, err := opts.Env(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"GOTOOLCHAIN=local", "GOPROXY=off", "GONOPROXY=none", "CGO_ENABLED=1", "GOOS=" + target.OS, "GOARCH=" + target.Arch} {
		if !slices.Contains(env, want) {
			t.Errorf("missing environment setting %q", want)
		}
	}
}

func TestMultiTargetAutoUsesManagedCompiler(t *testing.T) {
	targets := []toolchain.Target{{OS: "linux"}, {OS: "windows"}}
	for _, tc := range []struct {
		compiler string
		count    int
		want     string
	}{
		{"auto", 2, "zig"}, {"", 2, "zig"}, {"auto", 1, "auto"}, {"system", 2, "system"},
	} {
		got := (Options{Compiler: tc.compiler}).ForTargets(targets[:tc.count])
		if got.Compiler != tc.want {
			t.Fatal(tc, got.Compiler)
		}
	}
}

func TestDarwinSDKHint(t *testing.T) {
	env := []string{`CC="/managed/zig" cc -target aarch64-macos`}
	if nativeLinkHint("darwin-arm64", env, "unable to find dynamic system library 'resolv'") == "" {
		t.Fatal("missing managed macOS SDK guidance")
	}
	if nativeLinkHint("darwin-arm64", nil, "unable to find dynamic system library 'resolv'") != "" ||
		nativeLinkHint("linux-x64-gnu", env, "unable to find dynamic system library 'resolv'") != "" ||
		nativeLinkHint("darwin-arm64", env, "other compile error") != "" {
		t.Fatal("unrelated error should not imply a managed macOS SDK limitation")
	}
}
