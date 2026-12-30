package compiler

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

func TestLoadWithBuildTags(t *testing.T) {
	p, err := LoadWith("testdata/widget", Options{Tags: []string{"custom"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "widget" || !strings.HasSuffix(p.Path, "/widget") {
		t.Fatal("wrong package")
	}
	const want = `export declare class Counter {
  constructor(initial: number);
  increment(delta: number): number;
}
export interface Record {
  id: bigint;
  "display-name"?: string;
  label: number | null;
}
export interface Group {
  records: Array<Record>;
}
export declare function custom(): void;
export declare function fetchURL(id: bigint, data: Uint8Array, options?: { signal?: AbortSignal }): Promise<Group>;
export declare function fold(arr: Float64Array, ...extra: Array<number>): number;
export declare function raw(): import("node:buffer").Buffer;
export declare function clear(): void;
`
	if got := p.DTS(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	f := p.Funcs[1]
	if !f.Throws || !f.Async || f.Result.GoType() != "target.Group" || f.Params[1].Type.GoType() != "[]byte" {
		t.Errorf("incorrect async IR: %+v", f)
	}
}

func TestLoadAllowlist(t *testing.T) {
	p, err := LoadWith(".", Options{ImportPath: "./testdata/widget", Include: []string{"Plain"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.DTS() != "export declare function plain(a: number, b: number): Record<string, Array<boolean>>;\n" {
		t.Fatal(p.DTS())
	}
	if got := p.Funcs[0].Result.GoType(); got != "map[string][2]bool" {
		t.Fatal(got)
	}
}

func fixture(t testing.TB, source string, include ...string) (*Package, error) {
	t.Helper()
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, "sample.go", "package sample\n"+source, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	files := []*ast.File{file}
	pkg, err := new(types.Config).Check("sample", fs, files, nil)
	if err != nil {
		t.Fatal(err)
	}
	return analyze(fs, files, pkg, include)
}

func TestInvalidDeclarations(t *testing.T) {
	for _, tc := range []struct{ src, reason string }{
		{"//napi:typo\nfunc F(){}", "unknown napi"},
		{"//napi:export\nfunc F[T any](x T){}", "non-generic"},
		{"//napi:export\nfunc hidden(){}", "exported"},
		{"//napi:export\nfunc A(x chan string){}", "unsupported binding"},
		{"//napi:export\nfunc A()(int32,int32){return 1,2}", "at most one"},
		{"//napi:export name=9a\nfunc F(){}", "invalid JavaScript"},
		{"//napi:export\nfunc Class(){}", "invalid JavaScript"},
		{"//napi:export\nfunc URL(){}\n//napi:export\nfunc Url(){}", "duplicate JavaScript"},
		{"//napi:export\n//napi:export\nfunc A(){}", "multiple napi"},
		{"type D struct{ID string;Id int}\n//napi:export\nfunc A(d D){}", "duplicate property"},
		{"type D struct{D *D}\n//napi:export\nfunc A(d D){}", "recursive struct"},
		{"type D struct{}\n//napi:method\nfunc(d D) A(){}", "requires napi:class"},
		{"//napi:class\ntype D struct{}\n//napi:export\nfunc A(d *D){}", "only as a method"},
		{"//napi:constructor\nfunc Make() int{return 0}", "class pointer"},
		{"//napi:class\ntype D struct{}", "requires a napi:constructor"},
		{"func A(){}", "no exports"},
	} {
		_, err := fixture(t, tc.src)
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: want %q; got %v", tc.src, tc.reason, err)
		}
	}
}

func TestVariadicAndUnnamed(t *testing.T) {
	p, err := fixture(t, "//napi:export\nfunc Add(_ int32, class uint64, args ...byte) *string{return nil}")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.DTS(); got != "export declare function add(arg0: number, arg1: bigint, ...args: Array<number>): string | null;\n" {
		t.Fatal(got)
	}
	if !p.Funcs[0].Variadic || p.Funcs[0].Params[2].Type.GoType() != "[]uint8" {
		t.Fatal("byte variadic treated as Buffer")
	}
}

func BenchmarkDTS(b *testing.B) {
	p, err := fixture(b, "type Row struct{ID int; Name string}\n//napi:export\nfunc Records(rows []Row) []Row{return rows}")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		p.DTS()
	}
}

func TestShadowedBuiltins(t *testing.T) {
	p, err := fixture(t, "type Record struct{Index map[string]int}\n//napi:export\nfunc Row() Record{return Record{}}")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.DTS(), "index: globalThis.Record<string, number>;") {
		t.Fatal(p.DTS())
	}
}

func TestImportStandardLibrary(t *testing.T) {
	p, err := LoadWith(".", Options{ImportPath: "strings", Include: []string{"TrimSpace", "HasPrefix"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Path != "strings" || len(p.Funcs) != 2 || !strings.Contains(p.DTS(), "function trimSpace(") || !strings.Contains(p.DTS(), "function hasPrefix(") {
		t.Fatal(p.DTS())
	}
}

func TestConcreteAlias(t *testing.T) {
	p, err := LoadWith(".", Options{ImportPath: "github.com/mkusaka/gonapi/examples/generic"})
	if err != nil {
		t.Fatal(err)
	}
	const want = `export interface IntBounds {
  min: number;
  max: number;
}
export declare function measure(values: Array<number>): IntBounds;
export declare function contains(b: IntBounds, value: number): boolean;
`
	if p.DTS() != want || p.Funcs[0].Result.GoType() != "target.IntBounds" {
		t.Fatal(p.DTS())
	}
}

func TestModuleNamespace(t *testing.T) {
	for _, name := range []string{"then", "globalThis", "__esModule"} {
		_, err := fixture(t, "//napi:export name="+name+"\nfunc F(){}")
		if err == nil || !strings.Contains(err.Error(), "reserved module") {
			t.Fatalf("reserved export %q: %v", name, err)
		}
	}
	const base = `//napi:class
type C struct{}
//napi:constructor
func NewC()*C {return &C{}}
//napi:method
func (c *C) Read(){}
`
	for _, decl := range []string{
		"//napi:export name=C\nfunc Alias(){}",
		"//napi:method name=read\nfunc(c *C) Read2(){}",
		"//napi:constructor\nfunc Other()*C{return &C{}}",
	} {
		_, err := fixture(t, base+decl)
		if err == nil || !strings.Contains(err.Error(), "duplicate JavaScript export") {
			t.Errorf("want duplicate: %v", err)
		}
	}
	if _, err := fixture(t, base+"//napi:export\nfunc Read(){}"); err != nil {
		t.Fatal(err)
	}
}

func TestAnonymousParameters(t *testing.T) {
	p, err := fixture(t, "//napi:export\nfunc F(arg1 int, _ int, arg1__ int, options int, _ int){}")
	if err != nil {
		t.Fatal(err)
	}
	const want = "export declare function f(arg1: number, arg1_: number, arg1__: number, arg3: number, arg4: number): void;\n"
	if p.DTS() != want {
		t.Fatal(p.DTS())
	}
}

func TestAllowlistErrors(t *testing.T) {
	for _, include := range [][]string{{"F", "F"}, {"Missing"}, {"private"}} {
		_, err := fixture(t, "func F(){};func private(){}", include...)
		if err == nil {
			t.Fatalf("accepted invalid allowlist %+v", include)
		}
	}
}

func TestGenericRequiresAlias(t *testing.T) {
	_, err := fixture(t, "type Box[T any] struct{Value T}\n//napi:export\nfunc F(x Box[int32]){}")
	if err == nil || !strings.Contains(err.Error(), "unsupported binding type") {
		t.Fatal(err)
	}
}

func TestCancelledLoad(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := LoadWithContext(ctx, ".", Options{}); err != context.Canceled {
		t.Fatal(err)
	}
}
