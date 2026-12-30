package codegen

import (
	"fmt"
	"strings"

	"github.com/mkusaka/gonapi/internal/compiler"
)

// A non-coercing scalar reader cannot invoke property getters or detach
// a previous byte argument. Keep the staging copy for unknown codecs.
func scalarTail(params []compiler.Field) bool {
	for _, p := range params {
		switch p.Type.Kind {
		case "bool", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "float32", "float64":
		default:
			return false
		}
	}
	return true
}

func (g *generator) function(i int, fn compiler.Func) {
	n := len(fn.Params)
	ids := make([]int, n)
	for j, p := range fn.Params {
		ids[j] = g.codec(p.Type)
	}
	result := fn.Result
	if fn.Constructor || result.Kind == "" {
		result = compiler.Type{Kind: "void"}
	}
	out := g.codec(result)
	minArgs := n
	if fn.Variadic {
		minArgs--
	}
	options := fn.Async && !fn.Variadic
	capacity := n
	if options {
		capacity++
	}
	g.C("static napi_value fn%d(napi_env e,napi_callback_info info){", i)
	g.C("napi_value self=NULL, result=NULL;void *data=NULL;size_t count=%d;", capacity)
	if fn.Variadic {
		g.C("count=0;if(napi_get_cb_info(e,info,&count,NULL,NULL,NULL)!=napi_ok||count<%d||count>UINT32_MAX)return failure(e,\"invalid argument count\",true);", minArgs)
	}
	if fn.Async {
		g.C("job *j=calloc(1,sizeof(job));if(!j)return failure(e,\"out of memory\",false);frame *f=&j->call;")
	} else {
		// Initialize the frame header only, without clearing the scratch arena.
		g.C("frame local;frame *f=&local;memset(f,0,offsetof(frame,pool));f->env=e;")
	}
	if fn.Variadic {
		g.C("napi_value *args=reserve(f,count,sizeof(napi_value));if(!args)goto invalid;")
	} else if capacity > 0 {
		g.C("napi_value args[%d];", capacity)
	} else {
		g.C("napi_value *args=NULL;")
	}
	if capacity > 0 || fn.Constructor || fn.Receiver != "" || fn.Async {
		self, data := "NULL", "NULL"
		if fn.Constructor || fn.Receiver != "" {
			self = "&self"
		}
		if fn.Async {
			data = "&data"
		}
		g.C("if(napi_get_cb_info(e,info,&count,args,%s,%s)!=napi_ok||count<%d)goto invalid;", self, data, minArgs)
	}
	if fn.Constructor || fn.Receiver != "" {
		name := fn.Receiver
		if fn.Constructor {
			name = fn.JSName
		}
		// Unique across both classes and independent copies of the addon.
		g.C("const napi_type_tag tag={(uintptr_t)&api,(uintptr_t)&marker%d};", g.classes[name])
	}
	if fn.Constructor {
		g.C("napi_value target;if(napi_get_new_target(e,info,&target)!=napi_ok||!target)goto invalid;")
	}
	if fn.Receiver != "" {
		g.C("bool match=false;if(napi_check_object_type_tag(e,self,&tag,&match)!=napi_ok||!match)goto invalid;")
		g.C("void *instance=NULL;if(napi_unwrap(e,self,&instance)!=napi_ok||!instance)goto invalid;f->receiver=(uintptr_t)instance;")
	}
	if n > 0 {
		g.C("f->args=reserve(f,%d,sizeof(slot));if(!f->args)goto invalid;", n)
	}
	for j, param := range fn.Params {
		if fn.Variadic && j == n-1 {
			g.C("slot *var=&f->args[%d];var->len=count-%d;var->ptr=reserve(f,var->len,sizeof(slot));if(!var->ptr)goto invalid;", j, j)
			g.C("for(size_t k=0;k<var->len;k++)if(!in%d(e,args[k+%d],f,&((slot*)var->ptr)[k],false))goto invalid;", g.ids[param.Type.Elem.GoType()], j)
		} else if !fn.Async && param.Type.Kind == "string" {
			g.C("if(!text_input(e,args[%d],f,&f->args[%d],true))goto invalid;", j, j)
		} else {
			// Ordinary []byte is always copied by decode. Skip the extra C
			// snapshot only when no later reader can reenter JavaScript.
			borrow := !fn.Async && ((param.Type.Kind == "bytes" && scalarTail(fn.Params[j+1:])) ||
				(param.Type.Kind == "typed" && j == n-1))
			g.C("if(!in%d(e,args[%d],f,&f->args[%d],%t))goto invalid;", ids[j], j, j, borrow)
		}
	}
	if fn.Async {
		g.C("owner *o=data;f->owner=o; f->state=o->state;j->result=out%d;", out)
		g.C("if(o->pending>=4096 || !(f->token=goStart(f))) {drop_frame(f);return failure(e,\"too many pending calls\",false);}")
		g.C("j->refs=calloc(1,sizeof(pending_call));if(!j->refs)goto invalid;")
		g.C("if(!make_promise(e,o,j->refs,&result))goto invalid;")
		if options {
			g.C("if(count>%d && !watch(e,j,args[%d]))goto invalid;", n, n)
		}
		g.C("if(!o->pending && napi_ref_threadsafe_function(e,o->events)!=napi_ok)goto invalid; ++o->pending;")
		g.C("goCall%d(f);return result;", i)
	} else {
		g.C("goCall%d(f);", i)
		g.C("if(f->error)failure(e,f->error,false);")
		if fn.Constructor {
			g.C("else if(napi_type_tag_object(e,self,&tag)==napi_ok && napi_wrap(e,self,(void*)f->receiver,release_handle,NULL,NULL)==napi_ok)result=self;else{goRelease(f->receiver);failure(e,\"cannot wrap instance\",false);}")
		} else if result.Kind != "void" {
			if result.Kind == "string" || result.Kind == "bytes" || result.Kind == "typed" {
				g.C("else if(f->direct)result=f->direct;")
			}
			g.C("else if(!out%d(e,&f->out,&result))result=failure(e,\"invalid Go result\",false);", out)
		}
		g.C("dispose(f);return result;")
	}
	if capacity > 0 || fn.Constructor || fn.Receiver != "" || fn.Async {
		g.C("invalid:")
		if fn.Async {
			g.C("if(f->token)goForget(f->token);unwatch(e,j);release_call(e,j->refs);drop_frame(f);")
		} else {
			g.C("dispose(f);")
		}
		g.C("return failure(e,%s,true);", literal(fn.JSName+": invalid argument or receiver"))
	}
	g.C("}")
	g.Go("//export goCall%d\nfunc goCall%d(f *C.frame){", i, i)
	target := "target"
	if fn.Receiver != "" {
		g.Go("obj:=receiver[target.%s](f.receiver)", fn.Receiver)
		target = "obj.value"
	}
	args := []string{}
	if fn.Async {
		g.Go("launch(f,func(ctx context.Context){")
		args = append(args, "ctx")
	} else {
		g.Go("defer recoverCall(f)")
	}
	if fn.Receiver != "" {
		g.Go("if obj==nil{fail(f,\"invalid receiver\");return};if !obj.mu.TryLock(){fail(f,\"instance is busy\");return};defer obj.mu.Unlock()")
	}
	if n > 0 {
		g.Go("a:=unsafe.Slice(f.args,%d)", n)
	}
	candidate := -1
	for j, param := range fn.Params {
		if !fn.Async && param.Type.Kind == "string" {
			arg := fmt.Sprintf("directString(f,&a[%d])", j)
			if result.Kind == "string" && candidate < 0 {
				candidate = j
				g.Go("original:=%s", arg)
				arg = "original"
			}
			args = append(args, arg)
			continue
		}
		borrow := !fn.Async && j == n-1 && param.Type.Kind == "typed" && !fn.Variadic
		// Nested typed inputs are private copies. Ordinary []byte always has
		// independent Go storage, even when C temporarily reads a direct view.
		args = append(args, fmt.Sprintf("decode%d(&a[%d],%t)", ids[j], j, borrow))
	}
	lhs := []string{}
	if result.Kind != "void" || fn.Constructor {
		lhs = append(lhs, "value")
	}
	if fn.Throws {
		lhs = append(lhs, "err")
	}
	assign := ""
	if len(lhs) > 0 {
		assign = strings.Join(lhs, ",") + ":="
	}
	params := strings.Join(args, ",")
	if fn.Variadic {
		params += "..."
	}
	g.Go("%s%s.%s(%s)", assign, target, fn.GoName, params)
	if fn.Throws {
		g.Go("if err!=nil{fail(f,err.Error());return}")
	}
	if fn.Constructor {
		g.Go("if value==nil{fail(f,\"nil constructor result\");return};f.receiver=C.uintptr_t(cgo.NewHandle(&instance[target.%s]{value:value}))", fn.JSName)
	} else if result.Kind != "void" {
		if !fn.Async && result.Kind == "typed" {
			_, tag, width := viewType(result)
			g.Go("if len(value)>=%d {", 1024/width)
			g.Go("if _,ok:=checkedSize(len(value),%d);!ok||C.direct_view(f,unsafe.Pointer(unsafe.SliceData(value)),C.size_t(len(value)),C.napi_%s_array,%d)==0{fail(f,\"invalid Go result\")}", width, tag, width)
			g.Go("return}")
		}
		if !fn.Async && (result.Kind == "bytes" || result.Kind == "string") {
			data, text := "SliceData", 0
			if result.Kind == "string" {
				data, text = "StringData", 1
				// Immutable JS strings can be reused if conversion is lossless. A
				// lone surrogate would introduce U+FFFD during the UTF-8 read.
				if candidate >= 0 {
					g.Go("if a[%d].bits!=0&&len(value)==len(original)&&unsafe.StringData(value)==unsafe.StringData(original)&&!strings.Contains(value,\"\\uFFFD\"){f.direct=a[%d].ptr;return}", candidate, candidate)
					g.stringAlias = true
				}
			}
			g.Go("if len(value)>=1024{if len(value)>2147483647||C.direct_write(f,unsafe.Pointer(unsafe.%s(value)),C.size_t(len(value)),%d)==0{fail(f,\"invalid Go result\")};return}", data, text)
		}
		g.Go("encode%d(f,&f.out,value)", out)
	}
	if fn.Async {
		g.Go("})")
	}
	g.Go("}")
}

