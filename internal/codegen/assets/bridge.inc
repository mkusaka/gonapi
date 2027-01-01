#define BUILDING_NODE_EXTENSION
#define NAPI_VERSION 8
#include "node_api.h"
#include "_cgo_export.h"
#include <limits.h>
#include <math.h>
#include <stdatomic.h>
#include <stdio.h>
#ifdef _WIN32
#include <windows.h>
#define SYMBOL(name) GetProcAddress(GetModuleHandleW(NULL), name)
#else
#include <dlfcn.h>
#define SYMBOL(name) dlsym(RTLD_DEFAULT, name)
#endif

// Go runtime threads may outlive the last Node Worker. Linux c-shared
// libraries have DF_1_NODELETE. Keep the same process lifetime elsewhere.
static bool pin_runtime(void) {
#ifdef _WIN32
  HMODULE module;
  return GetModuleHandleExW(GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS | GET_MODULE_HANDLE_EX_FLAG_PIN,
                            (LPCWSTR)(uintptr_t)&pin_runtime, &module) != 0;
#elif defined(__APPLE__)
  Dl_info info;
  if (!dladdr((void*)&pin_runtime, &info)) return false;
  // Intentionally retain one loader reference for the process lifetime.
  return dlopen(info.dli_fname, RTLD_LAZY | RTLD_LOCAL | RTLD_NOLOAD) != NULL;
#else
  return true;
#endif
}

// Resolve once, including on Windows where the host supplies the ABI.
// Generated API_DECLS retains the exact upstream prototype of every symbol.
API_DECLS

typedef struct pending_call pending_call;
typedef struct {
  napi_env env;
  napi_ref promise, factory, executor;
  pending_call *head, *creating;
  uintptr_t state;
  size_t pending;
  size_t max_pending,max_concurrency,max_input_bytes;
  uint64_t admitted,rejected,delivered,failed;
  napi_threadsafe_function events;
  napi_ref *classes;
  size_t class_count;
  void *transferring;
} owner;

static napi_value failure_code(napi_env e, const char *message, const char *code, bool argument) {
  bool pending = false;
  napi_is_exception_pending(e, &pending);
  if (!pending) {
    if (argument) napi_throw_type_error(e, code, message);
    else napi_throw_error(e, code, message);
  }
  return NULL;
}
static napi_value failure(napi_env e, const char *message, bool argument) {
  return failure_code(e,message,argument ? "ERR_INVALID_ARG_TYPE" : "ERR_GONAPI",argument);
}

// Collect diagnostic context only as failed conversions unwind. Never
// stringify a JS value (which could invoke user code or expose its data).
static bool input_prefix(frame *f,const char *prefix) {
  const char *detail=f->diagnostic ? f->diagnostic : "invalid value";
  size_t n=strlen(prefix), m=strlen(detail);
  if(n>384 || m>384 || n+m+3>768) return false;
  size_t limit=f->input_limit;f->input_limit=0;
  char *p=reserve(f,n+m+3,1);
  f->input_limit=limit;
  if(p){memcpy(p,prefix,n);memcpy(p+n,": ",2);memcpy(p+n+2,detail,m+1);f->diagnostic=p;}
  return false;
}
static bool input_index(frame *f,size_t index) {
  char label[32];
  snprintf(label,sizeof(label),"[%zu]",index);
  return input_prefix(f,label);
}

// Shared by the sync throw and async rejection paths. A Go error can
// contain NUL; use its recorded byte length rather than a C string read.
static bool error_value(napi_env e,const char *message,size_t len,const char *code,bool argument,napi_value *value) {
  napi_value text,c;
  if(napi_create_string_utf8(e,message,len,&text)!=napi_ok ||
     napi_create_string_utf8(e,code,NAPI_AUTO_LENGTH,&c)!=napi_ok) return false;
  return (argument ? napi_create_type_error(e,c,text,value) : napi_create_error(e,c,text,value))==napi_ok;
}
static napi_value callback_error(napi_env e,const frame *f) {
  bool pending=false;
  napi_is_exception_pending(e,&pending);
  if(!pending){
    napi_value error;
    if(error_value(e,f->error,f->error_len,f->error_code ? f->error_code : "ERR_GONAPI",false,&error))
      napi_throw(e,error);
  }
  return NULL;
}

#define CHECK(x) do { if ((x) != napi_ok) return false; } while(0)
#define REQUIRE(x) do { if (!(x)) return false; } while(0)

// Synchronous callbacks run on the JavaScript thread. Copy larger values
// straight between the VM and Go, without allocating intermediate C storage.
// Both APIs copy synchronously and never retain the supplied Go pointer.
int direct_read(frame *f, slot *s, void *dst) {
  size_t written;
  return napi_get_value_string_utf8(f->env, s->ptr, dst, s->len+1, &written) == napi_ok && written == s->len;
}
int direct_write(frame *f, void *src, size_t size, int text) {
  napi_value result;
  napi_status rc = text ? napi_create_string_utf8(f->env, src, size, &result)
                        : napi_create_buffer_copy(f->env, size, src, NULL, &result);
  if (rc != napi_ok) return 0;
  f->direct = result;
  return 1;
}

static bool text_input(napi_env e, napi_value v, frame *f, slot *s, bool direct) {
  s->bits = 0;
  // A truncated UTF-8 sequence may stop three bytes before the terminator.
  // Use the spare arena bytes for short strings; query only on overflow.
  size_t cap = sizeof(f->pool) - f->used;
  size_t n;
  if (cap >= 8) {
    char *p = (char*)f->pool + f->used;
    CHECK(napi_get_value_string_utf8(e, v, p, cap, &n));
    if (n < cap - 4) {
      // The arena capacity and offset are multiples of eight. Even
      // rounded up, n+1 fits exactly where we wrote the string.
      s->ptr = p;
      size_t bytes=(n+8)&~(size_t)7;
      REQUIRE(input_charge(f,bytes));
      f->used += bytes;
      s->len = n;
      return true;
    }
  }
  CHECK(napi_get_value_string_utf8(e, v, NULL, 0, &n));
  if (direct && n >= 1024) {
    REQUIRE(n < INT32_MAX);
    s->bits = 1;
    s->ptr = v;
    s->len = n;
    return true;
  }
  REQUIRE(n < SIZE_MAX && (s->ptr = reserve(f,n+1,1)));
  CHECK(napi_get_value_string_utf8(e, v, s->ptr, n+1, &s->len));
  return true;
}
static bool text_in(napi_env e, napi_value v, frame *f, slot *s) {
  return text_input(e, v, f, s, false);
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
// A transient slot avoids allocating an intermediate C copy of a large
// synchronous result. The VM owns the array buffer before this call returns.
int direct_view(frame *f, void *src, size_t count, napi_typedarray_type type, size_t width) {
  slot input = {.ptr=src, .len=count};
  napi_value result;
  if (!view_out(f->env,&input,&result,type,width)) return 0;
  f->direct = result;
  return 1;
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

