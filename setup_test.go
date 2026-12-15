package main

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetup(t *testing.T) {
	cases := []struct {
		name, input, call, output string
		existing, fail, writes    bool
	}{
		{"receiver", "1\nwork\n", "receive work", "Receiver address: 100.64.0.1", false, false, false},
		{"sender", "2\nhttps://invalid/\nlaptop\ny\n", "send laptop", "Updated", false, false, true},
		{"skip shell", "sender\nlaptop\nn\n", "send laptop", "Set BROWSER", false, false, false},
		{"keep receiver", "2\n\ny\n", "", "Keep the current receiver", true, false, true},
		{"replace receiver", "2\nn\nother\nn\n", "send other", "Paired with other", true, false, false},
		{"keep key", "receiver\nwork\n\n", "", "Replace the authorized key", true, false, false},
		{"pairing failure", "2\nlaptop\ny\n", "send laptop", "", false, true, false},
		{"quit", "wrong\nq\n", "", "Choose 1", false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Setenv("ZDOTDIR", dir)
			t.Setenv("BROWSER", "")
			if tc.existing {
				cfg := Config{ReceiverAddress: "laptop:9473", ReceiverKey: "public", AllowedSenders: map[string]string{"key": "work"}}
				if err := cfg.save(); err != nil {
					t.Fatal(err)
				}
			}
			var output bytes.Buffer
			cmd := shellCommand(true)
			cmd.SetOut(&output)
			cmd.SetErr(&output)
			call := ""
			w := setup{cmd, bufio.NewReader(strings.NewReader(tc.input)), func(role pairingRole, arg string, ready func(string, string)) error {
				call = "send " + arg
				if role == receiverRole {
					call = "receive " + arg
					ready("100.64.0.1", "fake-code")
				}
				if tc.fail {
					return denied
				}
				return nil
			}}
			err := w.run("zsh")
			if (tc.fail && !errors.Is(err, denied)) || (!tc.fail && err != nil) || call != tc.call || !strings.Contains(output.String(), tc.output) {
				t.Fatalf("call=%q error=%v output=%q", call, err, output.String())
			}
			_, err = os.Stat(filepath.Join(dir, ".zshrc"))
			if (err == nil) != tc.writes {
				t.Fatal("unexpected shell change")
			}
		})
	}
}