func (g *generator) register(p *compiler.Package) {
	g.C("NAPI_MODULE_INIT(){napi_env e=env;if(!load_api())return NULL;")
	if g.async {
		g.C("owner *o=new_owner(e);if(!o)return failure(e,\"initialization failed\",false);")
	} else {
		g.C("owner *o=NULL;")
	}
	for i, f := range p.Funcs {
		if f.Receiver != "" {
			continue
		}
		g.C("{napi_value value;")
		if f.Constructor {
			var methods []string
			for j, m := range p.Funcs {
				if m.Receiver == f.JSName {
					methods = append(methods, fmt.Sprintf("{.utf8name=%s,.method=fn%d,.attributes=napi_default_method,.data=o}", literal(m.JSName), j))
				}
			}
			desc := "NULL"
			if len(methods) > 0 {
				g.C("napi_property_descriptor methods[]={%s};", strings.Join(methods, ","))
				desc = "methods"
			}
			g.C("if(napi_define_class(e,%s,NAPI_AUTO_LENGTH,fn%d,o,%d,%s,&value)!=napi_ok)return failure(e,\"class definition failed\",false);", literal(f.JSName), i, len(methods), desc)
		} else {
			g.C("if(napi_create_function(e,%s,NAPI_AUTO_LENGTH,fn%d,o,&value)!=napi_ok)return failure(e,\"function creation failed\",false);", literal(f.JSName), i)
		}
		g.C("if(napi_set_named_property(e,exports,%s,value)!=napi_ok)return failure(e,\"export failed\",false);}", literal(f.JSName))
	}
	g.C("return exports;}")
}
