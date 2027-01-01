package napi

import (
	"math"
	"math/rand/v2"
	"testing"
)

func checkRing(t testing.TB, head, offset, capacity int) {
	t.Helper()
	// The sum fits uint even when it would overflow int. This oracle is
	// independent of the branch used by the production helper.
	want := int((uint(head) + uint(offset)) % uint(capacity))
	if got := ringIndex(head, offset, capacity); got != want {
		t.Fatalf("ring index (%d,%d,%d): got %d want %d", head, offset, capacity, got, want)
	}
}

func TestRingIndex(t *testing.T) {
	for _, capacity := range []int{1, 2, 8, 255, 1024, math.MaxInt / 2, math.MaxInt} {
		for _, head := range []int{0, capacity / 2, capacity - 1} {
			for _, offset := range []int{0, capacity / 2, capacity - 1, min(capacity-head, capacity-1)} {
				checkRing(t, head, offset, capacity)
			}
		}
	}
	r := rand.New(rand.NewPCG(0x676f, 0x6e617069))
	for range 10000 {
		cap := max(1, r.Int())
		checkRing(t, r.IntN(cap), r.IntN(cap), cap)
	}
}

func FuzzRingIndex(f *testing.F) {
	f.Add(0, 0, 1)
	f.Add(math.MaxInt-1, math.MaxInt-1, math.MaxInt)
	f.Add(4, 4, 8)
	f.Fuzz(func(t *testing.T, h, o, c int) {
		capacity := max(1, int(uint(c)&uint(math.MaxInt)))
		checkRing(t, int(uint(h)%uint(capacity)), int(uint(o)%uint(capacity)), capacity)
	})
}
