package codegen

import (
	"strconv"
	"strings"

	"github.com/mkusaka/gonapi/internal/compiler"
)

func expectedType(t compiler.Type) string {
	switch t.Kind {
	case "named":
		return expectedType(*t.Elem)
	case "typed":
		if t.Name == "BufferView" {
			return "Uint8Array"
		}
		return t.Name
	case "bytes":
		return "Uint8Array or Buffer"
	case "ptr":
		return expectedType(*t.Elem) + " or null"
	case "map":
		return "object with string keys and " + expectedType(*t.Elem) + " values"
	case "array":
		return "array of length " + strconv.FormatInt(t.Len, 10) + " with " + expectedType(*t.Elem) + " values"
	case "slice":
		return "array of " + expectedType(*t.Elem) + " values"
	case "struct":
		return t.Name + " object"
	case "callback":
		return "function"
	case "class":
		return t.Name + " instance or null"
	case "date":
		return "valid Date"
	case "bool":
		return "boolean"
	case "int64", "uint64":
		return t.Kind + " bigint"
	case "float32", "float64":
		return "number"
	default:
		return t.Kind
	}
}

var bounds = map[string]string{
	"int": "-9007199254740991.,9007199254740991.", "uint": "0,9007199254740991.",
	"int8": "INT8_MIN,INT8_MAX", "uint8": "0,UINT8_MAX", "int16": "INT16_MIN,INT16_MAX", "uint16": "0,UINT16_MAX", "int32": "INT32_MIN,INT32_MAX", "uint32": "0,UINT32_MAX",
}

func viewType(t compiler.Type) (element, v8 string, width int) {
	if t.Kind == "bytes" || t.Name == "BufferView" {
		return "uint8", "uint8", 1
	}
	v8 = strings.ToLower(strings.TrimSuffix(t.Name, "Array"))
	element = strings.TrimPrefix(v8, "big")
	switch {
	case strings.HasSuffix(element, "8"):
		width = 1
	case strings.HasSuffix(element, "16"):
		width = 2
	case strings.HasSuffix(element, "32"):
		width = 4
	case strings.HasSuffix(element, "64"):
		width = 8
	default:
		panic("unrecognized typed array")
	}
	return
}

