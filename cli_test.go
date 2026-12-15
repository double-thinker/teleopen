package main

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
)

func executeCLI(args ...string) (string, error) {
	var buf bytes.Buffer
	c := newRootCommand()
	c.SetArgs(append([]string{}, args...))
	c.SetOut(&buf)
	c.SetErr(&buf)
	e := c.Execute()
	return buf.String(), e
}
func TestHelp(t *testing.T) {
	for _, args := range [][]string{nil, {"-h"}, {"--help"}, {"help"}, {"connect", "--help"}, {"pair", "-h"}, {"receive", "--help"}, {"send", "--help"}, {"help", "devices"}, {"revoke", "--help"}} {
		out, e := executeCLI(args...)
		if e != nil || !strings.Contains(out, "Usage:") || strings.Contains(out, "worker") {
			t.Fatalf("%v: %v %s", args, e, out)
		}
	}
	out, _ := executeCLI("receive", "--help")
	if strings.Contains(out, "--terminal") != (runtime.GOOS == "linux") {
		t.Fatal(out)
	}
}

func TestCommandNames(t *testing.T) {
	root := newRootCommand()
	for _, name := range []string{"send", "receive"} {
		cmd, _, err := root.Find([]string{name})
		if err != nil || cmd.Name() != name || len(cmd.Aliases) != 0 {
			t.Fatalf("expected %s without aliases, got %v, %v", name, cmd, err)
		}
	}
}

func TestInvalidArgs(t *testing.T) {
	for _, args := range [][]string{{"send"}, {"send", "extra", "args"}, {"send", "file:///tmp/x"}, {"pair"}, {"revoke"}, {"connect"}, {"devices", "extra"}, {"receive", "--invalid"}, {"file:///tmp/x"}, {"https://example.org", "extra"}} {
		if _, e := executeCLI(args...); e == nil {
			t.Fatal(args)
		}
	}
}
func TestCompletion(t *testing.T) {
	out, e := executeCLI("completion", "zsh")
	if e != nil || !strings.Contains(out, "#compdef teleopen") {
		t.Fatal(e)
	}
}

func TestAuthorizeCommand(t *testing.T) {
	root := newRootCommand()
	cmd, _, err := root.Find([]string{"authorize"})
	found := err == nil && cmd.Name() == "authorize"
	if found != (runtime.GOOS == "darwin") {
		t.Fatalf("unexpected authorize command availability on %s", runtime.GOOS)
	}
	if found {
		if _, err := executeCLI("authorize", "extra"); err == nil {
			t.Fatal("authorize must reject arguments")
		}
	}
}
