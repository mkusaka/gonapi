#define BUILDING_NODE_EXTENSION
#define NAPI_VERSION 8
#include "node_api.h"
#include "_cgo_export.h"
#include <limits.h>
#include <math.h>
#include <stdatomic.h>
#ifdef _WIN32
#include <windows.h>
#define SYMBOL(name) GetProcAddress(GetModuleHandleW(NULL), name)
#else
#include <dlfcn.h>
#define SYMBOL(name) dlsym(RTLD_DEFAULT, name)
#endif

// Resolve once, including on Windows where the host supplies the ABI.
// Generated API_DECLS retains the exact upstream prototype of every symbol.
API_DECLS

typedef struct {
  uintptr_t state;
  size_t pending;
  napi_threadsafe_function events;
} owner;

static napi_value failure(napi_env e, const char *message, bool argument) {
  bool pending = false;
  napi_is_exception_pending(e, &pending);
  if (!pending) {
    if (argument) napi_throw_type_error(e, "ERR_INVALID_ARG_TYPE", message);
    else napi_throw_error(e, "ERR_GONAPI", message);
  }
  return NULL;
}

#define CHECK(x) do { if ((x) != napi_ok) return false; } while(0)
#define REQUIRE(x) do { if (!(x)) return false; } while(0)

static bool text_in(napi_env e, napi_value v, frame *f, slot *s) {
  // A truncated UTF-8 sequence may stop three bytes before the terminator.
  // Use the spare arena bytes for short strings; query only on overflow.
  size_t cap = sizeof(f->pool) - f->used;
  size_t n;
  if (cap >= 8) {
    char *p = (char*)f->pool + f->used;
    CHECK(napi_get_value_string_utf8(e, v, p, cap, &n));
    if (n < cap - 4) {
      s->ptr = reserve(f, n+1, 1);
      s->len = n;
      return true;
    }
  }
  CHECK(napi_get_value_string_utf8(e, v, NULL, 0, &n));
  REQUIRE(n < SIZE_MAX && (s->ptr = reserve(f,n+1,1)));
  CHECK(napi_get_value_string_utf8(e, v, s->ptr, n+1, &s->len));
  return true;
}
static bool view_in(napi_env e, napi_value v, frame *f, slot *s,
                    napi_typedarray_type expected, size_t width, bool borrow) {
  napi_typedarray_type t;
  void *data;
  CHECK(napi_get_typedarray_info(e,v,&t,&s->len,&data,NULL,NULL));
  REQUIRE(t == expected && (!s->len || data));
  if (borrow) s->ptr = data;
  else {
    REQUIRE((s->ptr = reserve(f,s->len,width)));
    if (s->len) memcpy(s->ptr,data,s->len*width);
  }
  return true;
}
static bool view_out(napi_env e, const slot *s, napi_value *v,
                     napi_typedarray_type t, size_t width) {
  napi_value ab;
  void *mem;
  CHECK(napi_create_arraybuffer(e,s->len*width,&mem,&ab));
  if (s->len) memcpy(mem,s->ptr,s->len*width);
  CHECK(napi_create_typedarray(e,t,s->len,ab,0,v));
  return true;
}
static bool nullish(napi_env e,napi_value v,bool *result) {
  napi_valuetype type;
  CHECK(napi_typeof(e,v,&type));
  *result = type == napi_null || type == napi_undefined;
  return true;
}
static bool record(napi_env e,napi_value v) {
  napi_valuetype t;
  bool array;
  CHECK(napi_typeof(e,v,&t));
  CHECK(napi_is_array(e,v,&array));
  return t == napi_object && !array;
}
static bool integer(napi_env e,napi_value v,double lo,double hi,slot *s) {
  double d;
  CHECK(napi_get_value_double(e,v,&d));
  REQUIRE(d >= lo && d <= hi && (double)(int64_t)d == d);
  s->number = d;
  return true;
}
static bool big_in(napi_env e,napi_value v,slot *s,bool sign) {
  bool exact;
  if (sign) {
    int64_t i;
    CHECK(napi_get_value_bigint_int64(e,v,&i,&exact));
    s->bits = (uint64_t)i;
  } else {
    CHECK(napi_get_value_bigint_uint64(e,v,&s->bits,&exact));
  }
  return exact;
}
static bool list_in(napi_env e,napi_value v,frame *f,slot *s) {
  uint32_t n;
  CHECK(napi_get_array_length(e,v,&n));
  s->len = n;
  REQUIRE((s->ptr = reserve(f,n,sizeof(slot))));
  return true;
}
static bool prop(napi_env e,napi_value obj,napi_value key,napi_value value) {
  napi_property_descriptor property = {.name=key, .value=value, .attributes=napi_default_jsproperty};
  CHECK(napi_define_properties(e,obj,1,&property));
  return true;
}

void drop_frame(frame *f) { dispose(f); free(f); }
static void release_handle(napi_env e, void *p, void *hint) { goRelease((uintptr_t)p); }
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
static void shutdown(void *p) {
  owner *o = p;
  goClose(o->state);
  napi_release_threadsafe_function(o->events,napi_tsfn_abort);
}
static void free_owner(napi_env e, void *p, void *hint) { free(p); }
static void deliver(napi_env e,napi_value ignored,void *context,void *data) {
  if (!e) return;
  owner *o = context;
  for (frame *f = goTake(o->state); f;) {
    job *j = (job*)f;
    napi_handle_scope scope;
    napi_open_handle_scope(e,&scope);
    unwatch(e,j);
    napi_value value;
    bool pending=false;
    napi_is_exception_pending(e,&pending);
    if (!pending && !f->error && j->result(e,&f->out,&value))
      napi_resolve_deferred(e,f->promise,value);
    else {
      napi_is_exception_pending(e,&pending);
      if (pending) napi_get_and_clear_last_exception(e,&value);
      else {
        napi_value text;
        napi_create_string_utf8(e,f->error ? f->error : "invalid result",NAPI_AUTO_LENGTH,&text);
        napi_create_error(e,NULL,text,&value);
      }
      napi_reject_deferred(e,f->promise,value);
    }
    napi_close_handle_scope(e,scope);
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
      napi_add_env_cleanup_hook(e,shutdown,o)!=napi_ok) {
    shutdown(o); return NULL;
  }
  return o;
}
