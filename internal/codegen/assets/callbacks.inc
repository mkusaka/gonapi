// An ordinary Go callback can only invoke JavaScript within the originating
// synchronous call and on its owning C thread. Never dereference a saved
// environment or frame until its unique thread-local scope token matches.
static _Thread_local uint64_t active_callback;
static atomic_uint_fast64_t callback_sequence;
static uint64_t callback_token(void) {
  uint_fast64_t old=atomic_load(&callback_sequence);
  for (;;) {
    if(old==UINT64_MAX)return 0;
    if(atomic_compare_exchange_weak(&callback_sequence,&old,old+1))return old+1;
  }
}
int callback_allowed(uint64_t token) {return token&&active_callback==token;}
