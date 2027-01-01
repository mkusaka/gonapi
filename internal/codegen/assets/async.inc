void drop_frame(frame *f) {
#ifdef GONAPI_CLASSES
  release_frame_handle(f);
#endif
  dispose(f); free(f);
}
typedef bool (*encode)(napi_env, const slot*, napi_value*);
typedef struct {
  frame call;
  encode result;
  pending_call *refs;
} job;

// Only the JS thread touches this list. Native work can survive Worker
// teardown, so references have a lifetime independent of the C job.
struct pending_call {
  pending_call **prev;
  pending_call *next;
  napi_ref resolve, reject, signal, listener;
};

static void release_call(napi_env e, pending_call *r) {
  if (!r) return;
  if (r->prev) {
    *r->prev = r->next;
    if (r->next) r->next->prev = r->prev;
  }
  if (r->resolve) napi_delete_reference(e,r->resolve);
  if (r->reject) napi_delete_reference(e,r->reject);
  if (r->listener) napi_delete_reference(e,r->listener);
  if (r->signal) napi_delete_reference(e,r->signal);
  free(r);
}
static void release_refs(owner *o) {
  // Cleanup hooks cannot execute JS. Deleting Node-API references requires
  // no calls to user code, including Promise resolvers or abort listeners.
  while (o->head) release_call(o->env,o->head);
  if (o->factory) napi_delete_reference(o->env,o->factory);
  if (o->executor) napi_delete_reference(o->env,o->executor);
  if (o->promise) napi_delete_reference(o->env,o->promise);
#ifdef GONAPI_CLASSES
  release_classes(o);
#endif
}

static bool function_ref(napi_env e,napi_value v,napi_ref *out) {
  napi_valuetype t;
  CHECK(napi_typeof(e,v,&t));
  REQUIRE(t==napi_function);
  CHECK(napi_create_reference(e,v,1,out));
  return true;
}

static napi_value executor(napi_env e,napi_callback_info info) {
  napi_value args[2];
  size_t n=2;
  void *data=NULL;
  if (napi_get_cb_info(e,info,&n,args,NULL,&data)!=napi_ok || n!=2 || !data)
    return failure(e,"invalid Promise executor",true);
  pending_call *r=((owner*)data)->creating;
  if (!r || r->resolve || !function_ref(e,args[0],&r->resolve) ||
      !function_ref(e,args[1],&r->reject))
    return failure(e,"invalid Promise resolvers",true);
  return NULL;
}

static bool init_promise(napi_env e,owner *o) {
  napi_value global,ctor,factory;
  napi_valuetype t;
  CHECK(napi_get_global(e,&global));
  CHECK(napi_get_named_property(e,global,"Promise",&ctor));
  REQUIRE(function_ref(e,ctor,&o->promise));
  CHECK(napi_get_named_property(e,ctor,"withResolvers",&factory));
  CHECK(napi_typeof(e,factory,&t));
  if (t==napi_function) return function_ref(e,factory,&o->factory);
  napi_value fn;
  CHECK(napi_create_function(e,"executor",8,executor,o,&fn));
  CHECK(napi_create_reference(e,fn,1,&o->executor));
  return true;
}

// napi_deferred has no public disposal operation for an environment that
// cannot run JS anymore. Own explicitly deletable function references.
static bool make_promise(napi_env e,owner *o,pending_call *r,napi_value *value) {
  napi_value ctor,fn;
  CHECK(napi_get_reference_value(e,o->promise,&ctor));
  if (o->factory) {
    napi_value pair,resolve,reject;
    CHECK(napi_get_reference_value(e,o->factory,&fn));
    CHECK(napi_call_function(e,ctor,fn,0,NULL,&pair));
    REQUIRE(pair && record(e,pair));
    CHECK(napi_get_named_property(e,pair,"promise",value));
    CHECK(napi_get_named_property(e,pair,"resolve",&resolve));
    CHECK(napi_get_named_property(e,pair,"reject",&reject));
    REQUIRE(function_ref(e,resolve,&r->resolve));
    REQUIRE(function_ref(e,reject,&r->reject));
  } else {
    // The executor may be retained by a custom constructor. Store only
    // the long-lived owner in its callback data, never a stack address.
    CHECK(napi_get_reference_value(e,o->executor,&fn));
    pending_call *previous=o->creating;
    o->creating=r;
    napi_status status=napi_new_instance(e,ctor,1,&fn,value);
    o->creating=previous;
    REQUIRE(status==napi_ok && r->resolve && r->reject);
  }
  bool promise;
  CHECK(napi_is_promise(e,*value,&promise));
  REQUIRE(promise);
  r->prev=&o->head;
  r->next=o->head;
  if (o->head) o->head->prev=&r->next;
  o->head=r;
  return true;
}

