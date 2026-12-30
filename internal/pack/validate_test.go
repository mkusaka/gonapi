package pack

import (
	"strings"
	"testing"

	"github.com/mkusaka/gonapi/internal/compiler"
	"github.com/mkusaka/gonapi/internal/toolchain"
)

func TestPackageNames(t *testing.T) {
	for _, name := range []string{"example", "@org/example", "@org/fs", "@org/crypto", "0", "example.e-x_2", strings.Repeat("a", 214)} {
		if !validPackageName(name) {
			t.Errorf("rejected %q", name)
		}
	}
	for _, name := range []string{"", "node_modules", "favicon.ico", "fs", "crypto", "worker_threads", "zlib", "@/x", "@org/", "@org/x/y", "@org/Name", "_private", ".hidden", "URL", "with space", "foo%2fbar", strings.Repeat("a", 215)} {
		if validPackageName(name) {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestVersionBounds(t *testing.T) {
	for _, v := range []string{"0.0.0", "1.2.3-0.0", "1.2.3-00a.0-alpha", "1.2.3--", "9007199254740991.0.0", "1.2.3-" + strings.Repeat("a", 250)} {
		if !validVersion(v) {
			t.Errorf("rejected %q", v)
		}
	}
	for _, v := range []string{"1.2.3-00", "1.2.3-rc.01", "1.2.3-rc..1", "1.2.3-.1", "1.2.3-", "1.2.3-alpha.", "01.2.3", "1.2.03", "1.2.3+metadata", "1.2.3-rc+meta", "1.2.3\n", "0.9007199254740992.0", "0.0.9007199254740992", "1.2.3-" + strings.Repeat("a", 251)} {
		if validVersion(v) {
			t.Errorf("accepted %q", v)
		}
	}
}

func TestPlatformSuffixCountsTowardLimit(t *testing.T) {
	target, err := toolchain.Parse("linux-arm64")
	if err != nil {
		t.Fatal(err)
	}
	meta := Meta{Name: strings.Repeat("a", 214-len(target.ID)-1), Version: "0.0.1"}
	makeFiles := func() error { _, err := Files(&compiler.Package{}, meta, []toolchain.Target{target}); return err }
	if err := makeFiles(); err != nil {
		t.Fatal(err)
	}
	meta.Name += "a"
	if err := makeFiles(); err == nil {
		t.Fatal("accepted oversized platform name")
	}
}
