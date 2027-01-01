#ifndef GONAPI_WIRE_H
#define GONAPI_WIRE_H
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include "js_native_api_types.h"

_Static_assert(sizeof(void*) == 8, "gonapi requires a 64-bit target");

// All pointers crossing the ABI point at C memory. The frame owns every
// allocation except explicitly borrowed, synchronous typed-array views.
typedef struct slot {
  double number;
  uint64_t bits;
  void *ptr;
  size_t len;
} slot;
typedef struct block {
  struct block *next;
  size_t capacity, used;
} block;
_Static_assert(sizeof(block) % 8 == 0, "unaligned block storage");
typedef struct frame {
  slot *args;
  slot out;
  uintptr_t receiver, state, token, result_handle;
  void *owner;
  void *env, *direct; // Only synchronous frames may hold JavaScript values.
  struct frame *next;
  uint64_t callback_token;
  char *error, *error_code;
  const char *diagnostic;
  size_t error_len;
  size_t input_limit,input_used;
  int input_exceeded;
  int aborted;
  size_t used;
  block *blocks;
  uint64_t pool[128];
} frame;

// Optional async input budget counts rounded requested arena bytes, not
// block capacity or Go heap bytes. Zero disables the budget.
static inline int input_charge(frame *f,size_t bytes) {
  if(!f->input_limit)return 1;
  if(bytes>f->input_limit-f->input_used){f->input_exceeded=1;return 0;}
  f->input_used+=bytes;
  return 1;
}

static inline void *reserve(frame *f, size_t n, size_t width) {
  if (!width || n > (SIZE_MAX - sizeof(block) - 7) / width) return NULL;
  size_t bytes = (n * width + 7) & ~(size_t)7;
  if (!input_charge(f,bytes)||bytes > INT32_MAX) return NULL;
  if (bytes <= sizeof(f->pool) - f->used) {
    void *p = (char*)f->pool + f->used;
    f->used += bytes;
    return p;
  }
  // Reuse the newest overflow block for small nested codec allocations.
  // Large requests retain an exact-size block. Every returned address is
  // eight-byte aligned, and the frame owns the chain until disposal.
  block *b = f->blocks;
  if (b && bytes <= b->capacity - b->used) {
    void *p = (char*)(b + 1) + b->used;
    b->used += bytes;
    return p;
  }
  size_t capacity = bytes < 4096 ? 4096 : bytes;
  b = malloc(sizeof(block) + capacity);
  if (!b) return NULL;
  b->next = f->blocks;
  b->capacity = capacity;
  b->used = bytes;
  f->blocks = b;
  return b + 1;
}

static inline void dispose(frame *f) {
  while (f->blocks) {
    block *b = f->blocks;
    f->blocks = b->next;
    free(b);
  }
}
int direct_read(frame *f, slot *s, void *dst);
int direct_write(frame *f, void *src, size_t size, int text);
int direct_view(frame *f, void *src, size_t count, napi_typedarray_type type, size_t width);
int callback_allowed(uint64_t token);
int invoke_callback(uint64_t token,frame *outer,void *function,frame *tmp,int codec);
void drop_frame(frame *f);
int wake_owner(void *owner);
#endif
