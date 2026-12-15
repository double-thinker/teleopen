package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLegacyPairing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := configPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	const original = `{"target":"mac.example","server_key":"key","allowed_devices":{"linux":"sender-key"},"callback_mode":"fixed_msg"}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	want := Config{ReceiverAddress: "mac.example", ReceiverKey: "key", AllowedSenders: map[string]string{"linux": "sender-key"}, CallbackMode: "fixed_msg"}
	cfg, err := load()
	if err != nil || !reflect.DeepEqual(cfg, want) {
		t.Fatalf("load: %+v, %v", cfg, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Fatalf("load changed the pairing: %s, %v", data, err)
	}
	if err := cfg.save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"receiver_address"`) || !strings.Contains(string(data), `"receiver_key"`) {
		t.Fatalf("save: %s, %v", data, err)
	}
	cfg, err = load()
	if err != nil || !reflect.DeepEqual(cfg, want) {
		t.Fatalf("reload: %+v, %v", cfg, err)
	}
}
