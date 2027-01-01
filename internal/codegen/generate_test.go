package codegen

import (
	"bytes"
	"go/parser"
	"go/token"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/quick"

	"github.com/mkusaka/gonapi/internal/compiler"
)

func TestGenerateAllCodecs(t *testing.T) {
	s := compiler.Type{Kind: "struct", Name: "User"}
	fields := []compiler.Field{}
	for _, kind := range strings.Fields("bool string int int8 int16 int32 int64 uint uint8 uint16 uint32 uint64 float32 float64 bytes") {
		fields = append(fields, compiler.Field{Type: compiler.Type{Kind: kind}})
	}
	for _, name := range strings.Fields("BufferView Int8Array Uint8Array Int16Array Uint16Array Int32Array Uint32Array Float32Array Float64Array BigInt64Array BigUint64Array") {
		fields = append(fields, compiler.Field{Type: compiler.Type{Kind: "typed", Name: name}})
	}
	for _, name := range strings.Fields("ptr map slice array") {
		fields = append(fields, compiler.Field{Type: compiler.Type{Kind: name, Elem: &s, Len: 3}})
	}
	p := &compiler.Package{
		Path:    "example.org/calculator",
		Structs: []compiler.Struct{{Name: "User", Fields: []compiler.Field{{GoName: "Name", JSName: "a?\"β", Optional: true, Type: compiler.Type{Kind: "string"}}}}},
		Funcs: []compiler.Func{
			{GoName: "All", JSName: "all", Params: fields, Result: s, Async: true, Throws: true},
			{GoName: "NewStore", JSName: "Store", Constructor: true},
			{GoName: "Get", Receiver: "Store", JSName: "get", Result: s},
		},
	}
	a, err := Generate(p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Generate(p)
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("source generation is not deterministic")
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "binding.go", a["binding.go"], 0); err != nil {
		t.Fatal(err)
	}
	source := string(a["binding.c"])
	for _, key := range []string{"goCall0(f)", "napi_define_class(", "napi_create_typedarray(", "napi_define_properties(", "napi_call_threadsafe_function("} {
		if !strings.Contains(source, key) {
			t.Errorf("missing %q", key)
		}
	}
	for _, name := range apiCall.FindAllString(source, -1) {
		name = strings.TrimSuffix(name, "(")
		if !strings.Contains(source, "#define "+name+" api.p_"+name+"\n") {
			t.Errorf("unresolved symbol: %s", name)
		}
	}
	if bytes.Contains(a["binding.go"], []byte("reflect.")) {
		t.Error("runtime must not depend on reflection")
	}
}

func TestRejectEmptyPackage(t *testing.T) {
	for _, p := range []*compiler.Package{nil, {}, {Path: "empty"}} {
		if _, err := Generate(p); err == nil {
			t.Error("expected package error")
		}
	}
}

// Each escaped byte is a three-digit octal constant, also recognized by Go.
// Round-trip arbitrary byte sequences through an independent string parser.
func roundTrip(s string) bool {
	text := literal(s)
	got, err := strconv.Unquote(text)
	return err == nil && s == got && !strings.ContainsAny(text, "?\n\r")
}
func TestLiteralRoundTrip(t *testing.T) {
	if err := quick.Check(roundTrip, nil); err != nil {
		t.Fatal(err)
	}
}
func FuzzLiteral(f *testing.F) {
	for _, s := range []string{"", "??/", "\\n", "A\x00B", "🙂\xff9", "foo\"bar"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !roundTrip(s) {
			t.Errorf("literal(%q) failed to round trip", s)
		}
	})
}

