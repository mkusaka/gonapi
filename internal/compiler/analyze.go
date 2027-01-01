package compiler

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
)

type analyzer struct {
	out          *Package
	pkg          *types.Package
	classes      map[string]bool // true after validating the constructor
	seen         map[string]bool
	active       map[string]bool
	namedActive  map[types.Type]bool
	foreignNames map[*types.TypeName]string
	usedNames    map[string]bool
	imports      map[string]string
}

func analyze(fs *token.FileSet, files []*ast.File, pkg *types.Package, include []string) (*Package, error) {
	a := analyzer{out: &Package{Name: pkg.Name(), Path: pkg.Path()}, pkg: pkg, classes: map[string]bool{}, seen: map[string]bool{}, active: map[string]bool{}, namedActive: map[types.Type]bool{}, foreignNames: map[*types.TypeName]string{}, usedNames: map[string]bool{}, imports: map[string]string{}}
	// Keep the names of local types stable regardless of signature order.
	for _, name := range pkg.Scope().Names() {
		if _, ok := pkg.Scope().Lookup(name).(*types.TypeName); ok {
			a.usedNames[name] = true
		}
	}
	at := func(n ast.Node, err error) error {
		p := fs.PositionFor(n.Pos(), false)
		return fmt.Errorf("%s:%d:%d: %w", filepath.Base(p.Filename), p.Line, p.Column, err)
	}
	allowed := map[string]bool{}
	for _, name := range include {
		if _, ok := allowed[name]; ok {
			return nil, fmt.Errorf("duplicate include %q", name)
		}
		allowed[name] = false
	}
	// Register class identities before converting any signature.
	for _, file := range files {
		for _, decl := range file.Decls {
			g, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			d, err := annotation(g.Doc)
			if err != nil {
				return nil, at(g, err)
			}
			if d.kind != "" && (g.Tok != token.TYPE || len(g.Specs) != 1) {
				return nil, at(g, fmt.Errorf("napi:class applies to one type"))
			}
			for _, spec := range g.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				ann, err := annotation(ts.Doc)
				if err != nil {
					return nil, at(ts, err)
				}
				if d.kind != "" {
					if ann.kind != "" {
						return nil, at(ts, fmt.Errorf("multiple class directives"))
					}
					ann = d
				}
				if ann.kind == "" {
					continue
				}
				name := ts.Name.Name
				_, isStruct := ts.Type.(*ast.StructType)
				if ann.kind != "class" || !isStruct || ts.Assign.IsValid() || ts.TypeParams != nil || !ts.Name.IsExported() || !validName(name) {
					return nil, at(ts, fmt.Errorf("napi:class requires an exported non-generic struct"))
				}
				if len(include) == 0 {
					a.classes[name] = false
					a.out.Structs = append(a.out.Structs, Struct{Name: name, Class: true})
				}
			}
		}
	}
	names := map[string]bool{}
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			d, err := annotation(fn.Doc)
			if err != nil {
				return nil, at(fn, err)
			}
			if len(include) != 0 {
				if _, ok := allowed[fn.Name.Name]; !ok || fn.Recv != nil {
					continue
				}
				d = directive{kind: "export"}
				allowed[fn.Name.Name] = true
			}
			if d.kind == "" {
				continue
			}
			f, err := a.function(fn, d)
			if err != nil {
				return nil, at(fn, fmt.Errorf("%s: %w", fn.Name.Name, err))
			}
			key := f.Receiver + "." + f.JSName
			if names[key] {
				return nil, at(fn, fmt.Errorf("duplicate JavaScript export %q", f.JSName))
			}
			names[key] = true
			a.out.Funcs = append(a.out.Funcs, f)
		}
	}
	for _, name := range include {
		if !allowed[name] {
			return nil, fmt.Errorf("include %q does not name a package function", name)
		}
	}
	for _, s := range a.out.Structs {
		if s.Class && !a.classes[s.Name] {
			return nil, fmt.Errorf("%s requires a napi:constructor", s.Name)
		}
	}
	if len(a.out.Funcs) == 0 {
		return nil, fmt.Errorf("no exports; add //napi:export or specify an include list")
	}
	return a.out, nil
}

