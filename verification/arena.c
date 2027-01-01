/* Exercise the production C allocation helper independently of Node.
 * Deliberately keep all allocations alive until dispose. */
#include <assert.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include "wire.h"

static uint32_t state = 0x6a09e667u;
static uint32_t next(void) {
  state ^= state << 13;
  state ^= state >> 17;
  state ^= state << 5;
  return state;
}

typedef struct {
  unsigned char *data;
  size_t size;
  unsigned char pattern;
} sample;

int main(void) {
  // A configured async budget counts rounded requests, including unused
  // padding, independently of the inline/overflow storage decision.
  {
    frame f={0};
    f.input_limit=1056;
    assert(reserve(&f,1023,1));
    assert(f.input_used==1024);
    assert(reserve(&f,5,4));
    assert(f.input_used==1048);
    assert(!reserve(&f,9,1));
    assert(f.input_exceeded && f.input_used==1048);
    assert(reserve(&f,8,1));
    assert(f.input_used==f.input_limit);
    assert(!reserve(&f,1,1));
    f.input_limit=0;
    assert(reserve(&f,4096,1));
    assert(f.input_used==1056);
    dispose(&f);
  }
  for (unsigned round=0; round<32; ++round) {
    frame f = {0};
    sample samples[512];
    assert(!reserve(&f,1,0));
    assert(!reserve(&f,SIZE_MAX,8));
    assert(!reserve(&f,(size_t)INT32_MAX,2));
    for (size_t i=0; i<sizeof(samples)/sizeof(samples[0]); ++i) {
      size_t n = next() % 197;
      size_t width = 1 + next() % 13;
      size_t size = n * width;
      unsigned char *p = reserve(&f,n,width);
      assert(p);
      assert((uintptr_t)p % 8 == 0);
      assert(f.used <= sizeof(f.pool));
      unsigned char pattern = (unsigned char)(next() & 255);
      samples[i] = (sample){p,size,pattern};
      if (size) memset(p,pattern,size);
      // Detect overlapping live intervals (including prior empty slots).
      if (size) for (size_t j=0; j<i; ++j) {
        if (!samples[j].size) continue;
        uintptr_t a=(uintptr_t)p, b=(uintptr_t)samples[j].data;
        assert(a+size<=b || b+samples[j].size<=a);
      }
    }
    for (size_t i=0; i<sizeof(samples)/sizeof(samples[0]); ++i)
      for (size_t j=0; j<samples[i].size; ++j)
        assert(samples[i].data[j]==samples[i].pattern);
    dispose(&f);
    assert(!f.blocks);
  }
  puts("C arena bounds, alignment, disjointness and retention passed");
}
