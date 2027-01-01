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
	hasCallback := false
	for _, param := range fn.Params {
		hasCallback = hasCallback || param.Type.Kind == "callback"
	}
	stringCandidate := -1
	if !fn.Async && fn.Result.Kind == "string" {
		for j, p := range fn.Params {
			if p.Type.Kind == "string" {
				stringCandidate = j
				break
			}
		}
	}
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
	if fn.Constructor && capacity == 0 {
		capacity = 1
	}
	needsOwner := fn.Async || fn.Constructor || result.Kind == "class"

	g.C("static napi_value fn%d(napi_env e,napi_callback_info info){", i)
	g.C("napi_value self=NULL, result=NULL;void *data=NULL;size_t count=%d;", capacity)
	self, data := "NULL", "NULL"
	if fn.Constructor || fn.Receiver != "" {
		self = "&self"
	}
	if needsOwner {
		data = "&data"
	}
	if fn.Variadic {
		g.C("count=0;if(napi_get_cb_info(e,info,&count,NULL,%s,%s)!=napi_ok)return failure(e,\"invalid argument count\",true);", self, data)
		if !fn.Async && !fn.Constructor {
			g.C("if(count<%d||count>UINT32_MAX)return failure(e,\"invalid argument count\",true);", minArgs)
		}
	} else if capacity > 0 {
		g.C("napi_value args[%d];", capacity)
	} else {
		g.C("napi_value *args=NULL;")
	}
	if fn.Async {
		// Establish a Promise before attempting conversion or queue admission.
		// Only failure constructing that Promise can throw synchronously.
		if !fn.Variadic {
			g.C("if(napi_get_cb_info(e,info,&count,args,%s,%s)!=napi_ok)return failure(e,\"cannot read callback\",true);", self, data)
		}
		g.C("job *j=calloc(1,sizeof(job));if(!j)return failure(e,\"out of memory\",false);frame *f=&j->call;")
		g.C("owner *o=data;f->owner=o;f->state=o->state;j->result=out%d;", out)
		g.C("j->refs=calloc(1,sizeof(pending_call));if(!j->refs||!make_promise(e,o,j->refs,&result)){release_call(e,j->refs);drop_frame(f);return failure(e,\"cannot construct Promise\",true);}")
		g.C("bool admitted=false,argument=true;const char *code=\"ERR_INVALID_ARG_TYPE\";")
		g.C("if(count<%d||count>UINT32_MAX){f->diagnostic=\"invalid argument count\";goto invalid;}", minArgs)
		// Reserve capacity before getters run. The JS-side count includes
		// preparations and completions being delivered, including reentrancy.
		g.C("if(o->pending>=o->max_pending||!(f->token=goStart(f))){argument=false;code=\"ERR_GONAPI_CAPACITY\";f->diagnostic=\"too many pending calls\";goto invalid;}")
		g.C("if(!o->pending&&napi_ref_threadsafe_function(e,o->events)!=napi_ok){argument=false;code=\"ERR_GONAPI\";f->diagnostic=\"cannot retain dispatcher\";goto invalid;}++o->pending;admitted=true;")
		g.C("f->input_limit=o->max_input_bytes;")
	} else {
		// Initialize the frame header only, without clearing the scratch arena.
		g.C("frame local;frame *f=&local;memset(f,0,offsetof(frame,pool));f->env=e;")
	}
	if fn.Variadic {
		g.C("napi_value *args=reserve(f,count,sizeof(napi_value));if(!args)goto invalid;")
		g.C("if(napi_get_cb_info(e,info,&count,args,%s,NULL)!=napi_ok){f->diagnostic=\"invalid argument count\";goto invalid;}", self)
	} else if !fn.Async && (capacity > 0 || fn.Constructor || fn.Receiver != "" || needsOwner) {
		g.C("if(napi_get_cb_info(e,info,&count,args,%s,%s)!=napi_ok){f->diagnostic=\"invalid argument count\";goto invalid;}", self, data)
	}
	if !fn.Async && needsOwner {
		g.C("f->owner=data;")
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
		g.C("napi_value target;if(napi_get_new_target(e,info,&target)!=napi_ok||!target){f->diagnostic=\"constructor requires new\";goto invalid;}")
		g.C("frame *transfer=NULL;if(count&&class_transfer_input(e,args[0],data,%d,&transfer)){bool wrapped=wrap_handle(e,self,&tag,transfer->result_handle);if(wrapped)transfer->result_handle=0;dispose(f);return wrapped?self:failure_code(e,\"cannot wrap instance\",\"ERR_GONAPI_RESULT\",false);}", g.classes[fn.JSName])
	}
	if !fn.Async && (fn.Variadic || capacity > 0) {
		g.C("if(count<%d||count>UINT32_MAX){f->diagnostic=\"invalid argument count\";goto invalid;}", minArgs)
	}
	if fn.Receiver != "" {
		g.C("bool match=false;if(napi_check_object_type_tag(e,self,&tag,&match)!=napi_ok||!match){f->diagnostic=\"invalid receiver\";goto invalid;}")
		if fn.Async {
			g.C("void *instance=NULL;if(napi_unwrap(e,self,&instance)!=napi_ok||!instance){argument=false;code=\"ERR_GONAPI_CLOSED\";f->diagnostic=\"instance is disposed\";goto invalid;}f->receiver=(uintptr_t)instance;")
		} else {
			g.C("void *instance=NULL;if(napi_unwrap(e,self,&instance)!=napi_ok||!instance){dispose(f);return failure_code(e,\"instance is disposed\",\"ERR_GONAPI_CLOSED\",false);}f->receiver=(uintptr_t)instance;")
		}
	}
	if n > 0 {
		g.C("f->args=reserve(f,%d,sizeof(slot));if(!f->args)goto invalid;", n)
	}
	for j, param := range fn.Params {
		path := literal(fmt.Sprintf("%s argument %d (%s)", fn.JSName, j+1, param.JSName))
		if fn.Variadic && j == n-1 {
			g.C("slot *var=&f->args[%d];var->len=count-%d;var->ptr=reserve(f,var->len,sizeof(slot));if(!var->ptr)goto invalid;", j, j)
			g.C("for(size_t k=0;k<var->len;k++)if(!in%d(e,args[k+%d],f,&((slot*)var->ptr)[k],false)){input_index(f,k);input_prefix(f,%s);goto invalid;}", g.ids[param.Type.Elem.GoType()], j, path)
		} else if !fn.Async && param.Type.Kind == "string" {
			g.C("if(!text_input(e,args[%d],f,&f->args[%d],true)){f->diagnostic=\"expected string\";input_prefix(f,%s);goto invalid;}", j, j, path)
		} else {
			// Ordinary []byte is always copied by decode. Skip the extra C
			// snapshot only when no later reader can reenter JavaScript.
			borrow := !fn.Async && ((param.Type.Kind == "bytes" && scalarTail(fn.Params[j+1:])) ||
				(param.Type.Kind == "typed" && j == n-1 && !hasCallback))
			g.C("if(!in%d(e,args[%d],f,&f->args[%d],%t)){input_prefix(f,%s);goto invalid;}", ids[j], j, j, borrow, path)
		}
	}
	if fn.Async {
		if options {
			g.C("if(count>%d && !watch(e,j,args[%d])){f->diagnostic=\"invalid AbortSignal options\";goto invalid;}", n, n)
		}
		g.C("f->input_limit=0;++o->admitted;goCall%d(f);return result;", i)
	} else {
		if stringCandidate >= 0 {
			g.C("if(!f->args[%d].bits)f->direct=args[%d];", stringCandidate, stringCandidate)
		}
		if g.callback {
			g.C("uint64_t previous=active_callback;")
			if hasCallback {
				g.C("f->callback_token=callback_token();if(!f->callback_token){dispose(f);return failure_code(e,\"callback scope exhausted\",\"ERR_GONAPI_CALLBACK_SCOPE\",false);}active_callback=f->callback_token;")
			} else {
				g.C("active_callback=0;")
			}
		}
		g.C("goCall%d(f);", i)
		if g.callback {
			g.C("active_callback=previous;")
		}
		g.C("if(f->error)callback_error(e,f);")
		if fn.Constructor {
			g.C("else if(wrap_handle(e,self,&tag,f->receiver))result=self;else{goRelease(f->receiver);failure_code(e,\"cannot wrap instance\",\"ERR_GONAPI_RESULT\",false);}")
		} else if result.Kind != "void" {
			if result.Kind == "string" || result.Kind == "bytes" || result.Kind == "typed" {
				g.C("else if(f->direct)result=f->direct;")
			}
			g.C("else if(!out%d(e,&f->out,&result))result=failure_code(e,\"invalid Go result\",\"ERR_GONAPI_RESULT\",false);", out)
		}
		if result.Kind == "class" {
			g.C("release_frame_handle(f);")
		}
		g.C("dispose(f);return result;")
	}
	if fn.Variadic || capacity > 0 || fn.Constructor || fn.Receiver != "" || needsOwner {
		g.C("invalid:")
		if fn.Async {
			g.C("++o->rejected;if(f->token)goForget(f->token);if(f->input_exceeded){code=\"ERR_GONAPI_INPUT_LIMIT\";argument=false;f->diagnostic=\"input exceeds configured arena budget\";}")
			g.C("reject_setup(e,j,f->diagnostic ? f->diagnostic : %s,code,argument);", literal(fn.JSName+": invalid argument or receiver"))
			g.C("if(admitted && !--o->pending)napi_unref_threadsafe_function(e,o->events);")
			g.C("release_call(e,j->refs);drop_frame(f);return result;")
		} else {
			g.C("failure(e,f->diagnostic ? f->diagnostic : %s,true);dispose(f);return NULL;", literal(fn.JSName+": invalid argument or receiver"))
		}
	}
	g.C("}")
	g.Go("//export goCall%d\nfunc goCall%d(f *C.frame){", i, i)
	if !fn.Async {
		g.Go("defer recoverCall(f)")
	}
	if stringCandidate >= 0 {
		g.Go("originalJS:=f.direct;f.direct=nil")
	}
	target := "target"
	var retained []string
	if fn.Receiver != "" {
		g.Go("obj:=receiver[target.%s](f.receiver)", fn.Receiver)
		retained = append(retained, "obj")
		target = "obj.value"
	}
	classParams := false
	for _, param := range fn.Params {
		classParams = classParams || param.Type.Kind == "class"
	}
	if classParams {
		g.Go("a:=unsafe.Slice(f.args,%d)", n)
	}
	for j, param := range fn.Params {
		if param.Type.Kind != "class" {
			continue
		}
		name := fmt.Sprintf("objArg%d", j)
		g.Go("%s:=receiver[target.%s](C.uintptr_t(a[%d].bits))", name, param.Type.Name, j)
		retained = append(retained, name)
	}
	if !fn.Async {
		for _, name := range retained {
			g.Go("defer %s.release()", name)
		}
	}
	args := []string{}
	if fn.Async {
		g.Go("launch(f,func(ctx context.Context){")
		args = append(args, "ctx")
	}
	if fn.Receiver != "" {
		g.Go("if obj==nil{failCode(f,\"ERR_GONAPI_CLOSED\",\"instance is disposed\");return};if !obj.mu.TryLock(){failCode(f,\"ERR_GONAPI_BUSY\",\"instance is busy\");return};defer obj.mu.Unlock()")
	}
	if n > 0 && !classParams {
		g.Go("a:=unsafe.Slice(f.args,%d)", n)
	}
	var locked []string
	if fn.Receiver != "" {
		locked = append(locked, "obj")
	}
	candidate := -1
	for j, param := range fn.Params {
		if param.Type.Kind == "class" {
			name := fmt.Sprintf("objArg%d", j)
			arg := fmt.Sprintf("classArg%d", j)
			g.Go("var %s *target.%s", arg, param.Type.Name)
			g.Go("if a[%d].bits!=0 && %s==nil{failCode(f,\"ERR_GONAPI_CLOSED\",\"instance is disposed\");return}", j, name)
			g.Go("if %s!=nil{", name)
			expr := "true"
			for _, previous := range locked {
				expr += " && any(" + name + ")!=any(" + previous + ")"
			}
			g.Go("if %s {if !%s.mu.TryLock(){failCode(f,\"ERR_GONAPI_BUSY\",\"instance is busy\");return};defer %s.mu.Unlock()};%s=%s.value}", expr, name, name, arg, name)
			locked = append(locked, name)
			args = append(args, arg)
			continue
		}
		if param.Type.Kind == "callback" {
			args = append(args, fmt.Sprintf("makeCallback%d(f,&a[%d])", ids[j], j))
			continue
		}
		if !fn.Async && param.Type.Kind == "string" {
			arg := fmt.Sprintf("directString(f,&a[%d])", j)
			if result.Kind == "string" && candidate < 0 {
				candidate = j
				g.Go("original:=%s", arg)
				arg = "original"
			}
			if param.Type.GoName != "" {
				arg = param.Type.GoType() + "(" + arg + ")"
			}
			args = append(args, arg)
			continue
		}
		borrow := !fn.Async && j == n-1 && param.Type.Kind == "typed" && !fn.Variadic && !hasCallback
		// Nested typed inputs are private copies. Ordinary []byte always has
		// independent Go storage, even when C temporarily reads a direct view.
		args = append(args, fmt.Sprintf("decode%d(&a[%d],%t)", ids[j], j, borrow))
	}
	lhs := []string{}
	if result.Kind == "tuple" {
		for i := range result.Tuple {
			lhs = append(lhs, fmt.Sprintf("value%d", i))
		}
	} else if result.Kind != "void" || fn.Constructor {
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
		g.Go("if err!=nil{applicationError(f,err);return}")
	}
	if fn.Constructor {
		g.Go("if value==nil{failCode(f,\"ERR_GONAPI_RESULT\",\"nil constructor result\");return};f.receiver=newInstance(value)")
	} else if result.Kind != "void" {
		if !fn.Async && result.Kind == "typed" {
			_, tag, width := viewType(result)
			g.Go("if len(value)>=%d {", 1024/width)
			g.Go("if _,ok:=checkedSize(len(value),%d);!ok||C.direct_view(f,unsafe.Pointer(unsafe.SliceData(value)),C.size_t(len(value)),C.napi_%s_array,%d)==0{failCode(f,\"ERR_GONAPI_RESULT\",\"invalid Go result\")}", width, tag, width)
			g.Go("return}")
		}
		if !fn.Async && (result.Kind == "bytes" || result.Kind == "string") {
			data, text := "SliceData", 0
			if result.Kind == "string" {
				data, text = "StringData", 1
				// Immutable JS strings can be reused if conversion is lossless. A
				// lone surrogate would introduce U+FFFD during the UTF-8 read.
				if candidate >= 0 {
					g.Go("if len(value)==len(original)&&unsafe.StringData(string(value))==unsafe.StringData(original)&&!strings.Contains(string(value),\"\\uFFFD\"){if a[%d].bits!=0{f.direct=a[%d].ptr}else{f.direct=originalJS};return}", candidate, candidate)
					g.stringAlias = true
				}
			}
			expr := "value"
			if result.Kind == "string" {
				expr = "string(value)"
			}
			g.Go("if len(value)>=1024{if len(value)>2147483647||C.direct_write(f,unsafe.Pointer(unsafe.%s(%s)),C.size_t(len(value)),%d)==0{failCode(f,\"ERR_GONAPI_RESULT\",\"invalid Go result\")};return}", data, expr, text)
		}
		if result.Kind == "tuple" {
			var values []string
			for i := range result.Tuple {
				values = append(values, fmt.Sprintf("value%d", i))
			}
			g.Go("encode%d(f,&f.out,%s{%s})", out, result.GoType(), strings.Join(values, ","))
		} else {
			g.Go("encode%d(f,&f.out,value)", out)
		}
	}
	if fn.Async {
		if len(retained) == 0 {
			g.Go("},nil)")
		} else {
			g.Go("},func(){")
			for _, name := range retained {
				g.Go("%s.release()", name)
			}
			g.Go("})")
		}
	}
	g.Go("}")
}