func TestSynchronousPackage(t *testing.T) {
	text := compiler.Type{Kind: "string"}
	p := &compiler.Package{
		Path:  "example.org/echo",
		Funcs: []compiler.Func{{GoName: "Echo", JSName: "echo", Params: []compiler.Field{{Type: text}}, Result: text}},
	}
	binding, err := Generate(p)
	if err != nil {
		t.Fatal(err)
	}
	goCode, cCode := string(binding["binding.go"]), string(binding["binding.c"])
	for _, unused := range []string{"goOpen", "goRelease", "goClose", "napi_create_threadsafe_function", "runtime/cgo"} {
		if strings.Contains(goCode, unused) || strings.Contains(cCode, unused) {
			t.Fatalf("unnecessary runtime code %q", unused)
		}
	}
	if !strings.Contains(goCode, "unsafe.StringData(original)") || !strings.Contains(goCode, `strings.Contains(string(value), "\uFFFD")`) || !strings.Contains(goCode, "f.direct = originalJS") {
		t.Fatal("missing lossless immutable string reuse guard")
	}
}

func TestLiteralIsNotABISymbol(t *testing.T) {
	if apiCall.MatchString(literal("napi_unknown(")) {
		t.Fatal("property name would generate a spurious ABI dependency")
	}
}

func TestWindowsBridgeTemplate(t *testing.T) {
	lf := asset("bridge.inc")
	windows := strings.ReplaceAll(lf, "\n", "\r\n")
	got := dynamic(normalizeAsset(windows))
	if got != dynamic(lf) || !strings.Contains(got, "static bool load_api(void)") {
		t.Fatal("Windows checkout did not produce the same Node-API resolver")
	}
}

func TestAllWindowsAssets(t *testing.T) {
	entries, err := files.ReadDir("assets")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		lf := asset(entry.Name())
		windows := strings.ReplaceAll(lf, "\n", "\r\n")
		if strings.Contains(lf, "\r\n") || normalizeAsset(windows) != lf {
			t.Errorf("line endings differ for %s", entry.Name())
		}
	}
}

func TestClassTransferUsesScopedObjectIdentity(t *testing.T) {
	p := &compiler.Package{
		Path: "example.org/classes",
		Funcs: []compiler.Func{
			{GoName: "NewCounter", JSName: "Counter", Constructor: true},
			{GoName: "Factory", JSName: "factory", Result: compiler.Type{Kind: "class", Name: "Counter", GoName: "*target.Counter"}},
		},
	}
	files, err := Generate(p)
	if err != nil {
		t.Fatal(err)
	}
	code := string(files["binding.c"])
	for _, unused := range []string{"napi_create_external", "napi_get_value_external"} {
		if strings.Contains(code, unused) {
			t.Errorf("class transfer must not allocate External wrappers: %s", unused)
		}
	}
	for _, want := range []string{
		"napi_create_object(e,&token)",
		"napi_strict_equals(e,arg,t->token,&same)!=napi_ok||!same",
		"#define napi_strict_equals api.p_napi_strict_equals",
		"o->transferring=previous;",
		"t->index!=index||!t->f->result_handle",
		"if(wrapped)transfer->result_handle=0;",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("missing class transfer invariant: %s", want)
		}
	}
}

func TestAsyncShutdownOwnsReferences(t *testing.T) {
	p := &compiler.Package{
		Path:  "example.org/work",
		Funcs: []compiler.Func{{GoName: "Work", JSName: "work", Async: true, Result: compiler.Type{Kind: "void"}}},
	}
	files, err := Generate(p)
	if err != nil {
		t.Fatal(err)
	}
	code := string(files["binding.c"])
	// Node-API deferreds can only be disposed by executing JS, which is
	// forbidden when terminating a Worker. Track deletable references instead.
	if strings.Contains(code, "napi_create_promise(") {
		t.Fatal("async callbacks must not retain unclosable deferreds")
	}
	for _, symbol := range []string{"napi_create_reference(", "napi_delete_reference(", "napi_add_env_cleanup_hook("} {
		if !strings.Contains(code, symbol) {
			t.Errorf("missing reference lifecycle operation %s", symbol)
		}
	}
}
