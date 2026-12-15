package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"unicode"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type setup struct {
	cmd  *cobra.Command
	in   *bufio.Reader
	pair func(pairingRole, string, func(string, string)) error
}

func interactiveSetup(cmd *cobra.Command, shell string) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("guided setup requires a terminal. Use install --shell-only for shell setup or pair and connect for scripted pairing")
	}
	w := setup{cmd, bufio.NewReader(cmd.InOrStdin()), pairWithNotice}
	return w.run(shell)
}

func (w setup) ask(prompt string) (string, error) {
	w.cmd.Print(prompt)
	line, err := w.in.ReadString('\n')
	if err == io.EOF {
		return "", errors.New("setup cancelled")
	}
	return strings.TrimSpace(line), err
}

func (w setup) confirm(prompt string, def bool) (bool, error) {
	suffix := " [y/N] "
	if def {
		suffix = " [Y/n] "
	}
	for {
		reply, err := w.ask(prompt + suffix)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(reply) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		w.cmd.Println("Enter yes or no.")
	}
}

func (w setup) run(shell string) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	w.cmd.Println("Teleopen setup\n\n  1. Receiver  Open links on this device. Start here.\n  2. Sender    Send links from this device's CLI tools.")
	for {
		role, err := w.ask("\nChoose a role [1/2] or q to quit: ")
		if err != nil {
			return err
		}
		switch strings.ToLower(role) {
		case "1", "receiver", "receive":
			return w.receiver(cfg)
		case "2", "sender", "send":
			return w.sender(cfg, shell)
		case "q", "quit":
			return nil
		default:
			w.cmd.Println("Choose 1 for receiver or 2 for sender.")
		}
	}
}

func (w setup) receiver(cfg Config) error {
	var label string
	for {
		name, err := w.ask("Name for the sending device (e.g. workstation): ")
		if err != nil {
			return err
		}
		if name == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.HasPrefix(name, "-") {
			w.cmd.Println("Enter a device name.")
			continue
		}
		label = name
		break
	}
	for _, existing := range cfg.AllowedSenders {
		if existing == label {
			ok, err := w.confirm(fmt.Sprintf("Replace the authorized key for %q?", label), false)
			if err != nil || !ok {
				return err
			}
			break
		}
	}
	err := w.pair(receiverRole, label, func(host, code string) {
		w.cmd.Printf("\nOn the other device, run teleopen install and choose Sender.\nReceiver address: %s\nPairing code: %s\nWaiting for the sender. The code expires in two minutes.\n", host, code)
	})
	if err != nil {
		return err
	}
	w.cmd.Printf("Paired with %q.\n", label)
	if runtime.GOOS == "darwin" {
		w.cmd.Println("Run teleopen receive to open Teleopen.app and keep it running.")
	} else {
		w.cmd.Println("Run teleopen receive for desktop notifications or teleopen receive --terminal for terminal mode.")
	}
	return nil
}

func (w setup) sender(cfg Config, shell string) error {
	keep := false
	if cfg.ReceiverAddress != "" && cfg.ReceiverKey != "" {
		var err error
		keep, err = w.confirm(fmt.Sprintf("Keep the current receiver %q?", cfg.ReceiverAddress), true)
		if err != nil {
			return err
		}
	}
	if !keep {
		w.cmd.Println("Run teleopen install on the other device and choose Receiver.")
		for {
			host, err := w.ask("Receiver's Tailscale hostname or IP: ")
			if err != nil {
				return err
			}
			if host == "" || strings.ContainsAny(host, "/?#@[]") || strings.IndexFunc(host, unicode.IsSpace) >= 0 || strings.IndexFunc(host, unicode.IsControl) >= 0 || (strings.Contains(host, ":") && net.ParseIP(host) == nil) {
				w.cmd.Println("Enter a hostname or IP without a scheme or port.")
				continue
			}
			if err = w.pair(senderRole, host, nil); err != nil {
				return err
			}
			w.cmd.Printf("Paired with %s.\n", host)
			break
		}
	}
	w.cmd.Println("Once the receiver is running, try teleopen send 'https://example.org/'.")
	path, _, err := shellConfig(shell)
	if err != nil {
		w.cmd.Println("For automatic link forwarding, set BROWSER=teleopen in your shell configuration.")
		return nil
	}
	ok, err := w.confirm(fmt.Sprintf("Set BROWSER in %s when it is unset?", path), os.Getenv("BROWSER") == "")
	if err != nil || !ok {
		return err
	}
	return configureShell(w.cmd, shell, true, false)
}