static void settle(napi_env e,napi_ref ref,napi_value value) {
  napi_value fn,receiver;
  if (napi_get_reference_value(e,ref,&fn)==napi_ok &&
      napi_get_undefined(e,&receiver)==napi_ok)
    napi_call_function(e,receiver,fn,1,&value,NULL);
}

static napi_value cancel(napi_env e, napi_callback_info info) {
  void *data;
  if (napi_get_cb_info(e,info,NULL,NULL,NULL,&data) == napi_ok) goCancel((uintptr_t)data);
  return NULL;
}
static bool watch(napi_env e, job *j, napi_value options) {
  bool skip;
  REQUIRE(nullish(e,options,&skip));
  if (skip) return true;
  napi_value signal,aborted,method,listener,name;
  CHECK(napi_get_named_property(e,options,"signal",&signal));
  REQUIRE(nullish(e,signal,&skip));
  if (skip) return true;
  CHECK(napi_get_named_property(e,signal,"aborted",&aborted));
  bool stopped;
  CHECK(napi_get_value_bool(e,aborted,&stopped));
  if (stopped) { goCancel(j->call.token); return true; }
  CHECK(napi_get_named_property(e,signal,"addEventListener",&method));
  CHECK(napi_create_string_utf8(e,"abort",5,&name));
  CHECK(napi_create_function(e,"cancel",6,cancel,(void*)j->call.token,&listener));
  CHECK(napi_create_reference(e,signal,1,&j->refs->signal));
  CHECK(napi_create_reference(e,listener,1,&j->refs->listener));
  CHECK(napi_call_function(e,signal,method,2,(napi_value[]){name,listener},NULL));
  return true;
}
static void unwatch(napi_env e,job *j) {
  napi_value signal,listener,fn,name;
  if (j->refs && j->refs->signal && j->refs->listener &&
      napi_get_reference_value(e,j->refs->signal,&signal)==napi_ok &&
      napi_get_reference_value(e,j->refs->listener,&listener)==napi_ok &&
      napi_get_named_property(e,signal,"removeEventListener",&fn)==napi_ok &&
      napi_create_string_utf8(e,"abort",5,&name)==napi_ok)
    napi_call_function(e,signal,fn,2,(napi_value[]){name,listener},NULL);

}

static napi_value take_exception(napi_env e) {
  bool pending=false;
  napi_value value=NULL;
  if(napi_is_exception_pending(e,&pending)==napi_ok && pending)
    napi_get_and_clear_last_exception(e,&value);
  return value;
}

// Once the Promise exists, argument conversion, admission and setup
// failures reject it. First capture an existing JS getter exception so
// listener cleanup cannot replace the caller's original error.
static void reject_setup(napi_env e,job *j,const char *message,const char *code,bool argument) {
  napi_value error=take_exception(e);
  if(!error) {
    error_value(e,message,NAPI_AUTO_LENGTH,code,argument,&error);
    if(!error) error=take_exception(e);
  }
  unwatch(e,j);
  napi_value cleanup=take_exception(e);
  if(!error) error=cleanup;
  if(error) settle(e,j->refs->reject,error);
}

