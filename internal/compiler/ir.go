// Package compiler resolves exported Go functions and their TypeScript surface.
// The IR contains no absolute paths and is independent of the target machine's
// pointer size. Its slices use deterministic source order.
package compiler

import "strconv"

type Package struct {
	Path, Name string
	Funcs      []Func
	Structs    []Struct
}

type Func struct {
	GoName, JSName          string
	Params                  []Field
	Result                  Type
	Async, Throws, Variadic bool
	Receiver                string // Name of the receiver type without the pointer.
	Constructor             bool
}

type Field struct {
	GoName, JSName string
	Type           Type
	Optional       bool
}

type Struct struct {
	Name   string
	Fields []Field
	Class  bool
}

// Type describes one codec. Elem is present for ptr, map, slice and array.
// Struct types index Package.Structs by Name. Typed views use the napi package.
type Type struct {
	Kind, Name string
	Elem       *Type
	Len        int64
}

// GoType renders the target wrapper's Go type with fixed import aliases.
func (t Type) GoType() string {
	switch t.Kind {
	case "bytes":
		return "[]byte"
	case "struct":
		return "target." + t.Name
	case "typed":
		return "napi." + t.Name
	case "ptr":
		return "*" + t.Elem.GoType()
	case "slice":
		return "[]" + t.Elem.GoType()
	case "map":
		return "map[string]" + t.Elem.GoType()
	case "array":
		return "[" + strconv.FormatInt(t.Len, 10) + "]" + t.Elem.GoType()
	case "void":
		return ""
	default:
		return t.Kind
	}
}
