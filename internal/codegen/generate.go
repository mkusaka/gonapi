// Package codegen emits a self-contained c-shared main package. It consumes
// the same resolved signatures as the TypeScript generator.
package codegen

import (
	"embed"
	"fmt"
	"go/format"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mkusaka/gonapi/internal/compiler"
)

//go:embed assets/*
var files embed.FS

func asset(name string) string {
	b, err := files.ReadFile("assets/" + name)
	if err != nil {
		panic(err)
	}
	return normalizeAsset(string(b))
}

// The embedded checkout may have CRLF endings on Windows. Template markers
// and generated headers must be identical across checkout configurations.
func normalizeAsset(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

type generator struct {
	c, goSrc      strings.Builder
	ids           map[string]int
	fields        map[string][]compiler.Field
	typed         bool
	classes       map[string]int
	async         bool
	stringAlias   bool
	callback      bool
	callbackCases []callbackCodecs
}

func (g *generator) C(pattern string, args ...any)  { fmt.Fprintf(&g.c, pattern+"\n", args...) }
func (g *generator) Go(pattern string, args ...any) { fmt.Fprintf(&g.goSrc, pattern+"\n", args...) }

// Generate accepts a validated, acyclic IR from compiler.Load.
func Generate(p *compiler.Package) (map[string][]byte, error) {
	if p == nil || p.Path == "" || len(p.Funcs) == 0 {
		return nil, fmt.Errorf("empty binding package")
	}
	g := generator{ids: map[string]int{}, fields: map[string][]compiler.Field{}}
	g.classes = make(map[string]int)
	for _, f := range p.Funcs {
		g.async = g.async || f.Async
		for _, param := range f.Params {
			g.callback = g.callback || param.Type.Kind == "callback"
		}
		if f.Constructor {
			id := len(g.classes)
			g.classes[f.JSName] = id
			g.C("static char marker%d;", id)
			g.C("static napi_value dispose%d(napi_env e,napi_callback_info info){const napi_type_tag tag={(uintptr_t)&api,(uintptr_t)&marker%d};return class_dispose(e,info,&tag);}", id, id)
		}
	}
	for _, s := range p.Structs {
		g.fields[s.Name] = s.Fields
	}
	for i, f := range p.Funcs {
		g.function(i, f)
	}
	g.emitCallbacks()
	g.register(p)
	imports := "target " + strconv.Quote(p.Path) + "\n\"errors\""
	for _, pkg := range p.Imports {
		imports += "\n" + pkg.Alias + " " + strconv.Quote(pkg.Path)
	}
	if g.stringAlias {
		imports += "\n\"strings\""
	}
	if g.typed {
		imports += "\nnapi \"github.com/mkusaka/gonapi/napi\""
	}
	bridge := asset("bridge.inc")
	if g.callback {
		bridge += asset("callbacks.inc")
	}
	runtime := asset("runtime.gotxt") + "\n" + asset("bounds.gotxt") + "\n"
	if len(g.classes) > 0 || g.async {
		imports += "\n\"runtime/cgo\"\n\"sync\""
	}
	if len(g.classes) > 0 {
		bridge = "#define GONAPI_CLASSES\n" + bridge + asset("classes.inc")
		runtime += asset("classes.gotxt") + "\n"
	}
	if g.async {
		imports += "\n\"context\"\n\"sync/atomic\""
		bridge += asset("async.inc")
		runtime += asset("async.gotxt") + "\n"
	}
	src := strings.Replace(runtime, "IMPORTS", imports, 1) + g.goSrc.String()
	formatted, err := format.Source([]byte(src))
	if err != nil {
		return nil, fmt.Errorf("format generated wrapper: %w", err)
	}
	generated := map[string][]byte{"binding.go": formatted, "binding.c": []byte(dynamic(bridge + "\n" + g.c.String()))}
	for _, name := range []string{"node_api.h", "node_api_types.h", "js_native_api.h", "js_native_api_types.h", "wire.h", "LICENSE"} {
		dest := name
		if dest == "LICENSE" {
			dest = "NODE-API-LICENSE"
		}
		generated[dest] = []byte(asset(name))
	}
	return generated, nil
}

var apiCall = regexp.MustCompile(`\bnapi_[a-z0-9_]+\(`)

// Use the vendored headers for prototypes, not a link-time dependency.
// A table is published atomically, once per shared library, including
// concurrent initialization by different Node worker environments.
func dynamic(src string) string {
	names := apiCall.FindAllString(src, -1)
	slices.Sort(names)
	names = slices.Compact(names)
	var b strings.Builder
	b.WriteString("typedef struct {\n")
	for _, key := range names {
		n := strings.TrimSuffix(key, "(")
		fmt.Fprintf(&b, "  __typeof__(&%s) p_%s;\n", n, n)
	}
	b.WriteString("} symbols;\nstatic symbols api;\nstatic atomic_int loaded;\nstatic bool load_api(void){\n int initial=0;\n if (atomic_compare_exchange_strong(&loaded,&initial,1)){\n  if (!pin_runtime()){atomic_store(&loaded,-1);return false;}\n")
	for _, key := range names {
		n := strings.TrimSuffix(key, "(")
		fmt.Fprintf(&b, "  if (!(api.p_%[1]s=(__typeof__(api.p_%[1]s))SYMBOL(\"%[1]s\"))) {atomic_store(&loaded,-1); return false;}\n", n)
	}
	b.WriteString("  atomic_store(&loaded,2);\n }\n while(atomic_load(&loaded)==1) {}\n return atomic_load(&loaded)==2;\n}\n")
	for _, key := range names {
		n := strings.TrimSuffix(key, "(")
		fmt.Fprintf(&b, "#define %[1]s api.p_%[1]s\n", n)
	}
	return strings.Replace(src, "API_DECLS\n", "\n"+b.String(), 1)
}

// Escape individual bytes with fixed-width octal to avoid C hex escape
// consumption and trigraph expansion for arbitrary UTF-8 property names.
func literal(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(s) {
		c := s[i]
		if c >= ' ' && c < 127 && c != '"' && c != '\\' && c != '?' && c != '(' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "\\%03o", c)
		}
	}
	b.WriteByte('"')
	return b.String()
}
