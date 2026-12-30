package pack

import (
	"bytes"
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
