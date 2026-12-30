package compiler

import (
	"encoding/json"
	"strings"
)

// Write directly into a shared builder so deeply nested types do not create
// successively larger temporary strings.
type declarationWriter struct {
	strings.Builder
	local map[string]bool
}

func (w *declarationWriter) builtin(name string) {
	if w.local[name] {
		w.WriteString("globalThis.")
	}
	w.WriteString(name)
}

func (w *declarationWriter) typ(t Type) {
	switch t.Kind {
	case "void", "string":
		w.WriteString(t.Kind)
	case "bool":
		w.WriteString("boolean")
	case "uint64", "int64":
		w.WriteString("bigint")
	case "bytes":
		w.builtin("Uint8Array")
	case "struct":
		w.WriteString(t.Name)
	case "typed":
		if t.Name == "BufferView" {
			w.builtin("Uint8Array")
		} else {
			w.builtin(t.Name)
		}
	case "ptr":
		w.typ(*t.Elem)
		w.WriteString(" | null")
	case "map":
		w.builtin("Record")
		w.WriteString("<string, ")
		w.typ(*t.Elem)
		w.WriteByte('>')
	case "array", "slice":
		w.builtin("Array")
		w.WriteByte('<')
		w.typ(*t.Elem)
		w.WriteByte('>')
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
		w.typ(p.Type)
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
	if f.Result.Kind == "bytes" {
		w.WriteString("import(\"node:buffer\").Buffer")
	} else {
		w.typ(f.Result)
	}
	if f.Async {
		w.WriteByte('>')
	}
	w.WriteString(";\n")
}

func (w *declarationWriter) field(f Field) {
	w.WriteString("  ")
	if identifier(f.JSName) {
		w.WriteString(f.JSName)
	} else {
		quoted, _ := json.Marshal(f.JSName)
		w.Write(quoted)
	}
	if f.Optional {
		w.WriteByte('?')
	}
	w.WriteString(": ")
	w.typ(f.Type)
	w.WriteString(";\n")
}

// DTS renders the JavaScript surface without exposing the native package path.
func (p *Package) DTS() string {
	names := make(map[string]bool, len(p.Structs))
	for i := range p.Structs {
		names[p.Structs[i].Name] = true
	}
	w := declarationWriter{local: names}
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
			for _, f := range byClass[s.Name] {
				w.WriteString("  ")
				w.signature(f)
			}
		} else {
			w.WriteString("export interface " + s.Name + " {\n")
			for _, field := range s.Fields {
				w.field(field)
			}
		}
		w.WriteString("}\n")
	}
	for i := range p.Funcs {
		f := &p.Funcs[i]
		if !f.Constructor && f.Receiver == "" {
			w.WriteString("export declare function ")
			w.signature(f)
		}
	}
	return w.String()
}
