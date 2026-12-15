package main

import (
	"bytes"
	"github.com/adrg/xdg"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateSeed(t *testing.T) {
	root := t.TempDir()
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_DATA_HOME", root)
	xdg.Reload()
	p := filepath.Join(root, "teleopen", "identity.key")
	k := bytes.Repeat([]byte{77}, 32)
	if e := savePlain(p, k); e != nil {
		t.Fatal(e)
	}
	if e := savePlain(p, k); e == nil {
		t.Fatal("overwritten")
	}
	b, e := seed(false)
	if e != nil || !bytes.Equal(b, k) {
		t.Fatal("persistence", e)
	}
	for path, mode := range map[string]os.FileMode{p: 0600, filepath.Dir(p): 0700} {
		fi, e := os.Stat(path)
		if e != nil || fi.Mode().Perm() != mode {
			t.Fatal("permissions", path)
		}
	}
	if e := os.Chmod(p, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := seed(false); e == nil {
		t.Fatal("accepted readable file")
	}
	if e := os.Chmod(p, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(p, p+".link"); e != nil {
		t.Fatal(e)
	}
	if _, e := readPlain(p + ".link"); e == nil {
		t.Fatal("followed symlink")
	}
}
