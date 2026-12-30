void drop_frame(frame *f) { dispose(f); free(f); }
typedef bool (*encode)(napi_env, const slot*, napi_value*);
typedef struct {
  frame call;
  encode result;
  napi_ref signal, listener;
} job;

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
  CHECK(napi_create_reference(e,signal,1,&j->signal));
  CHECK(napi_create_reference(e,listener,1,&j->listener));
  CHECK(napi_call_function(e,signal,method,2,(napi_value[]){name,listener},NULL));
  return true;
}
static void unwatch(napi_env e,job *j) {
  napi_value signal,listener,fn,name;
  if (j->signal && j->listener &&
      napi_get_reference_value(e,j->signal,&signal)==napi_ok &&
      napi_get_reference_value(e,j->listener,&listener)==napi_ok &&
      napi_get_named_property(e,signal,"removeEventListener",&fn)==napi_ok &&
      napi_create_string_utf8(e,"abort",5,&name)==napi_ok)
    napi_call_function(e,signal,fn,2,(napi_value[]){name,listener},NULL);
  if (j->listener) napi_delete_reference(e,j->listener);
  if (j->signal) napi_delete_reference(e,j->signal);
}

int wake_owner(void *p) {
  return napi_call_threadsafe_function(((owner*)p)->events,NULL,napi_tsfn_nonblocking);
}
static void gonapi_shutdown(void *p) {
  owner *o = p;
  goClose(o->state);
  o->state = 0;
  napi_release_threadsafe_function(o->events,napi_tsfn_abort);
}
static void free_owner(napi_env e, void *p, void *hint) { free(p); }
static bool job_error(napi_env e, const frame *f, napi_value *value) {
  napi_value text, code = NULL;
  const char *message = f->error ? f->error : "invalid result";
  if (f->aborted) {
    message = "The operation was aborted";
    CHECK(napi_create_string_utf8(e,"ABORT_ERR",NAPI_AUTO_LENGTH,&code));
  }
  CHECK(napi_create_string_utf8(e,message,NAPI_AUTO_LENGTH,&text));
  CHECK(napi_create_error(e,code,text,value));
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
    if (!pending && !f->aborted && !f->error && j->result(e,&f->out,&value))
      napi_resolve_deferred(e,f->promise,value);
    else {
      value = NULL;
      napi_is_exception_pending(e,&pending);
      if (pending) napi_get_and_clear_last_exception(e,&value);
      else if (!job_error(e,f,&value)) {
        napi_is_exception_pending(e,&pending);
        if (pending) napi_get_and_clear_last_exception(e,&value);
      }
      if (value) napi_reject_deferred(e,f->promise,value);
    }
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
  if (napi_create_string_utf8(e,"gonapi",6,&name)!=napi_ok ||
      napi_create_threadsafe_function(e,NULL,NULL,name,0,1,o,free_owner,o,deliver,&o->events)!=napi_ok) {
    free(o);return NULL;
  }
  o->state=goOpen();
  if (napi_unref_threadsafe_function(e,o->events)!=napi_ok ||
      napi_add_env_cleanup_hook(e,gonapi_shutdown,o)!=napi_ok) {
    gonapi_shutdown(o); return NULL;
  }
  return o;
}