int wake_owner(void *p) {
  return napi_call_threadsafe_function(((owner*)p)->events,NULL,napi_tsfn_nonblocking);
}
static void gonapi_shutdown(void *p) {
  owner *o = p;
  release_refs(o);
  goClose(o->state);
  o->state = 0;
  napi_release_threadsafe_function(o->events,napi_tsfn_abort);
}
static void free_owner(napi_env e, void *p, void *hint) { free(p); }
static bool job_error(napi_env e, const frame *f, napi_value *value) {
  const char *message = f->error ? f->error : "invalid result";
  size_t length=f->error ? f->error_len : NAPI_AUTO_LENGTH;
  const char *code=f->error_code ? f->error_code : "ERR_GONAPI_RESULT";
  if (f->aborted) {
    message = "The operation was aborted";
    length=NAPI_AUTO_LENGTH;
    code="ABORT_ERR";
  }
  REQUIRE(error_value(e,message,length,code,false,value));
  if (f->aborted) {
    napi_value name;
    CHECK(napi_create_string_utf8(e,"AbortError",NAPI_AUTO_LENGTH,&name));
    napi_property_descriptor desc = {
      .utf8name="name", .value=name, .attributes=napi_writable | napi_configurable
    };
    CHECK(napi_define_properties(e,*value,1,&desc));
  }
  return true;
}
static void deliver(napi_env e,napi_value ignored,void *context,void *data) {
  if (!e) return;
  owner *o = context;
  if (!o->state) return;
  for (frame *f = goTake(o->state); f;) {
    job *j = (job*)f;
    napi_handle_scope scope = NULL;
    // The TSFN callback already owns a scope. A nested scope per completion
    // bounds temporary handle growth when one notification drains a batch.
    napi_open_handle_scope(e,&scope);
    unwatch(e,j);
    napi_value value = NULL;
    bool pending=false;
    napi_is_exception_pending(e,&pending);
    ++o->delivered;
    if (!pending && !f->aborted && !f->error && j->result(e,&f->out,&value))
      settle(e,j->refs->resolve,value);
    else {
      ++o->failed;
      value = NULL;
      napi_is_exception_pending(e,&pending);
      if (pending) napi_get_and_clear_last_exception(e,&value);
      else if (!job_error(e,f,&value)) {
        napi_is_exception_pending(e,&pending);
        if (pending) napi_get_and_clear_last_exception(e,&value);
      }
      if (value) settle(e,j->refs->reject,value);
    }
    release_call(e,j->refs);
    if (scope) napi_close_handle_scope(e,scope);
    if (!--o->pending) napi_unref_threadsafe_function(e,o->events);
    frame *next=f->next;
    drop_frame(f);
    f=next;
  }
}
static owner *new_owner(napi_env e) {
  owner *o=calloc(1,sizeof(owner));
  napi_value name;
  if (!o) return NULL;
  o->env=e;
  o->max_pending=o->max_concurrency=4096;
  if (!init_promise(e,o) ||
      napi_create_string_utf8(e,"gonapi",6,&name)!=napi_ok ||
      napi_create_threadsafe_function(e,NULL,NULL,name,0,1,o,free_owner,o,deliver,&o->events)!=napi_ok) {
    release_refs(o); free(o);return NULL;
  }
  o->state=goOpen();
  if (napi_unref_threadsafe_function(e,o->events)!=napi_ok ||
      napi_add_env_cleanup_hook(e,gonapi_shutdown,o)!=napi_ok) {
    gonapi_shutdown(o); return NULL;
  }
  return o;
}

