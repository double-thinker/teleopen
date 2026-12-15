package main

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/term"
	"io"
	"net"
	"os"
	"path/filepath"
	sp "salsa.debian.org/vasudev/gospake2"
	"strings"
	"time"
)

type Config struct {
	CallbackMode    string            `json:"callback_mode,omitempty"`
	ReceiverAddress string            `json:"receiver_address,omitempty"`
	ReceiverKey     string            `json:"receiver_key,omitempty"`
	AllowedSenders  map[string]string `json:"allowed_devices,omitempty"`
}

func configPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "teleopen", "devices.json")
}
func load() (Config, error) {
	var c Config
	b, e := os.ReadFile(configPath())
	if errors.Is(e, os.ErrNotExist) {
		return c, nil
	}
	if e == nil {
		// Read pre-rename pairings without rewriting them on startup.
		var stored struct {
			Config
			LegacyAddress string `json:"target"`
			LegacyKey     string `json:"server_key"`
		}
		e = json.Unmarshal(b, &stored)
		c = stored.Config
		if c.ReceiverAddress == "" && c.ReceiverKey == "" {
			c.ReceiverAddress = stored.LegacyAddress
			c.ReceiverKey = stored.LegacyKey
		}
	}
	return c, e
}
func (c Config) save() error {
	p := configPath()
	d := filepath.Dir(p)
	if e := os.MkdirAll(d, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(d, "devices-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(c)
	cerr := f.Close()
	if e != nil {
		return e
	}
	if cerr != nil {
		return cerr
	}
	return os.Rename(f.Name(), p)
}
func enc(b []byte) string { return base64.RawStdEncoding.EncodeToString(b) }
func key(create bool) (ed25519.PrivateKey, error) {
	b, e := seed(create)
	if e != nil {
		return nil, fmt.Errorf("credential store: %w", e)
	}
	if len(b) != 32 {
		return nil, errors.New("local identity missing. Pair this device again")
	}
	return ed25519.NewKeyFromSeed(b), nil
}
func pub(k ed25519.PrivateKey) ed25519.PublicKey { return k.Public().(ed25519.PublicKey) }

var denied = errors.New("authentication failed")

type pairingRole uint8

const (
	senderRole pairingRole = iota
	receiverRole
)

func exchange(c net.Conn, role pairingRole, code string, local ed25519.PublicKey) (peer ed25519.PublicKey, err error) {
	defer func() {
		if recover() != nil {
			peer = nil
			err = denied
		}
	}()
	c.SetDeadline(time.Now().Add(12 * time.Second))
	pw := sp.NewPassword(code)
	a, b := sp.NewIdentityA("teleopen-v1/sender"), sp.NewIdentityB("teleopen-v1/receiver")
	makePAKE := sp.SPAKE2A
	side := byte('B')
	if role == receiverRole {
		makePAKE = sp.SPAKE2B
		side = 'A'
	}
	p := makePAKE(pw, a, b)
	msg := p.Start()
	if _, err = c.Write(append(msg, local...)); err != nil {
		return nil, err
	}
	in := make([]byte, len(msg)+32)
	if _, err = io.ReadFull(c, in); err != nil || in[0] != side {
		return nil, denied
	}
	secret, e := p.Finish(in[:len(msg)])
	if e != nil {
		return nil, denied
	}
	peer = in[len(msg):]
	senderKey, receiverKey := local, peer
	if role == receiverRole {
		senderKey, receiverKey = peer, local
	}
	proof := func(sideID byte) []byte {
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte("teleopen-pair-v1"))
		mac.Write([]byte{sideID})
		mac.Write(senderKey)
		mac.Write(receiverKey)
		return mac.Sum(nil)
	}
	send := func() error { _, e := c.Write(proof(msg[0])); return e }
	verify := func() error {
		var v [32]byte
		if _, e := io.ReadFull(c, v[:]); e != nil || !hmac.Equal(v[:], proof(side)) {
			return denied
		}
		return nil
	}
	if role == receiverRole {
		err = verify()
		if err == nil {
			err = send()
		}
	} else {
		err = send()
		if err == nil {
			err = verify()
		}
	}
	if err != nil {
		return nil, err
	}
	return peer, nil
}
func pair(role pairingRole, arg string) error {
	return pairWithNotice(role, arg, func(_, code string) { fmt.Println(code) })
}

func pairWithNotice(role pairingRole, arg string, ready func(host, code string)) error {
	cfg, e := load()
	if e != nil {
		return e
	}
	k, e := key(true)
	if e != nil {
		return e
	}
	var c net.Conn
	var code string
	if role == receiverRole {
		addr, e := listenAddr("9474")
		if e != nil {
			return e
		}
		l, e := net.ListenTCP("tcp4", addr)
		if e != nil {
			return e
		}
		defer l.Close()
		l.SetDeadline(time.Now().Add(2 * time.Minute))
		code = rand.Text()
		ready(addr.IP.String(), code)
		c, e = l.Accept()
		if errors.Is(e, os.ErrDeadlineExceeded) {
			return errors.New("pairing timed out. Start again on the receiver")
		}
	} else {
		fmt.Fprint(os.Stderr, "Pairing code: ")
		var buf []byte
		if term.IsTerminal(0) {
			buf, e = term.ReadPassword(0)
		} else {
			buf, e = io.ReadAll(io.LimitReader(os.Stdin, 128))
		}
		fmt.Fprintln(os.Stderr)
		if e != nil {
			return e
		}
		code = strings.TrimSpace(string(buf))
		if len(code) < 20 {
			return denied
		}
		c, e = net.DialTimeout("tcp", net.JoinHostPort(arg, "9474"), 8*time.Second)
	}
	if e != nil {
		return e
	}
	defer c.Close()
	peer, e := exchange(c, role, code, pub(k))
	if e != nil {
		return e
	}
	if role == receiverRole {
		if cfg.AllowedSenders == nil {
			cfg.AllowedSenders = map[string]string{}
		}
		for id, label := range cfg.AllowedSenders {
			if label == arg {
				delete(cfg.AllowedSenders, id)
			}
		}
		cfg.AllowedSenders[enc(peer)] = arg
		if e = cfg.save(); e != nil {
			return e
		}
		_, e = c.Write([]byte{1})
		return e
	}
	var ok [1]byte
	if _, e = io.ReadFull(c, ok[:]); e != nil || ok[0] != 1 {
		return denied
	}
	cfg.ReceiverKey = enc(peer)
	cfg.ReceiverAddress = net.JoinHostPort(arg, "9473")
	return cfg.save()
}
