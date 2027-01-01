package compiler

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Write directly into a shared builder so deeply nested types do not create
// successively larger temporary strings.
type declarationWriter struct {
	strings.Builder
	local   map[string]bool
	results map[string]string
}

func (w *declarationWriter) builtin(name string) {
	if w.local[name] {
		w.WriteString("globalThis.")
	}
	w.WriteString(name)
}

func (w *declarationWriter) typ(t Type, output bool) {
	switch t.Kind {
	case "void", "string":
		w.WriteString(t.Kind)
	case "bool":
		w.WriteString("boolean")
	case "uint64", "int64":
		w.WriteString("bigint")
	case "bytes":
		if output {
			w.WriteString("import(\"node:buffer\").Buffer")
		} else {
			w.builtin("Uint8Array")
		}
	case "struct":
		if name := w.results[t.Name]; output && name != "" {
			w.WriteString(name)
		} else {
			w.WriteString(t.Name)
		}
	case "named":
		w.typ(*t.Elem, output)
	case "class":
		w.WriteString(t.Name + " | null")
	case "callback":
		w.WriteString("(value: ")
		w.typ(*t.Elem, true)
		w.WriteString(") => ")
		w.typ(t.Tuple[0], false)
	case "date":
		w.builtin("Date")
	case "typed":
		if t.Name == "BufferView" {
			w.builtin("Uint8Array")
		} else {
			w.builtin(t.Name)
		}
	case "ptr":
		w.typ(*t.Elem, output)
		w.WriteString(" | null")
	case "map":
		w.builtin("Record")
		w.WriteString("<string, ")
		w.typ(*t.Elem, output)
		w.WriteByte('>')
	case "array", "slice":
		w.builtin("Array")
		w.WriteByte('<')
		w.typ(*t.Elem, output)
		w.WriteByte('>')
	case "tuple":
		w.WriteByte('[')
		for i, elem := range t.Tuple {
			if i > 0 {
				w.WriteString(", ")
			}
			w.typ(elem, output)
		}
		w.WriteByte(']')
	default:
		w.WriteString("number")
	}
}

func (w *declarationWriter) signature(f *Func) {
	if f.Constructor {
		w.WriteString("constructor")
	} else {
		w.WriteString(f.JSName)
	}
	w.WriteByte('(')
	for i, p := range f.Params {
		if i > 0 {
			w.WriteString(", ")
		}
		if f.Variadic && i == len(f.Params)-1 {
			w.WriteString("...")
		}
		w.WriteString(p.JSName)
		w.WriteString(": ")
		w.typ(p.Type, false)
	}
	if f.Async && !f.Variadic {
		if len(f.Params) > 0 {
			w.WriteString(", ")
		}
		w.WriteString("options?: { signal?: ")
		w.builtin("AbortSignal")
		w.WriteString(" }")
	}
	if f.Constructor {
		w.WriteString(");\n")
		return
	}
	w.WriteString("): ")
	if f.Async {
		w.builtin("Promise")
		w.WriteByte('<')
	}
	w.typ(f.Result, true)
	if f.Async {
		w.WriteByte('>')
	}
	w.WriteString(";\n")
}

func (w *declarationWriter) field(f Field, output bool) {
	w.WriteString("  ")
	if identifier(f.JSName) {
		w.WriteString(f.JSName)
	} else {
		quoted, _ := json.Marshal(f.JSName)
		w.Write(quoted)
	}
	if f.Optional && !output {
		w.WriteByte('?')
	}
	w.WriteString(": ")
	w.typ(f.Type, output)
	w.WriteString(";\n")
}

// Output types differ only where a codec always emits a field that may be
// absent on input, or where bytes become Node Buffers (possibly nested).
// Compute this property transitively over the acyclic record graph.
func (p *Package) outputNames(used map[string]bool) map[string]string {
	fields := make(map[string][]Field, len(p.Structs))
	for _, s := range p.Structs {
		fields[s.Name] = s.Fields
	}
	memo := map[string]bool{}
	active := map[string]bool{}
	var differs func(Type) bool
	differs = func(t Type) bool {
		switch t.Kind {
		case "bytes":
			return true
		case "struct":
			if known, ok := memo[t.Name]; ok {
				return known
			}
			if active[t.Name] {
				return false
			}
			active[t.Name] = true
			for _, f := range fields[t.Name] {
				if f.Optional || differs(f.Type) {
					memo[t.Name] = true
					break
				}
			}
			delete(active, t.Name)
			return memo[t.Name]
		}
		return t.Elem != nil && differs(*t.Elem)
	}
	results := map[string]string{}
	for _, s := range p.Structs {
		if s.Class || !differs(Type{Kind: "struct", Name: s.Name}) {
			continue
		}
		base := s.Name + "Result"
		name := base
		for i := 2; used[name]; i++ {
			name = base + strconv.Itoa(i)
		}
		used[name] = true
		results[s.Name] = name
	}
	return results
}

// DTS renders the JavaScript surface without exposing the native package path.
func (p *Package) DTS() string {
	names := make(map[string]bool, len(p.Structs))
	for i := range p.Structs {
		names[p.Structs[i].Name] = true
	}
	w := declarationWriter{local: names, results: p.outputNames(names)}
	w.Grow(80 * (len(p.Structs) + len(p.Funcs)))
	byClass := map[string][]*Func{}
	for i := range p.Funcs {
		f := &p.Funcs[i]
		switch {
		case f.Constructor:
			byClass[f.JSName] = append(byClass[f.JSName], f)
		case f.Receiver != "":
			byClass[f.Receiver] = append(byClass[f.Receiver], f)
		}
	}
	for _, s := range p.Structs {
		if s.Class {
			w.WriteString("export declare class " + s.Name + " {\n")
			w.WriteString("  private readonly __gonapiBrand: void;\n")
			for _, f := range byClass[s.Name] {
				w.WriteString("  ")
				w.signature(f)
			}
			w.WriteString("  dispose(): void;\n")
		} else {
			w.WriteString("export interface " + s.Name + " {\n")
			for _, field := range s.Fields {
				w.field(field, false)
			}
		}
		w.WriteString("}\n")
		if result := w.results[s.Name]; result != "" {
			w.WriteString("export interface " + result + " {\n")
			for _, field := range s.Fields {
				w.field(field, true)
			}
			w.WriteString("}\n")
		}
	}
	for i := range p.Funcs {
		f := &p.Funcs[i]
		if !f.Constructor && f.Receiver == "" {
			w.WriteString("export declare function ")
			w.signature(f)
		}
	}
	for _, f := range p.Funcs {
		if f.Async {
			w.WriteString("export declare const $gonapi: {\n  configure(options: { maxPending?: number; maxConcurrency?: number; maxInputBytes?: number }): void;\n  stats(): { pending: number; running: number; waiting: number; maxPending: number; maxConcurrency: number; maxInputBytes: number; admitted: bigint; setupRejected: bigint; delivered: bigint; failed: bigint };\n};\n")
			break
		}
	}
	return w.String()
}
