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
