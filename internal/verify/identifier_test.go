package verify

import (
	"strings"
	"testing"
)

func TestIdentifierAlphabet(t *testing.T) {
	const first = "$_ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	const rest = first + "0123456789"
	for i := range 256 {
		b := byte(i)
		if IsIdentStart(b) != (strings.IndexByte(first, b) >= 0) || IsIdentContinue(b) != (strings.IndexByte(rest, b) >= 0) {
			t.Errorf("byte %d has wrong identifier membership", i)
		}
	}
}

func BenchmarkIdentifierByte(b *testing.B) {
	for b.Loop() {
		_ = IsIdentContinue('z')
	}
}
