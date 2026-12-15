package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/99designs/keyring"
	"github.com/adrg/xdg"
	"github.com/spf13/cobra"
)

const identityName = "teleopen-ed25519-v1"

func seed(create bool) ([]byte, error) {
	return linuxSeed(create, func() ([]byte, error) {
		b := make([]byte, ed25519.SeedSize)
		_, err := rand.Read(b)
		return b, err
	})
}

func linuxSeed(create bool, generate func() ([]byte, error)) ([]byte, error) {
	if !filepath.IsAbs(xdg.DataHome) {
		return nil, errors.New("XDG data directory unavailable")
	}
	path := filepath.Join(xdg.DataHome, "teleopen", "identity.key")
	// Keep existing installations on the same identity across shell sessions.
	if b, e := readPlain(path); !errors.Is(e, os.ErrNotExist) {
		return b, e
	}
	ring, err := keyring.Open(keyring.Config{
		ServiceName: "teleopen", KWalletAppID: "teleopen", KWalletFolder: "teleopen",
		AllowedBackends: []keyring.BackendType{keyring.SecretServiceBackend, keyring.KWalletBackend, keyring.PassBackend},
	})
	if errors.Is(err, keyring.ErrNoAvailImpl) {
		if !create {
			return nil, errors.New("no Teleopen identity found. Run teleopen connect HOST")
		}
		b, e := generate()
		if e != nil {
			return nil, e
		}
		if e = savePlain(path, b); e != nil {
			return nil, e
		}
		fmt.Fprintln(os.Stderr, "WARNING: Teleopen saved the private key without encryption at", path)
		fmt.Fprintln(os.Stderr, "Alternatives: Secret Service, KWallet, and pass.")
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	item, err := ring.Get(identityName)
	if err == nil {
		return item.Data, nil
	}
	if !create || !errors.Is(err, keyring.ErrKeyNotFound) {
		return nil, err
	}
	b, err := generate()
	if err != nil {
		return nil, err
	}
	err = ring.Set(keyring.Item{Key: identityName, Label: "Teleopen", Data: b})
	return b, err
}

func readPlain(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return nil, errors.New("identity.key must be a private file owned by the current user (0600)")
	}
	data, err := io.ReadAll(io.LimitReader(f, 128))
	if err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(string(data))
	if err != nil || len(b) != ed25519.SeedSize {
		return nil, errors.New("invalid identity.key")
	}
	return b, nil
}

func savePlain(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return errors.New("the Teleopen directory must be private (0700)")
	}
	f, err := os.CreateTemp(dir, ".identity-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = fmt.Fprintln(f, base64.StdEncoding.EncodeToString(b))
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Link(f.Name(), path)
}

func addPlatformCommands(*cobra.Command) {}
