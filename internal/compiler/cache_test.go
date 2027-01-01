package compiler

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDependencyIdentity(t *testing.T) {
	app := packageListing{ImportPath: "example/app", BuildID: "root-a"}
	dep := packageListing{ImportPath: "example/dep", BuildID: "dep-a"}
	std := packageListing{ImportPath: "runtime/cgo", BuildID: "stdlib-a", Standard: true, CgoFiles: []string{"runtime.go"}}
	unsafe := packageListing{ImportPath: "unsafe", Standard: true}
	first := dependencyIdentity([]packageListing{std, dep, app, unsafe})
	if first == "" || first != dependencyIdentity([]packageListing{app, dep, std, unsafe}) {
		t.Fatal("identity missing or unordered")
	}
	dep.BuildID = "dep-b"
	if next := dependencyIdentity([]packageListing{app, dep, std, unsafe}); next == "" || next == first {
		t.Fatal("dependency change not tracked")
	}
	dep.CgoFiles = []string{"foreign.go"}
	if dependencyIdentity([]packageListing{app, dep}) != "" {
		t.Fatal("external native dependency allowed")
	}
	dep.CgoFiles = nil
	dep.SysoFiles = []string{"foreign.syso"}
	if dependencyIdentity([]packageListing{app, dep}) != "" {
		t.Fatal("external object file allowed")
	}
	dep.SysoFiles = nil
	dep.BuildID = ""
	if dependencyIdentity([]packageListing{app, dep}) != "" {
		t.Fatal("missing dependency identity accepted")
	}
}

func TestModuleIdentityTracksMetadataAndGoMod(t *testing.T) {
	mod := filepath.Join(t.TempDir(), "go.mod")
	if err := os.WriteFile(mod, []byte("module example.test/dep\ngo 1.27.5\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dep := packageListing{ImportPath: "example.test/dep", BuildID: "same", Module: &cacheModule{Path: "example.test/dep", Version: "v1.0.0", GoMod: mod}}
	first := dependencyIdentity([]packageListing{dep})
	if first == "" {
		t.Fatal("missing identity")
	}
	dep.Module.Version = "v1.0.1"
	second := dependencyIdentity([]packageListing{dep})
	if second == first {
		t.Fatal("module version not tracked")
	}
	if err := os.WriteFile(mod, []byte("module example.test/dep\ngo 1.27.5\ngodebug panicnil=1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if dependencyIdentity([]packageListing{dep}) == second {
		t.Fatal("go.mod content not tracked")
	}
}
