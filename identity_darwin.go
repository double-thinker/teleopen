package main

/*
#cgo LDFLAGS: -framework Security
#include <Security/Security.h>
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
static OSStatus noninteractive(void) {
    return SecKeychainSetUserInteractionAllowed(false);
}
*/
import "C"

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"

	kc "github.com/keybase/go-keychain"
	"github.com/spf13/cobra"
)

const service = "local.teleopen.receiver"
const account = "ed25519-v1"
const keyLabel = "Teleopen Receiver"

func addPlatformCommands(root *cobra.Command) {
	root.AddCommand(&cobra.Command{
		Use: "authorize", Short: "Restore Keychain access after updating Teleopen",
		Long: "Request access to the existing Teleopen identity. Choose Always Allow to let the receiver run in the background. This command never creates or replaces a key.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Only this explicit command may display a Keychain prompt.
			b, err := kc.GetGenericPassword(service, account, keyLabel, "")
			if err != nil {
				return err
			}
			if len(b) != ed25519.SeedSize {
				return errors.New("no usable Teleopen identity found. Run teleopen install to pair")
			}
			clear(b)
			if _, err := key(false); err != nil {
				return err
			}
			cmd.Println("Keychain access restored. Existing pairings are unchanged.")
			return nil
		},
	})
}

func seed(create bool) ([]byte, error) {
	if C.noninteractive() != 0 {
		return nil, errors.New("could not disable Keychain prompts")
	}
	b, e := kc.GetGenericPassword(service, account, keyLabel, "")
	if errors.Is(e, kc.ErrorInteractionNotAllowed) || errors.Is(e, kc.ErrorAuthFailed) {
		return nil, fmt.Errorf("%w: unlock your keychain, then run teleopen authorize and choose Always Allow", errKeychainAccess)
	}
	if e != nil || len(b) > 0 || !create {
		return b, e
	}
	b = make([]byte, ed25519.SeedSize)
	rand.Read(b)
	item := kc.NewGenericPassword(service, account, keyLabel, b, "")
	item.SetSynchronizable(kc.SynchronizableNo)
	item.SetAccessible(kc.AccessibleWhenUnlockedThisDeviceOnly)
	return b, kc.AddItem(item)
}
