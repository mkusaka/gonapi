package compiler

import (
	"fmt"
	"go/types"
	"reflect"
	"strconv"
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
		if named, ok := types.Unalias(v.Elem()).(*types.Named); ok && named.Obj().Pkg() == a.pkg {
			if _, class := a.classes[named.Obj().Name()]; class {
				return Type{Kind: "class", Name: named.Obj().Name(), GoName: "*target." + named.Obj().Name()}, nil
			}
		}
		return a.container("ptr", v.Elem())
	case *types.Map:
		if types.Identical(v.Key(), types.Typ[types.String]) {
			return a.container("map", v.Elem())
		}
	case *types.Signature:
		// Scoped synchronous callbacks use ordinary Go functions with one
		// typed argument and a typed result followed by error.
		if v.Variadic() || v.Params().Len() != 1 || v.Results().Len() != 2 ||
			!types.Identical(v.Results().At(1).Type(), types.Universe.Lookup("error").Type()) {
			return Type{}, fmt.Errorf("callback must have signature func(T) (R, error)")
		}
		arg, err := a.convert(v.Params().At(0).Type())
		if err != nil {
			return Type{}, fmt.Errorf("callback argument: %w", err)
		}
		result, err := a.convert(v.Results().At(0).Type())
		if err != nil {
			return Type{}, fmt.Errorf("callback result: %w", err)
		}
		if containsClass(arg) || containsClass(result) || containsCallback(arg) || containsCallback(result) {
			return Type{}, fmt.Errorf("callbacks exchange data only, without class or callback handles")
		}
		return Type{Kind: "callback", Elem: &arg, Tuple: []Type{result}, GoName: "func(" + arg.GoType() + ")(" + result.GoType() + ",error)"}, nil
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
		// Date is an explicit conversion, never an opaque record projection.
		if obj.Pkg().Path() == "time" && name == "Time" {
			return Type{Kind: "date", GoName: a.goName(obj)}, nil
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
		if !obj.Exported() {
			break
		}
		if _, ok := a.classes[name]; obj.Pkg() == a.pkg && ok {
			return Type{}, fmt.Errorf("class %s can be used only as a method receiver or constructor result", name)
		}
		if s, ok := v.Underlying().(*types.Struct); ok {
			if obj.Pkg() != a.pkg {
				name = a.foreignName(obj)
			}
			if !validName(name) {
				return Type{}, fmt.Errorf("invalid TypeScript type name %q", name)
			}
			if err := a.record(name, s); err != nil {
				return Type{}, err
			}
			return Type{Kind: "struct", Name: name, GoName: a.goName(obj)}, nil
		}
		// Named scalar and container types use the ordinary underlying
		// codecs, then explicitly convert to/from the named Go type.
		// Track recursion even when a cycle goes through a container.
		if a.namedActive[t] {
			return Type{}, fmt.Errorf("recursive type %s is unsupported", in)
		}
		a.namedActive[t] = true
		base, err := a.convert(v.Underlying())
		delete(a.namedActive, t)
		if err != nil {
			return Type{}, err
		}
		return Type{Kind: "named", GoName: a.goName(obj), Elem: &base}, nil
	}
	return Type{}, fmt.Errorf("unsupported binding type %s", in)
}

func (a *analyzer) goName(obj *types.TypeName) string {
	if obj.Pkg() == a.pkg {
		return "target." + obj.Name()
	}
	path := obj.Pkg().Path()
	alias, ok := a.imports[path]
	if !ok {
		alias = "bindingpkg" + strconv.Itoa(len(a.out.Imports))
		a.imports[path] = alias
		a.out.Imports = append(a.out.Imports, Import{Path: path, Alias: alias})
	}
	return alias + "." + obj.Name()
}

func (a *analyzer) foreignName(obj *types.TypeName) string {
	if name, ok := a.foreignNames[obj]; ok {
		return name
	}
	// Go package names can contain Unicode. Keep the generated name valid
	// in the compiler's portable ASCII identifier subset.
	base := obj.Pkg().Name() + "_" + obj.Name()
	if !validName(base) {
		base = "ForeignRecord"
	}
	name := base
	for i := 2; a.usedNames[name]; i++ {
		name = base + "_" + strconv.Itoa(i)
	}
	a.usedNames[name] = true
	a.foreignNames[obj] = name
	return name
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
		if containsClass(typ) {
			return fmt.Errorf("%s.%s: class handles must be direct parameters or results", name, f.Name())
		}
		if containsCallback(typ) {
			return fmt.Errorf("%s.%s: callbacks must be direct synchronous parameters", name, f.Name())
		}
		fields = append(fields, Field{GoName: f.Name(), JSName: key, Type: typ, Optional: optional})
	}
	a.seen[name] = true
	a.out.Structs = append(a.out.Structs, Struct{Name: name, Fields: fields})
	return nil
}

func containsClass(t Type) bool {
	return t.Kind == "class" || t.Elem != nil && containsClass(*t.Elem)
}
func containsCallback(t Type) bool {
	return t.Kind == "callback" || t.Elem != nil && containsCallback(*t.Elem)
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
