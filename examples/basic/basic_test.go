package basic

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

func TestXOR(t *testing.T) {
	random := rand.New(rand.NewPCG(82, 71))
	for range 256 {
		size := random.IntN(65537)
		input := make([]byte, size)
		for i := range input {
			input[i] = byte(random.Uint32())
		}
		expected := bytes.Clone(input)
		for i := range expected {
			expected[i] ^= 0x5a
		}
		got := XorBytes(bytes.Clone(input))
		if !bytes.Equal(got, expected) {
			t.Fatalf("incorrect transform for size %d", size)
		}
		XorInPlace(got)
		if !bytes.Equal(got, input) {
			t.Fatalf("failed round trip for size %d", size)
		}
	}
}

func BenchmarkXOR(b *testing.B) {
	for _, size := range []int{64 << 10, 1 << 20} {
		label := "64KiB"
		if size > 64<<10 {
			label = "1MiB"
		}
		b.Run(label, func(b *testing.B) {
			data := make([]byte, size)
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				XorInPlace(data)
			}
		})
	}
}
