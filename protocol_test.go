package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"
)

func newKey() ed25519.PrivateKey { _, k, _ := ed25519.GenerateKey(rand.Reader); return k }
func TestPairing(t *testing.T) {
	for _, wrong := range []bool{false, true} {
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		defer l.Close()
		a, b := newKey(), newKey()
		code := rand.Text()
		result := make(chan bool, 1)
		go func() {
			c, e := l.Accept()
			if e != nil {
				result <- false
				return
			}
			defer c.Close()
			pk, e := exchange(c, receiverRole, code, pub(a))
			result <- e == nil && bytes.Equal(pk, pub(b))
		}()
		c, e := net.Dial("tcp", l.Addr().String())
		if e != nil {
			t.Fatal(e)
		}
		pw := code
		if wrong {
			pw = rand.Text()
		}
		pk, e := exchange(c, senderRole, pw, pub(b))
		c.Close()
		if (<-result) == wrong || (e == nil && bytes.Equal(pk, pub(a))) == wrong {
			t.Fatal("incorrect pairing outcome")
		}
	}
}
func TestSignedRequest(t *testing.T) {
	receiver, sender := newKey(), newKey()
	cert, e := certificate(receiver)
	if e != nil {
		t.Fatal(e)
	}
	session := func(pin string) (*tls.Conn, *tls.Conn, error) {
		a, b := net.Pipe()
		t.Cleanup(func() { a.Close(); b.Close() })
		a.SetDeadline(time.Now().Add(3 * time.Second))
		b.SetDeadline(time.Now().Add(3 * time.Second))
		x := tls.Client(a, pinned(pin))
		y := tls.Server(b, &tls.Config{Certificates: []tls.Certificate{cert}})
		ch := make(chan error, 1)
		go func() { ch <- y.Handshake() }()
		if e := x.Handshake(); e != nil {
			return x, y, e
		}
		return x, y, <-ch
	}
	if _, _, e := session(enc(pub(sender))); e == nil {
		t.Fatal("wrong pin")
	}
	x, y, e := session(enc(pub(receiver)))
	if e != nil {
		t.Fatal(e)
	}
	r := request{Key: enc(pub(sender)), URL: "https://example.org/"}
	data, e := signedData(x, r.URL)
	if e != nil {
		t.Fatal(e)
	}
	r.Signature = ed25519.Sign(sender, data)
	cfg := Config{AllowedSenders: map[string]string{r.Key: "test"}}
	if _, e = r.verify(y, cfg); e != nil {
		t.Fatal(e)
	}
	if _, e = r.verify(y, Config{}); e == nil {
		t.Fatal("unknown device")
	}
	_, z, e := session(enc(pub(receiver)))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = r.verify(z, cfg); e == nil {
		t.Fatal("replay")
	}
	r.URL += "altered"
	if _, e = r.verify(y, cfg); e == nil {
		t.Fatal("altered url")
	}
}
func TestCallback(t *testing.T) {
	for dest, valid := range map[string]bool{"http://localhost:1455/cb": true, "http://[::1]:1455/cb": true, "http://127.0.0.1:1455/cb": true, "http://localhost.evil:1455/cb": false, "http://localhost:22/cb": false, "http://user@localhost:1455/cb": false, "https://example.org/cb": false} {
		b := redirect("https://example.org/?state=a&redirect_uri=" + url.QueryEscape(dest))
		if (b != nil) != valid {
			t.Fatal(dest)
		}
		if b == nil {
			continue
		}
		for uri, want := range map[string]bool{"/cb?code=x&state=a": true, "/cb?error=denied&state=a": true, "/other/path?state=a": true, "/?state=a&extra=1": true, "/cb?state=b&code=x": false, "/cb?code=x": false, "/cb?code=x&state=a&state=b": false, "//evil/cb?code=x&state=a": false, "http://evil/cb?state=a": false, "cb?state=a": false} {
			if b.matches(uri) != want {
				t.Fatal(uri)
			}
		}
	}
}

func TestCallbackWithoutState(t *testing.T) {
	// Kiro IDE: redirect_uri has no path, and the callback has no code or error.
	b := redirect("https://example.org/authorize?redirect_uri=" + url.QueryEscape("http://localhost:3128"))
	if b == nil {
		t.Fatal("redirect_uri without path")
	}
	for uri, want := range map[string]bool{
		"/signin/callback?login_option=builderid&issuer_url=https%3A%2F%2Fview.awsapps.com%2Fstart&state=xyz": true,
		"/": true, "/anything": true, "/cb?code=x&error=y": true,
		"//evil/": false, "http://localhost:3128/": false, strings.Repeat("/a", limit): false,
	} {
		if b.matches(uri) != want {
			t.Fatal(uri)
		}
	}
	for host, want := range map[string]bool{"localhost:3128": true, "LOCALHOST:3128": true, "localhost:3129": false, "127.0.0.1:3128": false, "localhost": false, "localhost.evil:3128": false} {
		if b.hostMatches(host) != want {
			t.Fatal(host)
		}
	}
	v6 := redirect("https://example.org/?redirect_uri=" + url.QueryEscape("http://[::1]:1455/cb"))
	if !v6.hostMatches("[::1]:1455") || v6.hostMatches("[::1]:1456") || v6.hostMatches("127.0.0.1:1455") {
		t.Fatal("ipv6 host")
	}
}

func TestBusyCallbackPort(t *testing.T) {
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	_, port, err := net.SplitHostPort(busy.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"127.0.0.1", "localhost"} {
		raw := "https://example.org/login?redirect_uri=" + url.QueryEscape("http://"+host+":"+port+"/cb") + "&state=private"
		n := notice{URL: raw}
		cb, ls, err := n.reserveCallback()
		closeAll(ls)
		if err != nil || cb != nil || len(ls) != 0 || n.Port != 0 || n.URL != raw || n.Warning != "Port "+port+" busy · Callback not forwarded" {
			t.Fatalf("unexpected busy-port result for %s: %+v, %v", host, n, err)
		}
	}
	if err := busy.Close(); err != nil {
		t.Fatal(err)
	}
	n := notice{URL: "https://example.org/login?redirect_uri=" + url.QueryEscape("http://"+busy.Addr().String()+"/cb")}
	cb, ls, err := n.reserveCallback()
	defer closeAll(ls)
	if err != nil || cb == nil || len(ls) != 1 || n.Port != cb.port || n.Warning != "" {
		t.Fatalf("callback did not recover: %+v, %v", n, err)
	}
}
