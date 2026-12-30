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
      f->used += (n + 8) & ~(size_t)7;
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

