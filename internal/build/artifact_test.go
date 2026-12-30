package build

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func TestReleaseLocationCheck(t *testing.T) {
	dir := t.TempDir()
	wide, err := binary.Append(nil, binary.LittleEndian, utf16.Encode([]rune(dir)))
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{[]byte("header" + dir), wide} {
		if checkLocations(data, dir) == nil {
			t.Fatal("location accepted")
		}
	}
	if err := checkLocations([]byte("github.com/mkusaka/gonapi"), dir, ""); err != nil {
		t.Fatal(err)
	}
}
