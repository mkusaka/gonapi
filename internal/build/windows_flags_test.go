package build

import "testing"

func TestReleaseFlags(t *testing.T) {
	const base = "-ldflags=-s -w"
	const reproducible = base + " -buildid= -extldflags=-Wl,--strip-all,-Brepro"
	managed := []string{`CC="zig" cc -target x86_64-windows-gnu`}
	for _, test := range []struct {
		target string
		env    []string
		want   string
	}{
		{"win32-x64", managed, reproducible},
		{"win32-x64", []string{"CC=gcc"}, base},
		{"win32-x64", nil, base},
		{"win32-x64", []string{`CXX="zig" c++ -target x86_64-windows-gnu`}, base},
		{"linux-x64-gnu", managed, base},
		{"darwin-arm64", managed, base},
	} {
		if got := releaseFlags(test.target, test.env); got != test.want {
			t.Errorf("release flags for %s = %q, want %q", test.target, got, test.want)
		}
	}
}
