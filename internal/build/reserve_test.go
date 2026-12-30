package build

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReservePackage(t *testing.T) {
	root := t.TempDir()
	const target = "linux-x64-gnu"
	dir, err := reservePackage(root, target)
	if err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dir, "sentinel")
	if err := os.WriteFile(keep, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := reservePackage(root, target); err == nil {
		t.Fatal("reserved an existing directory")
	}
	if got, err := os.ReadFile(keep); err != nil || string(got) != "preserve" {
		t.Fatal("changed an existing directory")
	}
	if _, err := reservePackage(root, "darwin-arm64"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if next, err := reservePackage(root, target); err != nil || next != dir {
		t.Fatal("unstable package identity")
	}
	for _, invalid := range []string{"", "../other", `a\b`, "c:drive"} {
		if _, err := reservePackage(root, invalid); err == nil {
			t.Fatalf("accepted invalid target %q", invalid)
		}
	}
}
