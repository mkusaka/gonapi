// Linux/glibc diagnostic only. Never linked into a gonapi binary.
#include <malloc.h>
#include <node_api.h>

#if !defined(__GLIBC__) || !__GLIBC_PREREQ(2, 33)
#error "the allocator sidecar needs glibc 2.33 or newer"
#endif

static napi_value fail(napi_env env) {
  napi_throw_error(env, NULL, "could not read allocator measurements");
  return NULL;
}

static int field(napi_env env, napi_value out, const char *name, size_t bytes) {
  napi_value n;
  return napi_create_bigint_uint64(env, bytes, &n) == napi_ok &&
         napi_set_named_property(env, out, name, n) == napi_ok;
}

static napi_value sample(napi_env env, napi_callback_info info) {
  (void)info;
  struct mallinfo2 m = mallinfo2();
  napi_value out;
  if (napi_create_object(env, &out) != napi_ok ||
      !field(env, out, "arena", m.arena) ||
      !field(env, out, "uordblks", m.uordblks) ||
      !field(env, out, "fordblks", m.fordblks) ||
      !field(env, out, "hblkhd", m.hblkhd))
    return fail(env);
  return out;
}

// Only after recording every measured round and a separate idle observation.
static napi_value trim(napi_env env, napi_callback_info info) {
  (void)info;
  napi_value released;
  if (napi_get_boolean(env, malloc_trim(0) != 0, &released) != napi_ok)
    return fail(env);
  return released;
}

NAPI_MODULE_INIT() {
  napi_property_descriptor fields[] = {
    {.utf8name = "sample", .method = sample},
    {.utf8name = "trim", .method = trim},
  };
  if (napi_define_properties(env, exports, 2, fields) != napi_ok)
    return fail(env);
  return exports;
}
