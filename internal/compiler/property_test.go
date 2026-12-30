package compiler

import (
	"regexp"
	"strings"
	"testing"
	"testing/quick"
	"unicode/utf8"
)

var asciiIdentifier = regexp.MustCompile("^[A-Za-z_$][A-Za-z_$0-9]*$")

func TestGoNamesProperty(t *testing.T) {
	// Generate valid and invalid names in comparable proportions.
	for _, fn := range []func([]byte) bool{
		func(b []byte) bool { return identifier(string(b)) == asciiIdentifier.Match(b) },
		func(b []byte) bool {
			const alphabet = "aZAWERTY_B$039"
			for i, v := range b {
				b[i] = alphabet[int(v)%len(alphabet)]
			}
			s := string(b)
			return identifier(s) == asciiIdentifier.MatchString(s) && lowerCamel(lowerCamel(s)) == lowerCamel(s)
		},
	} {
		if err := quick.Check(fn, &quick.Config{MaxCount: 1000}); err != nil {
			t.Fatal(err)
		}
	}
}

func FuzzName(f *testing.F) {
	for _, s := range []string{"Name", "ID", "URLParser", "_x", "π", "abc\x00", "$var2", "", "prototype"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if identifier(s) != asciiIdentifier.MatchString(s) {
			t.Fatal("identifier mismatch")
		}
		if validName(s) && !identifier(s) {
			t.Fatal("invalid accepted identifier")
		}
		if got := lowerCamel(s); !utf8.ValidString(got) || lowerCamel(got) != got {
			t.Fatal("unstable normalized name")
		}
	})
}

func FuzzDirective(f *testing.F) {
	for _, s := range []string{"//napi:export", "//napi:method name=foo", "//napi:class", "//napi:constructor", "//napi:export name=\x00", "//gonapi:export"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, err := parseDirective(s)
		if err != nil || d.kind == "" {
			return
		}
		var b strings.Builder
		b.WriteString("//napi:" + d.kind)
		if d.name != "" {
			if !validName(d.name) {
				t.Fatal("bad alias")
			}
			b.WriteString(" name=" + d.name)
		}
		got, err := parseDirective(b.String())
		if err != nil || got != d {
			t.Fatal("directive failed to round trip")
		}
	})
}
