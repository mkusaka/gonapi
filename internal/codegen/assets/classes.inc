static void release_handle(napi_env e, void *p, void *hint) { goRelease((uintptr_t)p); }
