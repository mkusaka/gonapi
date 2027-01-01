package pack

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/mkusaka/gonapi/internal/compiler"
	"github.com/mkusaka/gonapi/internal/toolchain"
)

func TestSplit(t *testing.T) {
	target, err := toolchain.Parse("linux-arm64")
	if err != nil {
		t.Fatal(err)
	}
	meta := Meta{Name: "@org/example", Version: "1.0.0-rc.1"}
	p := &compiler.Package{Name: "example", Funcs: []compiler.Func{{JSName: "binding", Result: compiler.Type{Kind: "void"}}}}
	files, err := Files(p, meta, []toolchain.Target{target})
	if err != nil {
		t.Fatal(err)
	}
	manifest := files["package.json"]
	if !bytes.Contains(manifest, []byte(`"@org/example-linux-arm64-gnu": "1.0.0-rc.1"`)) || bytes.Index(manifest, []byte(`"types": "./`)) > bytes.Index(manifest, []byte(`"import"`)) {
		t.Fatal(string(manifest))
	}
	if !strings.Contains(string(files["index.mjs"]), "fn0 as binding") {
		t.Fatal("ESM import collision")
	}
	if got := Platform(meta, target); got.Libc[0] != "glibc" || got.CPU[0] != "arm64" {
		t.Fatal(got)
	}
}
func TestInvalidPackage(t *testing.T) {
	for _, m := range []Meta{{Name: "../x", Version: "1.0.0"}, {Name: "bad", Version: "1.0"}, {Name: "@scope/x", Version: "01.2.0"}, {Name: "ABC", Version: "1.0.0"}} {
		if m.Validate() == nil {
			t.Fatal(m)
		}
	}
}

func TestNotices(t *testing.T) {
	for _, file := range []string{"../../LICENSE", "../codegen/assets/LICENSE"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(notices, strings.TrimSpace(string(data))) {
			t.Fatalf("update component notices for %s", file)
		}
	}
	if !strings.Contains(notices, "The Go Authors") {
		t.Fatal("missing Go notice")
	}
}

func TestSingleAndSplitMetadata(t *testing.T) {
	target, err := toolchain.Parse("linux-x64-gnu")
	if err != nil {
		t.Fatal(err)
	}
	p := &compiler.Package{Name: "app"}
	meta := Meta{Name: "@demo/app", Version: "0.1.0", Description: "demo", License: "MIT", Repository: "github:demo/app", Homepage: "https://example.org", Author: "Demo"}
	for _, test := range []struct {
		meta    Meta
		targets []toolchain.Target
		direct  bool
	}{
		{meta.ForTarget(target), nil, true},
		{meta, []toolchain.Target{target}, false},
	} {
		files, err := Files(p, test.meta, test.targets)
		if err != nil {
			t.Fatal(err)
		}
		var got Meta
		if err := json.Unmarshal(files["package.json"], &got); err != nil {
			t.Fatal(err)
		}
		if got.Engines["node"] != MinimumNodeVersion || got.Description != meta.Description || got.Author != meta.Author || got.Repository != meta.Repository || got.License != meta.License || got.Homepage != meta.Homepage {
			t.Fatal(got)
		}
		if test.direct {
			if len(got.OS) != 1 || got.OS[0] != "linux" || len(got.CPU) != 1 || got.CPU[0] != "x64" || len(got.Libc) != 1 || got.Libc[0] != "glibc" {
				t.Fatal(got)
			}
			if string(files["index.js"]) != "'use strict'\nmodule.exports = require('./addon.node')\n" {
				t.Fatal("changed qualification loader")
			}
		} else if len(got.OS)+len(got.CPU)+len(got.Libc) != 0 {
			t.Fatal(got)
		}
	}
	platform := Platform(meta, target)
	if platform.License != meta.License || platform.Engines["node"] != MinimumNodeVersion || platform.CPU[0] != "x64" || platform.Name != meta.Name+"-"+target.ID {
		t.Fatal(platform)
	}
}

