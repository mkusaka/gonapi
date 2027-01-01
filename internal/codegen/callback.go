package codegen

import "github.com/mkusaka/gonapi/internal/compiler"

// callbackCodecs are generated alongside the regular codecs. All callback
// values are data copies; only the scoped C thread can touch the JS value.
type callbackCodecs struct{ id, arg, result int }

func (g *generator) emitCallbacks() {
	if !g.callback {
		return
	}
	g.C("int invoke_callback(uint64_t token,frame *outer,void *function,frame *tmp,int codec){")
	g.C("if(!callback_allowed(token))return 1;napi_env e=outer->env;napi_handle_scope scope;")
	g.C("if(napi_open_handle_scope(e,&scope)!=napi_ok)return 3;napi_value arg,value,recv;int status=3;")
	g.C("switch(codec){")
	for _, c := range g.callbackCases {
		g.C("case %d:", c.id)
		g.C("if(!out%d(e,&tmp->out,&arg)||napi_get_undefined(e,&recv)!=napi_ok)break;", c.arg)
		g.C("if(napi_call_function(e,recv,function,1,&arg,&value)!=napi_ok){status=2;break;}")
		// Promise objects must not fall through object codecs, which might
		// otherwise accept a Promise as an empty map or all-optional record.
		g.C("{bool promise=false;if(napi_is_promise(e,value,&promise)!=napi_ok||promise){status=4;break;}}")
		g.C("tmp->args=reserve(tmp,1,sizeof(slot));if(!tmp->args||!in%d(e,value,tmp,tmp->args,false)){status=4;break;}status=0;break;", c.result)
	}
	g.C("default:break;}")
	g.C("bool pending=false;napi_is_exception_pending(e,&pending);if(pending)status=2;napi_close_handle_scope(e,scope);return status;}")
}

// Each invocation owns its own temporary C frame. It is safe to retain the
// Go function, but it cannot access JS after the originating call or off its
// thread. Values are copied both ways, including typed views in the result.
func (g *generator) emitCallback(id, arg, result int, t compiler.Type) {
	g.Go("func makeCallback%d(f *C.frame,s *C.slot) %s {", id, t.GoType())
	g.Go("token:=f.callback_token;function:=s.ptr;return func(value %s)(result %s,err error){", t.Elem.GoType(), t.Tuple[0].GoType())
	g.Go("if C.callback_allowed(token)==0{return result,bindingError{\"ERR_GONAPI_CALLBACK_SCOPE\",\"callback outside its synchronous call or owning thread\"}}")
	g.Go("tmp:=(*C.frame)(C.calloc(1,C.size_t(unsafe.Sizeof(C.frame{}))));if tmp==nil{return result,bindingError{\"ERR_GONAPI_CALLBACK_VALUE\",\"cannot allocate callback frame\"}}")
	g.Go("defer func(){C.dispose(tmp);C.free(unsafe.Pointer(tmp))}();defer func(){if recover()!=nil{err=bindingError{\"ERR_GONAPI_CALLBACK_VALUE\",\"cannot convert callback data\"}}}()")
	g.Go("encode%d(tmp,&tmp.out,value);if tmp.error!=nil{return result,bindingError{\"ERR_GONAPI_CALLBACK_VALUE\",\"cannot convert callback argument\"}}", arg)
	g.Go("switch C.invoke_callback(token,f,function,tmp,C.int(%d)){", id)
	g.Go("case 0:return decode%d(tmp.args,false),nil", result)
	g.Go("case 1:return result,bindingError{\"ERR_GONAPI_CALLBACK_SCOPE\",\"callback outside its synchronous call or owning thread\"}")
	g.Go("case 2:return result,bindingError{\"ERR_GONAPI_CALLBACK_THROW\",\"JavaScript callback threw\"}")
	g.Go("case 4:return result,bindingError{\"ERR_GONAPI_CALLBACK_RESULT\",\"invalid JavaScript callback result\"}")
	g.Go("default:return result,bindingError{\"ERR_GONAPI_CALLBACK_VALUE\",\"cannot convert callback argument\"}}}}")
}
