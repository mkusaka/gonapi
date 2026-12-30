package compiler

import (
	"encoding/json"
	"fmt"
	"strings"
)

func (t Type) ts() string {
	switch t.Kind {
	case "void", "string":
		return t.Kind
	case "bool":
		return "boolean"
	case "uint64", "int64":
		return "bigint"
	case "bytes":
		return "Uint8Array"
	case "struct":
		return t.Name
	case "typed":
		if t.Name == "BufferView" {
			return "Uint8Array"
		}
		return t.Name
	case "ptr":
		return t.Elem.ts() + " | null"
	case "map":
		return "Record<string, " + t.Elem.ts() + ">"
	case "array", "slice":
		return "Array<" + t.Elem.ts() + ">"
	default:
		return "number"
	}
}

func (f Func) signature() string {
	var args []string
	for i, p := range f.Params {
		name := p.JSName
		if f.Variadic && i == len(f.Params)-1 {
			name = "..." + name
		}
		args = append(args, name+": "+p.Type.ts())
	}
	result := f.Result.ts()
	if f.Result.Kind == "bytes" {
		result = "import(\"node:buffer\").Buffer"
	}
	if f.Async {
		result = "Promise<" + result + ">"
		if !f.Variadic {
			args = append(args, "options?: { signal?: AbortSignal }")
		}
	}
	sig := "(" + strings.Join(args, ", ") + ")"
	if f.Constructor {
		return "constructor" + sig + ";"
	}
	return f.JSName + sig + ": " + result + ";"
}

// DTS renders the JavaScript surface without exposing the native package path.
func (p *Package) DTS() string {
	var b strings.Builder
	byClass := map[string][]Func{}
	for _, f := range p.Funcs {
		switch {
		case f.Constructor:
			byClass[f.JSName] = append(byClass[f.JSName], f)
		case f.Receiver != "":
			byClass[f.Receiver] = append(byClass[f.Receiver], f)
		}
	}
	for _, s := range p.Structs {
		if s.Class {
			fmt.Fprintf(&b, "export declare class %s {\n", s.Name)
			for _, f := range byClass[s.Name] {
				fmt.Fprintf(&b, "  %s\n", f.signature())
			}
		} else {
			fmt.Fprintf(&b, "export interface %s {\n", s.Name)
			for _, field := range s.Fields {
				key := field.JSName
				if !identifier(key) {
					quoted, _ := json.Marshal(key)
					key = string(quoted)
				}
				if field.Optional {
					key += "?"
				}
				fmt.Fprintf(&b, "  %s: %s;\n", key, field.Type.ts())
			}
		}
		b.WriteString("}\n")
	}
	for _, f := range p.Funcs {
		if !f.Constructor && f.Receiver == "" {
			fmt.Fprintf(&b, "export declare function %s\n", f.signature())
		}
	}
	return b.String()
}