func (g *generator) register(p *compiler.Package) {
	g.C("NAPI_MODULE_INIT(){napi_env e=env;if(!load_api())return NULL;")
	if g.async {
		g.C("owner *o=new_owner(e);if(!o)return failure(e,\"initialization failed\",false);")
	} else if len(g.classes) > 0 {
		g.C("owner *o=new_class_owner(e);if(!o)return failure(e,\"initialization failed\",false);")
	} else {
		g.C("owner *o=NULL;")
	}
	if len(g.classes) > 0 {
		g.C("if(!init_classes(o,%d))return failure(e,\"class initialization failed\",false);", len(g.classes))
	}
	for i, f := range p.Funcs {
		if f.Receiver != "" {
			continue
		}
		g.C("{napi_value value;")
		if f.Constructor {
			var methods []string
			var methodFns []int
			for j, m := range p.Funcs {
				if m.Receiver == f.JSName {
					methods = append(methods, literal(m.JSName))
					methodFns = append(methodFns, j)
				}
			}
			g.C("if(napi_define_class(e,%s,NAPI_AUTO_LENGTH,fn%d,o,0,NULL,&value)!=napi_ok)return failure(e,\"class definition failed\",false);", literal(f.JSName), i)
			g.C("if(napi_create_reference(e,value,1,&o->classes[%d])!=napi_ok)return failure(e,\"class definition failed\",false);", g.classes[f.JSName])
			// Install ordinary callback functions on the prototype. The built-in
			// V8 receiver signature on napi_define_class methods would throw
			// before an asynchronous wrapper could return a rejected Promise.
			// Our own class type-tag checks apply to every method instead.
			{
				g.C("napi_value proto;if(napi_get_named_property(e,value,\"prototype\",&proto)!=napi_ok)return failure(e,\"class definition failed\",false);")
				g.C("napi_property_descriptor methods[%d]={0};", len(methods)+1)
				for j, name := range methods {
					g.C("methods[%d].utf8name=%s;methods[%d].attributes=napi_default_method;if(napi_create_function(e,%s,NAPI_AUTO_LENGTH,fn%d,o,&methods[%d].value)!=napi_ok)return failure(e,\"method definition failed\",false);", j, name, j, name, methodFns[j], j)
				}
				j := len(methods)
				g.C("methods[%d].utf8name=\"dispose\";methods[%d].attributes=napi_default_method;if(napi_create_function(e,\"dispose\",NAPI_AUTO_LENGTH,dispose%d,o,&methods[%d].value)!=napi_ok)return failure(e,\"method definition failed\",false);", j, j, g.classes[f.JSName], j)
				g.C("if(napi_define_properties(e,proto,%d,methods)!=napi_ok)return failure(e,\"method definition failed\",false);", len(methods)+1)
			}
		} else {
			g.C("if(napi_create_function(e,%s,NAPI_AUTO_LENGTH,fn%d,o,&value)!=napi_ok)return failure(e,\"function creation failed\",false);", literal(f.JSName), i)
		}
		g.C("if(napi_set_named_property(e,exports,%s,value)!=napi_ok)return failure(e,\"export failed\",false);}", literal(f.JSName))
	}
	if g.async {
		g.C("if(!register_runtime(e,o,exports))return failure(e,\"cannot initialize runtime controls\",false);")
	}
	g.C("return exports;}")
}
