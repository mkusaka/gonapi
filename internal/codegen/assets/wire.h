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
typedef struct block { struct block *next; } block;
typedef struct frame {
  slot *args;
  slot out;
  uintptr_t receiver, state, token;
  void *owner;
  void *env, *direct; // Only synchronous frames may hold JavaScript values.
  struct frame *next;
  char *error;
  int aborted;
  size_t used;
  block *blocks;
  uint64_t pool[128];
} frame;

static inline void *reserve(frame *f, size_t n, size_t width) {
  if (!width || n > (SIZE_MAX - sizeof(block) - 7) / width) return NULL;
  size_t bytes = (n * width + 7) & ~(size_t)7;
  if (bytes > INT32_MAX) return NULL;
  if (bytes <= sizeof(f->pool) - f->used) {
    void *p = (char*)f->pool + f->used;
    f->used += bytes;
    return p;
  }
  block *b = malloc(sizeof(block) + bytes);
  if (!b) return NULL;
  b->next = f->blocks;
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
void drop_frame(frame *f);
int wake_owner(void *owner);
#endif
