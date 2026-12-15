package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShellSetup(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Setenv("SHELL", "/bin/"+shell)
			t.Setenv("ZDOTDIR", dir)
			t.Setenv("XDG_CONFIG_HOME", dir)
			path, block, e := shellConfig(shell)
			if e != nil {
				t.Fatal(e)
			}
			if out, e := executeCLI("install", "--dry-run"); e != nil || !strings.Contains(out, path) {
				t.Fatal(out, e)
			}
			if _, e = os.Stat(path); !os.IsNotExist(e) {
				t.Fatal("dry run wrote a file")
			}
			if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
				t.Fatal(e)
			}
			const orig = "# existing settings\n"
			if e = os.WriteFile(path, []byte(orig), 0640); e != nil {
				t.Fatal(e)
			}
			for _, cmd := range []string{"install", "install", "uninstall", "uninstall"} {
				args := []string{cmd}
				if cmd == "install" {
					args = append(args, "--shell-only")
				}
				if _, e := executeCLI(args...); e != nil {
					t.Fatal(e)
				}
				want := orig
				if cmd == "install" {
					want += block
				}
				got, e := os.ReadFile(path)
				if e != nil || string(got) != want {
					t.Fatal(cmd, e)
				}
				if fi, e := os.Stat(path); e != nil || fi.Mode().Perm() != 0640 {
					t.Fatal("permissions")
				}
			}
			for _, bad := range []string{beginBrowser + "\n", block + block, strings.Replace(block, "teleopen\n", "custom\n", 1)} {
				if _, e := editShell(bad, block, false); e == nil {
					t.Fatal("modified block accepted")
				}
			}
		})
	}
}
