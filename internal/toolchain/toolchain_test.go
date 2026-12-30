package toolchain

import (
	"reflect"
	"testing"
	"testing/quick"
)

func TestTargets(t *testing.T) {
	for _, id := range []string{"linux-x64-gnu", "linux-arm64-gnu", "darwin-arm64", "win32-x64", "win32-arm64", "darwin-x64"} {
		a, e := Parse(id)
		if e != nil || a.ID != id {
			t.Fatal(id, e)
		}
	}
	if e := quick.Check(func(s string) bool {
		a, e := Parse(s)
		if e != nil {
			return true
		}
		b, e := Parse(a.ID)
		return e == nil && reflect.DeepEqual(a, b)
	}, nil); e != nil {
		t.Fatal(e)
	}
}
func TestOffline(t *testing.T) {
	t.Setenv("GONAPI_ZIG", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if _, e := Zig(t.Context(), true); e == nil {
		t.Fatal("unexpected install")
	}
}
