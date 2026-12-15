package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

const beginBrowser = "# >>> teleopen browser >>>"
const endBrowser = "# <<< teleopen browser <<<"

func shellCommand(install bool) *cobra.Command {
	name, description := "install", "Choose a role, pair devices, and optionally configure BROWSER"
	if !install {
		name, description = "uninstall", "Remove Teleopen's shell integration and keep the binary and pairing"
	}
	var shell string
	var dry, shellOnly bool
	c := &cobra.Command{Use: name, Short: description, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if shell == "" {
			shell = filepath.Base(os.Getenv("SHELL"))
		}
		if install && !dry && !shellOnly {
			return interactiveSetup(cmd, shell)
		}
		return configureShell(cmd, shell, install, dry)
	}}
	c.Flags().StringVar(&shell, "shell", "", "Target shell: bash, zsh, or fish (default: $SHELL)")
	c.Flags().BoolVar(&dry, "dry-run", false, "Preview the change without editing files")
	if install {
		c.Flags().BoolVar(&shellOnly, "shell-only", false, "Configure BROWSER without pairing or prompting")
		c.Long = "Run setup on the receiver first, then on the sender. Use --shell-only for scripted shell setup or --dry-run to preview the shell change."
	}
	return c
}

func configureShell(cmd *cobra.Command, shell string, install, dry bool) error {
	path, block, err := shellConfig(shell)
	if err != nil {
		return err
	}
	if target, e := filepath.EvalSymlinks(path); e == nil {
		path = target
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	before, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	after, err := editShell(string(before), block, install)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if after == string(before) {
		cmd.Printf("No changes needed in %s.\n", path)
		return nil
	}
	if dry {
		cmd.Printf("Would %s this block in %s:\n%s", cmd.Name(), path, block)
		return nil
	}
	if err = writeShell(path, before, after); err != nil {
		return err
	}
	cmd.Printf("Updated %s. Open a new shell to apply the change.\n", path)
	if install {
		if b := os.Getenv("BROWSER"); b != "" && filepath.Base(b) != "teleopen" {
			cmd.Println("BROWSER is already set. Teleopen will keep your existing setting.")
		}
	}
	return nil
}

func shellConfig(shell string) (string, string, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return "", "", e
	}
	var path string
	body := `if [ -z "${BROWSER:-}" ] && command -v teleopen >/dev/null 2>&1; then
    export BROWSER=teleopen
fi`
	switch shell {
	case "bash":
		path = filepath.Join(home, ".bashrc")
	case "zsh":
		dir := os.Getenv("ZDOTDIR")
		if dir == "" {
			dir = home
		}
		path = filepath.Join(dir, ".zshrc")
	case "fish":
		dir := os.Getenv("XDG_CONFIG_HOME")
		if dir == "" {
			dir = filepath.Join(home, ".config")
		}
		path = filepath.Join(dir, "fish", "config.fish")
		body = `if not set -q BROWSER[1]; or test -z "$BROWSER"
    if type -q teleopen
        set -gx BROWSER teleopen
    end
end`
	default:
		return "", "", errors.New("use --shell bash, --shell zsh, or --shell fish")
	}
	if !filepath.IsAbs(path) {
		return "", "", errors.New("expected an absolute shell configuration path")
	}
	return path, beginBrowser + "\n" + body + "\n" + endBrowser + "\n", nil
}

func editShell(input, block string, install bool) (string, error) {
	if strings.Contains(input, beginBrowser) || strings.Contains(input, endBrowser) {
		i := strings.Index(input, block)
		if i < 0 || (i > 0 && input[i-1] != '\n') || strings.Count(input, beginBrowser) != 1 || strings.Count(input, endBrowser) != 1 {
			return "", errors.New("modified or duplicate Teleopen block. Review it manually")
		}
		if install {
			return input, nil
		}
		return strings.Replace(input, block, "", 1), nil
	}
	if !install {
		return input, nil
	}
	if input != "" && !strings.HasSuffix(input, "\n") {
		input += "\n"
	}
	return input + block, nil
}

func writeShell(path string, before []byte, after string) error {
	dir := filepath.Dir(path)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	mode := os.FileMode(0600)
	if fi, e := os.Lstat(path); e == nil {
		if !fi.Mode().IsRegular() {
			return errors.New("expected a regular shell configuration file")
		}
		mode = fi.Mode().Perm()
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	f, e := os.CreateTemp(dir, ".teleopen-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.WriteString(after); e == nil {
		e = f.Chmod(mode)
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	current, e := os.ReadFile(path)
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if string(current) != string(before) {
		return errors.New("shell configuration changed. Retry the command")
	}
	return os.Rename(f.Name(), path)
}