func (a *analyzer) function(fn *ast.FuncDecl, d directive) (Func, error) {
	name := fn.Name.Name
	f := Func{GoName: name, JSName: d.name, Constructor: d.kind == "constructor", Result: Type{Kind: "void"}}
	if !fn.Name.IsExported() || fn.Type.TypeParams != nil {
		return f, fmt.Errorf("expected exported, non-generic function")
	}
	if (fn.Recv != nil) != (d.kind == "method") || d.kind == "class" {
		return f, fmt.Errorf("use napi:method for methods and napi:export for functions")
	}
	if f.JSName == "" {
		f.JSName = lowerCamel(name)
	}
	if !validName(f.JSName) && !f.Constructor {
		return f, fmt.Errorf("invalid JavaScript name %q; choose name=identifier", f.JSName)
	}
	// A callable "then" makes dynamic import() assimilate the namespace
	// as a promise. __esModule and globalThis affect interop and qualification.
	if fn.Recv == nil && !f.Constructor {
		switch f.JSName {
		case "then", "__esModule", "globalThis", "$gonapi":
			return f, fmt.Errorf("reserved module export %q; choose name=identifier", f.JSName)
		}
	}
	var obj types.Object
	if fn.Recv != nil {
		expr := fn.Recv.List[0].Type
		if p, ok := expr.(*ast.StarExpr); ok {
			expr = p.X
		}
		id, ok := expr.(*ast.Ident)
		if !ok {
			return f, fmt.Errorf("unsupported receiver")
		}
		if _, ok := a.classes[id.Name]; !ok {
			return f, fmt.Errorf("receiver %s requires napi:class", id.Name)
		}
		f.Receiver = id.Name
		// A callable then would make a class result a thenable. Native
		// Promise resolution would invoke the method with its resolver
		// callbacks instead of delivering the class object.
		if f.JSName == "dispose" || f.JSName == "__gonapiBrand" || f.JSName == "then" {
			return f, fmt.Errorf("method name %q is reserved by class bindings", f.JSName)
		}
		obj, _, _ = types.LookupFieldOrMethod(a.pkg.Scope().Lookup(id.Name).Type(), true, a.pkg, name)
	} else {
		obj = a.pkg.Scope().Lookup(name)
	}
	fun, ok := obj.(*types.Func)
	if !ok {
		return f, fmt.Errorf("missing function in export data")
	}
	sig := fun.Signature()
	f.Variadic = sig.Variadic()
	used := map[string]bool{"options": true}
	for i := range sig.Params().Len() {
		p := sig.Params().At(i)
		t := types.Unalias(p.Type())
		if i == 0 && types.TypeString(t, nil) == "context.Context" {
			f.Async = true
			continue
		}
		var typ Type
		var err error
		if f.Variadic && i == sig.Params().Len()-1 {
			typ, err = a.container("slice", t.(*types.Slice).Elem())
		} else {
			typ, err = a.convert(p.Type())
		}
		if err != nil {
			return f, fmt.Errorf("parameter %d: %w", i+1, err)
		}
		if typ.Kind != "class" && containsClass(typ) {
			return f, fmt.Errorf("parameter %d: class handles must be direct parameters", i+1)
		}
		if containsCallback(typ) && (typ.Kind != "callback" || f.Async) {
			return f, fmt.Errorf("parameter %d: callback must be a direct synchronous parameter", i+1)
		}
		js := p.Name()
		if !validName(js) || js == "_" || used[js] {
			js = "arg" + strconv.Itoa(i)
			for used[js] {
				js += "_"
			}
		}
		used[js] = true
		f.Params = append(f.Params, Field{GoName: p.Name(), JSName: js, Type: typ})
	}
	res := sig.Results()
	n := res.Len()
	if n > 0 && types.Identical(res.At(n-1).Type(), types.Universe.Lookup("error").Type()) {
		f.Throws = true
		n--
	}
	if f.Constructor {
		if n != 1 || f.Async {
			return f, fmt.Errorf("constructor must return *Class with optional error and be synchronous")
		}
		p, ok := types.Unalias(res.At(0).Type()).(*types.Pointer)
		if !ok {
			return f, fmt.Errorf("constructor must return a class pointer")
		}
		named, ok := types.Unalias(p.Elem()).(*types.Named)
		if !ok || named.Obj().Pkg() != a.pkg {
			return f, fmt.Errorf("expected local class")
		}
		f.JSName = named.Obj().Name()
		if _, ok := a.classes[f.JSName]; !ok {
			return f, fmt.Errorf("return type needs napi:class")
		}
		a.classes[f.JSName] = true
		f.Result = Type{Kind: "ptr", Elem: &Type{Kind: "struct", Name: f.JSName}}
	} else if n == 1 {
		typ, err := a.convert(res.At(0).Type())
		if err != nil {
			return f, fmt.Errorf("result: %w", err)
		}
		if typ.Kind != "class" && containsClass(typ) {
			return f, fmt.Errorf("class handles must be a direct result")
		}
		if containsCallback(typ) {
			return f, fmt.Errorf("callback results are unsupported")
		}
		f.Result = typ
	} else if n > 1 {
		f.Result = Type{Kind: "tuple"}
		for i := range n {
			typ, err := a.convert(res.At(i).Type())
			if err != nil {
				return f, fmt.Errorf("result %d: %w", i+1, err)
			}
			if containsClass(typ) {
				return f, fmt.Errorf("result %d: class handles cannot be tuple elements", i+1)
			}
			if containsCallback(typ) {
				return f, fmt.Errorf("result %d: callback results are unsupported", i+1)
			}
			f.Result.Tuple = append(f.Result.Tuple, typ)
		}
	}
	return f, nil
}

func (a *analyzer) container(kind string, elem types.Type) (Type, error) {
	t, err := a.convert(elem)
	return Type{Kind: kind, Elem: &t}, err
}