#define GONAPI_POLICY_LIMIT 65536
static bool runtime_limit(napi_env e,napi_value options,const char *name,size_t *value,bool *provided,double lo,double hi) {
  napi_value v;
  napi_valuetype type;
  slot s;
  CHECK(napi_get_named_property(e,options,name,&v));
  CHECK(napi_typeof(e,v,&type));
  *provided=type!=napi_undefined;
  if(!*provided)return true;
  REQUIRE(integer(e,v,lo,hi,&s));
  *value=(size_t)s.number;
  return true;
}
static napi_value runtime_configure(napi_env e,napi_callback_info info) {
  size_t count=1;
  napi_value options,undefined;
  void *data=NULL;
  if(napi_get_cb_info(e,info,&count,&options,NULL,&data)!=napi_ok||count!=1||!data)
    return failure(e,"configure requires an options object",true);
  owner *o=data;
  if(o->pending)return failure_code(e,"configure requires an idle dispatcher","ERR_GONAPI_BUSY",false);
  size_t pending=o->max_pending,concurrency=o->max_concurrency,bytes=o->max_input_bytes;
  bool p,c,b;
  if(!record(e,options)||!runtime_limit(e,options,"maxPending",&pending,&p,1,GONAPI_POLICY_LIMIT)||
      !runtime_limit(e,options,"maxConcurrency",&concurrency,&c,1,GONAPI_POLICY_LIMIT)||
      !runtime_limit(e,options,"maxInputBytes",&bytes,&b,0,INT32_MAX))
    return failure(e,"invalid runtime limits (maxPending/maxConcurrency 1..65536, maxInputBytes 0..2147483647)",true);
  if(!c&&concurrency>pending)concurrency=pending;
  if(concurrency>pending)return failure(e,"maxConcurrency cannot exceed maxPending",true);
  // Reading properties can invoke user JS and reenter the addon.
  if(o->pending||!goConfigure(o->state,(uint32_t)pending,(uint32_t)concurrency))
    return failure_code(e,"configure requires an idle dispatcher","ERR_GONAPI_BUSY",false);
  o->max_pending=pending;o->max_concurrency=concurrency;o->max_input_bytes=bytes;
  if(napi_get_undefined(e,&undefined)!=napi_ok)return NULL;
  return undefined;
}
static bool number_prop(napi_env e,napi_value obj,const char *key,uint32_t n) {
  napi_value value;
  CHECK(napi_create_uint32(e,n,&value));
  napi_property_descriptor property={.utf8name=key,.value=value,.attributes=napi_default_jsproperty};
  CHECK(napi_define_properties(e,obj,1,&property));
  return true;
}
static bool bigint_prop(napi_env e,napi_value obj,const char *key,uint64_t n) {
  napi_value value;
  CHECK(napi_create_bigint_uint64(e,n,&value));
  napi_property_descriptor property={.utf8name=key,.value=value,.attributes=napi_default_jsproperty};
  CHECK(napi_define_properties(e,obj,1,&property));
  return true;
}
static napi_value runtime_stats(napi_env e,napi_callback_info info) {
  void *data=NULL;
  napi_value result;
  if(napi_get_cb_info(e,info,NULL,NULL,NULL,&data)!=napi_ok||!data)
    return failure(e,"invalid stats callback",true);
  owner *o=data;
  uint32_t running=0,waiting=0;
  goStats(o->state,&running,&waiting);
  if(napi_create_object(e,&result)!=napi_ok||
      !number_prop(e,result,"pending",(uint32_t)o->pending)||
      !number_prop(e,result,"running",running)||
      !number_prop(e,result,"waiting",waiting)||
      !number_prop(e,result,"maxPending",(uint32_t)o->max_pending)||
      !number_prop(e,result,"maxConcurrency",(uint32_t)o->max_concurrency)||
      !number_prop(e,result,"maxInputBytes",(uint32_t)o->max_input_bytes)||
      !bigint_prop(e,result,"admitted",o->admitted)||
      !bigint_prop(e,result,"setupRejected",o->rejected)||
      !bigint_prop(e,result,"delivered",o->delivered)||
      !bigint_prop(e,result,"failed",o->failed))
    return failure(e,"cannot create runtime stats",false);
  return result;
}
static bool register_runtime(napi_env e,owner *o,napi_value exports) {
  napi_value control;
  CHECK(napi_create_object(e,&control));
  napi_property_descriptor methods[]={
    {.utf8name="configure",.method=runtime_configure,.data=o,.attributes=napi_default_method},
    {.utf8name="stats",.method=runtime_stats,.data=o,.attributes=napi_default_method},
  };
  CHECK(napi_define_properties(e,control,2,methods));
  CHECK(napi_set_named_property(e,exports,"$gonapi",control));
  return true;
}
