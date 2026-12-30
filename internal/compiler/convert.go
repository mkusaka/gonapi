package compiler

import (
	"fmt"
	"go/types"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"
)

const napiPackage = "github.com/mkusaka/gonapi/napi"

func (a *analyzer) convert(in types.Type) (Type, error) {
	t := types.Unalias(in)
	switch v := t.(type) {
	case *types.Basic:
		switch v.Kind() {
		case types.Bool, types.String, types.Float32, types.Float64, types.Int, types.Int8, types.Int16, types.Int32, types.Int64, types.Uint, types.Uint8, types.Uint16, types.Uint32, types.Uint64:
			name := types.Typ[v.Kind()].Name()
			return Type{Kind: name, Name: name}, nil
		}
	case *types.Slice:
		if types.Identical(v.Elem(), types.Typ[types.Uint8]) {
			return Type{Kind: "bytes"}, nil
		}
		return a.container("slice", v.Elem())
	case *types.Array:
		typ, err := a.container("array", v.Elem())
		typ.Len = v.Len()
		return typ, err
	case *types.Pointer:
		return a.container("ptr", v.Elem())
	case *types.Map:
		if types.Identical(v.Key(), types.Typ[types.String]) {
			return a.container("map", v.Elem())
		}
	case *types.Named:
		obj := v.Obj()
		if obj.Pkg() == nil {
			break
		}
		name := obj.Name()
		if obj.Pkg().Path() == napiPackage {
			switch name {
			case "BufferView", "Int8Array", "Uint8Array", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array", "Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array":
				return Type{Kind: "typed", Name: name}, nil
			}
		}
		// A concrete alias supplies a stable Go and TypeScript name without
		// inventing names for arbitrary type instantiations.
		if v.TypeArgs().Len() != 0 {
			alias, ok := in.(*types.Alias)
			if !ok || alias.TypeArgs().Len() != 0 {
				break
			}
			obj = alias.Obj()
			name = obj.Name()
		}
		if obj.Pkg() != a.pkg || !obj.Exported() {
			break
		}
		if _, ok := a.classes[name]; ok {
			return Type{}, fmt.Errorf("class %s can be used only as a method receiver or constructor result", name)
		}
		if s, ok := v.Underlying().(*types.Struct); ok {
			if !validName(name) {
				return Type{}, fmt.Errorf("invalid TypeScript type name %q", name)
			}
			if err := a.record(name, s); err != nil {
				return Type{}, err
			}
			return Type{Kind: "struct", Name: name}, nil
		}
	}
	return Type{}, fmt.Errorf("unsupported binding type %s", in)
}

func (a *analyzer) record(name string, s *types.Struct) error {
	if a.active[name] {
		return fmt.Errorf("recursive struct %s is unsupported", name)
	}
	if a.seen[name] {
		return nil
	}
	a.active[name] = true
	defer delete(a.active, name)
	var fields []Field
	keys := map[string]bool{}
	for i := range s.NumFields() {
		f := s.Field(i)
		if !f.Exported() {
			continue
		}
		key, optional := fieldName(f.Name(), reflect.StructTag(s.Tag(i)))
		if key == "-" {
			continue
		}
		if key == "" || key == "__proto__" || !utf8.ValidString(key) || strings.IndexFunc(key, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return fmt.Errorf("%s.%s: invalid property name", name, f.Name())
		}
		if keys[key] {
			return fmt.Errorf("%s: duplicate property %q", name, key)
		}
		keys[key] = true
		typ, err := a.convert(f.Type())
		if err != nil {
			return fmt.Errorf("%s.%s: %w", name, f.Name(), err)
		}
		fields = append(fields, Field{GoName: f.Name(), JSName: key, Type: typ, Optional: optional})
	}
	a.seen[name] = true
	a.out.Structs = append(a.out.Structs, Struct{Name: name, Fields: fields})
	return nil
}

func fieldName(name string, tags reflect.StructTag) (string, bool) {
	tag, ok := tags.Lookup("napi")
	if !ok {
		tag = tags.Get("json")
	}
	key, flags, _ := strings.Cut(tag, ",")
	if key == "" {
		key = lowerCamel(name)
	}
	for flag := range strings.SplitSeq(flags, ",") {
		switch flag {
		case "optional", "omitempty", "omitzero":
			return key, true
		}
	}
	return key, false
}