func TestExplicitApplicationLicense(t *testing.T) {
	target, err := toolchain.Parse("darwin-arm64")
	if err != nil {
		t.Fatal(err)
	}
	p := &compiler.Package{Name: "app"}
	meta := Meta{Name: "app", Version: "1.0.0", License: "MIT", ApplicationLicense: []byte("selected license")}
	roots, err := Files(p, meta, []toolchain.Target{target})
	if err != nil {
		t.Fatal(err)
	}
	for _, files := range []map[string][]byte{roots, PlatformFiles(meta, target)} {
		if !bytes.Equal(files["LICENSE"], meta.ApplicationLicense) {
			t.Fatal("license absent")
		}
		var manifest Meta
		if err := json.Unmarshal(files["package.json"], &manifest); err != nil {
			t.Fatal(err)
		}
		if manifest.License != meta.License || bytes.Contains(files["package.json"], meta.ApplicationLicense) {
			t.Fatal("unexpected license metadata")
		}
		found := false
		for _, file := range manifest.Files {
			if file == "LICENSE" {
				found = true
			}
		}
		if !found {
			t.Fatal("application license missing from package allowlist")
		}
	}
}

func TestAsyncRuntimeESM(t *testing.T) {
	p := &compiler.Package{Name: "app", Funcs: []compiler.Func{{JSName: "work", Result: compiler.Type{Kind: "void"}, Async: true}}}
	files, err := Files(p, Meta{Name: "app"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files["index.mjs"]), "export const $gonapi = binding.$gonapi") {
		t.Fatal("missing async runtime ESM export")
	}
	p.Funcs[0].Async = false
	files, err = Files(p, Meta{Name: "app"}, nil)
	if err != nil || strings.Contains(string(files["index.mjs"]), "$gonapi") {
		t.Fatal("sync-only package exposed async runtime", err)
	}
}

func TestStreamSubpath(t *testing.T) {
	target, err := toolchain.Parse("linux-x64-gnu")
	if err != nil {
		t.Fatal(err)
	}
	p := &compiler.Package{Name: "app"}
	meta := Meta{Name: "app"}
	names := []string{"stream.cjs", "stream.mjs", "stream.d.cts", "stream.d.mts"}
	for _, targets := range [][]toolchain.Target{nil, {target}} {
		files, err := Files(p, meta, targets)
		if err != nil {
			t.Fatal(err)
		}
		var got Meta
		if err := json.Unmarshal(files["package.json"], &got); err != nil {
			t.Fatal(err)
		}
		if got.Exports == nil || got.Exports.Main.Types != "./index.d.ts" || got.Exports.Stream.Import != (StreamEntry{"./stream.d.mts", "./stream.mjs"}) || got.Exports.Stream.Require != (StreamEntry{"./stream.d.cts", "./stream.cjs"}) {
			t.Fatal("incorrect stream export conditions")
		}
		for _, name := range names {
			found := false
			for _, file := range got.Files {
				found = found || file == name
			}
			if !found || len(files[name]) == 0 {
				t.Fatalf("missing stream asset %s", name)
			}
		}
		if !bytes.Equal(files["stream.d.cts"], files["stream.d.mts"]) {
			t.Fatal("module formats disagree in declared API")
		}
		if bytes.Contains(files["stream.cjs"], []byte("addon.node")) || bytes.Contains(files["stream.mjs"], []byte("index.js")) {
			t.Fatal("stream adapter loads native binding")
		}
	}
	platform := PlatformFiles(meta, target)
	var got Meta
	if err = json.Unmarshal(platform["package.json"], &got); err != nil {
		t.Fatal(err)
	}
	if got.Exports != nil {
		t.Fatal("platform dependency exports a root helper")
	}
	for _, name := range names {
		if _, ok := platform[name]; ok {
			t.Fatalf("platform contains root helper %s", name)
		}
	}
}
