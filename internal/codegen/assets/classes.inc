static void release_handle(napi_env e, void *p, void *hint) { goRelease((uintptr_t)p); }

typedef struct class_transfer {
  frame *f;
  size_t index;
  napi_value token;
} class_transfer;

static void release_frame_handle(frame *f) {
  if(f->result_handle){goRelease(f->result_handle);f->result_handle=0;}
}

static void release_classes(owner *o) {
  for(size_t i=0;i<o->class_count;i++)
    if(o->classes[i])napi_delete_reference(o->env,o->classes[i]);
  free(o->classes);o->classes=NULL;o->class_count=0;
}
static bool init_classes(owner *o,size_t count) {
  o->classes=calloc(count,sizeof(napi_ref));
  if(!o->classes)return false;
  o->class_count=count;
  return true;
}
static void class_shutdown(void *p) {
  owner *o=p;
  release_classes(o);
  free(o);
}
static owner *new_class_owner(napi_env e) {
  owner *o=calloc(1,sizeof(owner));
  if(!o)return NULL;
  o->env=e;
  if(napi_add_env_cleanup_hook(e,class_shutdown,o)!=napi_ok){free(o);return NULL;}
  return o;
}
static bool class_input(napi_env e,napi_value v,slot *s,const napi_type_tag *tag) {
  bool nilValue;
  REQUIRE(nullish(e,v,&nilValue));
  s->bits=0;
  if(nilValue)return true;
  bool match=false;
  CHECK(napi_check_object_type_tag(e,v,tag,&match));
  REQUIRE(match);
  void *handle=NULL;
  CHECK(napi_unwrap(e,v,&handle));
  REQUIRE(handle);
  s->bits=(uintptr_t)handle;
  return true;
}
static bool wrap_handle(napi_env e,napi_value value,const napi_type_tag *tag,uintptr_t handle) {
  CHECK(napi_type_tag_object(e,value,tag));
  CHECK(napi_wrap(e,value,(void*)handle,release_handle,NULL,NULL));
  return true;
}

// A factory return uses a private, native one-shot constructor operation.
// A plain object provides identity without the native External wrapper,
// whose weak callback is not guaranteed to run on forced isolate teardown.
// The token is compared against the active transfer before data is read.
// The actual Go handle remains owned by the frame until wrapping succeeds.
static bool class_output(napi_env e,const slot *s,napi_value *value,size_t index) {
  frame *f=s->ptr;
  if(!f->result_handle)return napi_get_null(e,value)==napi_ok;
  owner *o=f->owner;
  if(!o||index>=o->class_count)return false;
  napi_value ctor,token;
  CHECK(napi_get_reference_value(e,o->classes[index],&ctor));
  CHECK(napi_create_object(e,&token));
  class_transfer transfer={f,index,token};
  void *previous=o->transferring;o->transferring=&transfer;
  napi_status status=napi_new_instance(e,ctor,1,&token,value);
  o->transferring=previous;
  return status==napi_ok && !f->result_handle;
}
static bool class_transfer_input(napi_env e,napi_value arg,owner *o,size_t index,frame **out) {
  *out=NULL;
  if(!o||!o->transferring)return false;
  class_transfer *t=o->transferring;
  bool same=false;
  if(napi_strict_equals(e,arg,t->token,&same)!=napi_ok||!same)return false;
  if(t->index!=index||!t->f->result_handle)return false;
  *out=t->f;
  return true;
}

static napi_value class_dispose(napi_env e,napi_callback_info info,const napi_type_tag *tag) {
  napi_value self,undefined;
  if(napi_get_cb_info(e,info,NULL,NULL,&self,NULL)!=napi_ok)return failure(e,"invalid receiver",true);
  bool match=false;
  if(napi_check_object_type_tag(e,self,tag,&match)!=napi_ok||!match)return failure(e,"invalid receiver",true);
  void *handle=NULL;
  // Remove the finalizer and release exactly once. Correctly tagged,
  // already disposed instances can be disposed again without effect.
  if(napi_remove_wrap(e,self,&handle)==napi_ok&&handle)goRelease((uintptr_t)handle);
  if(napi_get_undefined(e,&undefined)!=napi_ok)return NULL;
  return undefined;
}
