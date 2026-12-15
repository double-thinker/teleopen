package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"runtime/debug"

	"github.com/spf13/cobra"
)

var errKeychainAccess = errors.New("Keychain access required")

var version = "dev"

func buildVersion() string {
	if version == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			return info.Main.Version
		}
	}
	return version
}

func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:     "teleopen [URL]",
		Version: buildVersion(),
		Short:   "Send HTTP and HTTPS links to a paired device",
		Long: `Send an HTTP or HTTPS link to a paired device over Tailscale.
Set BROWSER=teleopen to send links from compatible command-line tools.

The receiver reads ~/.config/teleopen/devices.json for each request.
Set callback_mode to fixed_msg (default) or forward to choose how the
browser displays OAuth callback responses.`,
		Example: `  teleopen install            # Guided setup on each device
  teleopen pair laptop        # On the receiver
  teleopen connect HOST       # On the sender
  teleopen send 'https://example.org/'`,
		SilenceErrors: true, SilenceUsage: true,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			return send(args[0], false)
		},
	}
	sender := &cobra.Command{
		Use: "send URL", Short: "Send a link to the paired receiver",
		Long:    "Send an HTTP or HTTPS link to the paired receiver. The shorthand teleopen URL works with BROWSER.",
		Example: "  teleopen send 'https://example.org/'",
		Args:    cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error { return send(args[0], false) },
		ValidArgsFunction: cobra.NoFileCompletions,
	}
	var terminal, stdio bool
	receiver := &cobra.Command{
		Use: "receive", Short: "Start the receiver",
		Long: "Open Teleopen.app to receive links on this Mac. Keep the app running.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if runtime.GOOS == "darwin" && !stdio {
				return exec.Command("/usr/bin/open", "-a", "Teleopen").Run()
			}
			err := receive(terminal)
			if stdio && errors.Is(err, errKeychainAccess) {
				fmt.Fprintln(cmd.OutOrStdout(), "keychain-required")
			}
			return err
		},
	}
	if runtime.GOOS == "linux" {
		receiver.Long = `Receive links through desktop notifications or an interactive terminal.
Without a display, interactive sessions use terminal mode automatically.
Use show ID to print a link or ignore ID to dismiss it. URLs may contain secrets.`
		receiver.Flags().BoolVar(&terminal, "terminal", false, "Receive links in the terminal instead of using desktop notifications")
	} else {
		receiver.Flags().BoolVar(&stdio, "stdio", false, "Use the app notification pipe")
		_ = receiver.Flags().MarkHidden("stdio")
	}
	root.AddCommand(sender, receiver, shellCommand(true), shellCommand(false),
		&cobra.Command{
			Use: "pair NAME", Short: "Generate a one-time pairing code on the receiver",
			Long: "Wait up to two minutes for a sender to connect. Reusing a name replaces its authorized key.",
			Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error { return pair(receiverRole, args[0]) },
		},
		&cobra.Command{
			Use: "connect HOST", Short: "Pair with a receiver using its Tailscale name or IP address",
			Long: "Run teleopen pair NAME on the receiver first. Enter the pairing code when prompted on this device.",
			Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error { return pair(senderRole, args[0]) },
		},
		&cobra.Command{
			Use: "devices", Short: "Show the configured devices and public keys as JSON",
			Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
				cfg, e := load()
				if e != nil {
					return e
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(cfg)
			},
		},
		&cobra.Command{
			Use: "revoke NAME", Short: "Remove a sender from the receiver's allowlist",
			Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
				cfg, e := load()
				if e != nil {
					return e
				}
				for id, label := range cfg.AllowedSenders {
					if label == args[0] {
						delete(cfg.AllowedSenders, id)
						return cfg.save()
					}
				}
				return fmt.Errorf("no paired sender named %q", args[0])
			},
			ValidArgsFunction: func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
				var names []string
				if cfg, e := load(); e == nil {
					for _, name := range cfg.AllowedSenders {
						names = append(names, name)
					}
				}
				return names, cobra.ShellCompDirectiveNoFileComp
			},
		},
		&cobra.Command{
			Use: "worker", Hidden: true, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				b, e := io.ReadAll(io.LimitReader(cmd.InOrStdin(), limit+1))
				if e != nil {
					return e
				}
				return send(string(b), true)
			},
		})
	addPlatformCommands(root)
	return root
}