func (g *generator) codec(t compiler.Type) int {
	typ := t.GoType()
	if id, ok := g.ids[typ]; ok {
		return id
	}
	id := len(g.ids)
	g.ids[typ] = id
	elem := -1
	if t.Elem != nil {
		elem = g.codec(*t.Elem)
	}
	fields := g.fields[t.Name]
	ids := make([]int, len(fields))
	for i, f := range fields {
		ids[i] = g.codec(f.Type)
	}
	tuple := make([]int, len(t.Tuple))
	for i, item := range t.Tuple {
		tuple[i] = g.codec(item)
	}
	g.C("static bool input%d(napi_env e,napi_value v,frame *f,slot *s,bool borrow){", id)
	if t.Kind != "void" {
		g.Go("func decode%d(s *C.slot,borrow bool) %s {", id, typ)
	}
	switch t.Kind {
	case "void":
	case "named":
		g.C("REQUIRE(in%d(e,v,f,s,borrow));", elem)
		g.Go("return (%s)(decode%d(s,borrow))", typ, elem)
	case "callback":
		g.C("napi_valuetype type;CHECK(napi_typeof(e,v,&type));REQUIRE(type==napi_function);s->ptr=v;")
		g.Go("panic(\"callback input must be resolved by the entry point\")")
	case "class":
		g.C("const napi_type_tag tag={(uintptr_t)&api,(uintptr_t)&marker%d};REQUIRE(class_input(e,v,s,&tag));", g.classes[t.Name])
		// Class inputs are resolved and retained by the entry point before
		// launching async work; this codec only reads their JS identity.
		g.Go("panic(\"class input must be resolved by the entry point\")")
	case "date":
		pkg := strings.TrimSuffix(typ, ".Time")
		g.C("bool date;CHECK(napi_is_date(e,v,&date));REQUIRE(date);CHECK(napi_get_date_value(e,v,&s->number));REQUIRE(isfinite(s->number));")
		g.Go("return %s.UnixMilli(int64(s.number)).UTC()", pkg)
	case "tuple":
		// Tuple codecs are only used for multiple Go return values.
		g.C("return false;")
		g.Go("var unused %s;return unused", typ)
	case "ptr":
		g.C("bool nilValue; REQUIRE(nullish(e,v,&nilValue));s->ptr=NULL;if(!nilValue){REQUIRE((s->ptr=reserve(f,1,sizeof(slot))));REQUIRE(in%d(e,v,f,s->ptr,borrow));}", elem)
		g.Go("if s.ptr==nil{return nil};x:=decode%d((*C.slot)(s.ptr),borrow);return &x", elem)
	case "struct":
		g.C("REQUIRE(record(e,v));slot *p=reserve(f,%d,sizeof(slot));REQUIRE(p);s->ptr=p;napi_value val;", len(fields))
		g.Go("var x %s; p:=unsafe.Slice((*C.slot)(s.ptr),%d);_ = p", typ, len(fields))
		for i, field := range fields {
			g.C("CHECK(napi_get_named_property(e,v,%s,&val));", literal(field.JSName))
			if field.Optional {
				g.C("{napi_valuetype t;CHECK(napi_typeof(e,val,&t));if(t==napi_undefined){p[%d].bits=0;}else{", i)
				// Optional fields use a presence slot and a separate value slot.
				g.C("p[%d].bits=1; REQUIRE((p[%d].ptr=reserve(f,1,sizeof(slot))));if(!in%d(e,val,f,p[%d].ptr,borrow))return input_prefix(f,%s);}}", i, i, ids[i], i, literal("field "+field.JSName))
				g.Go("if p[%d].bits!=0{x.%s=decode%d((*C.slot)(p[%d].ptr),borrow)}", i, field.GoName, ids[i], i)
			} else {
				g.C("if(!in%d(e,val,f,&p[%d],borrow))return input_prefix(f,%s);", ids[i], i, literal("field "+field.JSName))
				g.Go("x.%s=decode%d(&p[%d],borrow)", field.GoName, ids[i], i)
			}
		}
		g.Go("return x")
	case "slice", "array":
		g.C("REQUIRE(list_in(e,v,f,s));")
		if t.Kind == "array" {
			g.C("REQUIRE(s->len==%d);", t.Len)
			g.Go("var x %s", typ)
		} else {
			g.Go("x:=make(%s,int(s.len))", typ)
		}
		g.C("for(uint32_t i=0;i<s->len;i++){napi_value a;CHECK(napi_get_element(e,v,i,&a));if(!in%d(e,a,f,&((slot*)s->ptr)[i],borrow))return input_index(f,i);}", elem)
		g.Go("for i:=range x{x[i]=decode%d(&items(s)[i],borrow)};return x", elem)
	case "map":
		g.C("REQUIRE(record(e,v));napi_value keys;uint32_t n;CHECK(napi_get_all_property_names(e,v,napi_key_own_only,napi_key_enumerable|napi_key_skip_symbols,napi_key_numbers_to_strings,&keys));CHECK(napi_get_array_length(e,keys,&n));s->len=n;slot *p=reserve(f,n,2*sizeof(slot)); REQUIRE(p);s->ptr=p;")
		g.C("for(size_t i=0;i<n;i++){napi_value key,val; CHECK(napi_get_element(e,keys,i,&key)); REQUIRE(text_in(e,key,f,&p[2*i]));CHECK(napi_get_property(e,v,key,&val));if(!in%d(e,val,f,&p[2*i+1],borrow))return input_index(f,i);}", elem)
		g.Go("x:=make(%s,int(s.len));p:=unsafe.Slice((*C.slot)(s.ptr),2*int(s.len));for i:=range int(s.len){x[readString(&p[2*i])]=decode%d(&p[2*i+1],borrow)};return x", typ, elem)
	case "typed", "bytes":
		el, v8, width := viewType(t)
		if t.Kind == "typed" {
			g.typed = true
		}
		g.C("REQUIRE(view_in(e,v,f,s,napi_%s_array,%d,borrow));", v8, width)
		g.Go("x:=unsafe.Slice((*%s)(s.ptr),s.len);if borrow{return x};dst:=make(%s,len(x));copy(dst,x);return dst", el, typ)
	case "string":
		g.C("REQUIRE(text_in(e,v,f,s));")
		g.Go("return readString(s)")
	case "int64", "uint64":
		g.C("REQUIRE(big_in(e,v,s,%t));", typ == "int64")
		g.Go("return %s(s.bits)", typ)
	case "bool":
		g.C("bool b;CHECK(napi_get_value_bool(e,v,&b));s->bits=b;")
		g.Go("return s.bits!=0")
	default:
		if b, ok := bounds[typ]; ok {
			g.C("REQUIRE(integer(e,v,%s,s));", b)
		} else {
			g.C("CHECK(napi_get_value_double(e,v,&s->number));")
		}
		g.Go("return %s(s.number)", typ)
	}
	g.C("return true;}")
	g.C("static inline bool in%d(napi_env e,napi_value v,frame *f,slot *s,bool borrow){if(input%d(e,v,f,s,borrow))return true;if(!f->diagnostic)f->diagnostic=%s;return false;}", id, id, literal("expected "+expectedType(t)))
	if t.Kind != "void" {
		g.Go("}")
		g.Go("func encode%d(f *C.frame,s *C.slot,x %s){", id, typ)
	}
	g.C("static bool out%d(napi_env e,const slot *s,napi_value *v){", id)
	switch t.Kind {
	case "void":
		g.C("CHECK(napi_get_undefined(e,v));")
	case "named":
		g.Go("encode%d(f,s,(%s)(x))", elem, t.Elem.GoType())
		g.C("REQUIRE(out%d(e,s,v));", elem)
	case "callback":
		g.C("return false;")
		g.Go("panic(\"callback results are unsupported\")")
	case "class":
		g.Go("f.result_handle=newInstance(x);s.ptr=unsafe.Pointer(f)")
		g.C("REQUIRE(class_output(e,s,v,%d));", g.classes[t.Name])
	case "date":
		// JS Date's TimeClip limit is exactly representable as a double.
		// Compare the full Go time before UnixMilli to avoid overflow. The
		// upper limit permits fractions of its final representable millisecond.
		pkg := strings.TrimSuffix(typ, ".Time")
		g.Go("if x.Before(%s.UnixMilli(-8640000000000000))||!x.Before(%s.UnixMilli(8640000000000001)){failCode(f,\"ERR_GONAPI_RESULT\",\"date out of range\");return};s.number=C.double(x.UnixMilli())", pkg, pkg)
		g.C("CHECK(napi_create_date(e,s->number,v));")
	case "tuple":
		g.Go("p:=slots(f,s,%d)", len(tuple))
		g.C("CHECK(napi_create_array_with_length(e,%d,v));slot *p=s->ptr;napi_value val;", len(tuple))
		for i, item := range tuple {
			g.Go("encode%d(f,&p[%d],x.F%d)", item, i, i)
			g.C("REQUIRE(out%d(e,&p[%d],&val));CHECK(napi_set_element(e,*v,%d,val));", item, i, i)
		}
	case "ptr":
		g.Go("if x==nil{s.ptr=nil;return};p:=slots(f,s,1);encode%d(f,&p[0],*x)", elem)
		g.C("if (s->ptr)return out%d(e,s->ptr,v);CHECK(napi_get_null(e,v));", elem)
	case "struct":
		g.Go("p:=slots(f,s,%d);_ = p", len(fields))
		g.C("CHECK(napi_create_object(e,v));")
		if len(fields) > 0 {
			g.C("slot *p=s->ptr;napi_property_descriptor props[%d]={0};", len(fields))
			for i, f := range fields {
				g.Go("encode%d(f,&p[%d],x.%s)", ids[i], i, f.GoName)
				g.C("props[%d].utf8name=%s;props[%d].attributes=napi_default_jsproperty;REQUIRE(out%d(e,&p[%d],&props[%d].value));", i, literal(f.JSName), i, ids[i], i, i)
			}
			g.C("CHECK(napi_define_properties(e,*v,%d,props));", len(fields))
		}
	case "map":
		g.Go("p:=slots(f,s,2*len(x));s.len=C.size_t(len(x));i:=0;for k,val:=range x{writeString(f,&p[i],k);encode%d(f,&p[i+1],val);i+=2}", elem)
		g.C("CHECK(napi_create_object(e,v));slot *p=s->ptr;for(size_t i=0;i<s->len;i++){napi_value key,val;CHECK(napi_create_string_utf8(e,p[2*i].ptr,p[2*i].len,&key));REQUIRE(out%d(e,&p[2*i+1],&val));REQUIRE(prop(e,*v,key,val));}", elem)
	case "slice", "array":
		g.Go("p:=slots(f,s,len(x));for i:=range x{encode%d(f,&p[i],x[i])}", elem)
		g.C("CHECK(napi_create_array_with_length(e,s->len,v));for(uint32_t i=0;i<s->len;i++){napi_value val;REQUIRE(out%d(e,&((slot*)s->ptr)[i],&val)); CHECK(napi_set_element(e,*v,i,val));}", elem)
	case "bytes", "typed":
		g.Go("writeView(f,s,x)")
		if t.Kind == "bytes" {
			g.C("CHECK(napi_create_buffer_copy(e,s->len,s->ptr,NULL,v));")
		} else {
			_, v8, width := viewType(t)
			g.C("return view_out(e,s,v,napi_%s_array,%d);", v8, width)
		}
	case "string":
		g.Go("writeString(f,s,x)")
		g.C("CHECK(napi_create_string_utf8(e,s->ptr,s->len,v));")
	case "int64", "uint64":
		g.Go("s.bits=C.uint64_t(x)")
		g.C("CHECK(napi_create_bigint_%s(e,(%s_t)s->bits,v));", typ, typ)
	case "bool":
		g.Go("if x{s.bits=1}else{s.bits=0}")
		g.C("CHECK(napi_get_boolean(e,s->bits!=0,v));")
	default:
		if typ == "int" || typ == "uint" {
			g.Go("if float64(x)>9007199254740991||float64(x)< -9007199254740991 {panic(\"unsafe integer\")}")
		}
		g.Go("s.number=C.double(x)")
		g.C("CHECK(napi_create_double(e,s->number,v));")
	}
	g.C("return true;}")
	if t.Kind != "void" {
		g.Go("}")
	}
	if t.Kind == "callback" {
		g.callbackCases = append(g.callbackCases, callbackCodecs{id, elem, tuple[0]})
		g.emitCallback(id, elem, tuple[0], t)
	}
	return id
}
