package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

const limit = 32768

func valid(s string) bool {
	if len(s) > limit || !utf8.ValidString(s) || strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r) || unicode.In(r, unicode.Cf) || r == '\\'
	}) >= 0 {
		return false
	}
	u, e := url.Parse(s)
	return e == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}
func listenAddr(port string) (*net.TCPAddr, error) {
	out, e := exec.Command(tailscalePath, "ip", "-4").Output()
	if e != nil {
		return nil, e
	}
	ip := net.ParseIP(strings.TrimSpace(string(out))).To4()
	if ip == nil || ip[0] != 100 || ip[1]&192 != 64 {
		return nil, errors.New("no Tailscale IPv4 address found")
	}
	return net.ResolveTCPAddr("tcp4", net.JoinHostPort(ip.String(), port))
}
func certificate(k ed25519.PrivateKey) (tls.Certificate, error) {
	t := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature}
	der, e := x509.CreateCertificate(rand.Reader, t, t, pub(k), k)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}, e
}
func pinned(pin string) *tls.Config {
	// The PAKE-pinned Ed25519 public key replaces WebPKI hostname verification.
	return &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, VerifyConnection: func(s tls.ConnectionState) error {
		if len(s.PeerCertificates) != 1 {
			return denied
		}
		p, ok := s.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
		if !ok || enc(p) != pin {
			return denied
		}
		return nil
	}}
}

type request struct {
	Key, URL  string
	Signature []byte
}

func signedData(c *tls.Conn, raw string) ([]byte, error) {
	s := c.ConnectionState()
	binding, e := s.ExportKeyingMaterial("EXPORTER-teleopen-v1", nil, 32)
	return append(binding, raw...), e
}
func (r request) verify(c *tls.Conn, cfg Config) (string, error) {
	label := cfg.AllowedSenders[r.Key]
	k, e := base64.RawStdEncoding.DecodeString(r.Key)
	if e != nil || len(k) != 32 || label == "" || !valid(r.URL) {
		return "", denied
	}
	data, e := signedData(c, r.URL)
	if e != nil || !ed25519.Verify(k, data, r.Signature) {
		return "", denied
	}
	return label, nil
}

type notice struct {
	Sender, URL, ID string
	Warning         string
	Port            int
}

var pending sync.Map

func resolve(id, command string) {
	if v, ok := pending.Load(id); ok {
		select {
		case v.(chan string) <- command:
		default:
		}
	}
}

// A busy port disables forwarding for this link only. Never reuse another
// listener or register a pending action for a link without a callback.
func (n *notice) reserveCallback() (*callback, []net.Listener, error) {
	cb := redirect(n.URL)
	if cb == nil {
		return nil, nil, nil
	}
	ls, err := cb.listen()
	if errors.Is(err, syscall.EADDRINUSE) {
		n.Warning = fmt.Sprintf("Port %d busy · Callback not forwarded", cb.port)
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	n.Port = cb.port
	return cb, ls, nil
}

func receiveLink(c *tls.Conn, display func(notice) bool) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	var r request
	if json.NewDecoder(io.LimitReader(c, limit*6+1024)).Decode(&r) != nil {
		return
	}
	cfg, e := load()
	if e != nil {
		return
	}
	label, e := r.verify(c, cfg)
	if e != nil {
		return
	}
	n := notice{Sender: label, URL: r.URL, ID: rand.Text()}
	cb, ls, err := n.reserveCallback()
	if err != nil {
		return
	}
	var action chan string
	if cb != nil {
		defer closeAll(ls)
		action = make(chan string, 1)
		pending.Store(n.ID, action)
		defer pending.Delete(n.ID)
	}
	if !display(n) {
		return
	}
	if _, err := fmt.Fprintln(c, "ok"); err != nil || cb == nil {
		return
	}
	c.SetDeadline(time.Now().Add(16 * time.Minute))
	select {
	case a := <-action:
		if a != "go" {
			return
		}
	case <-time.After(10 * time.Minute):
		return
	}
	cb.bridge(ls, c, cfg.CallbackMode)
}
func receive(terminal bool) error {
	k, e := key(false)
	if e != nil {
		return e
	}
	cert, e := certificate(k)
	if e != nil {
		return e
	}
	addr, e := listenAddr("9473")
	if e != nil {
		return e
	}
	l, e := tls.Listen("tcp4", addr.String(), &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}})
	if e != nil {
		return e
	}
	defer l.Close()
	display, e := startReceiver(terminal)
	if e != nil {
		return e
	}
	slots := make(chan struct{}, 32)
	for {
		c, e := l.Accept()
		if e != nil {
			return e
		}
		select {
		case slots <- struct{}{}:
			go func() { defer func() { <-slots }(); receiveLink(c.(*tls.Conn), display) }()
		default:
			c.Close()
		}
	}
}
func send(raw string, worker bool) error {
	if !valid(raw) {
		return errors.New("invalid HTTP or HTTPS URL")
	}
	cb := redirect(raw)
	if cb == nil && worker {
		return denied
	}
	if cb != nil && !worker {
		path, e := os.Executable()
		if e != nil {
			return e
		}
		cmd := exec.Command(path, "worker")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Stdin = strings.NewReader(raw)
		cmd.Stderr = nil
		rd, wr, e := os.Pipe()
		if e != nil {
			return e
		}
		defer rd.Close()
		cmd.Stdout = wr
		e = cmd.Start()
		wr.Close()
		if e != nil {
			return e
		}
		rd.SetReadDeadline(time.Now().Add(16 * time.Second))
		a, _ := bufio.NewReader(rd).ReadString('\n')
		if a != "ok\n" {
			cmd.Process.Kill()
			cmd.Wait()
			return errors.New("callback unavailable. Check the local port, pairing, and connection")
		}
		return cmd.Process.Release()
	}
	cfg, e := load()
	if e != nil {
		return e
	}
	if cfg.ReceiverKey == "" {
		return errors.New("run teleopen connect HOST")
	}
	k, e := key(false)
	if e != nil {
		return fmt.Errorf("pair again with teleopen connect: %w", e)
	}
	c, e := tls.DialWithDialer(&net.Dialer{Timeout: 7 * time.Second}, "tcp", cfg.ReceiverAddress, pinned(cfg.ReceiverKey))
	if e != nil {
		return e
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(8 * time.Second))
	data, e := signedData(c, raw)
	if e != nil {
		return e
	}
	if e = json.NewEncoder(c).Encode(request{enc(pub(k)), raw, ed25519.Sign(k, data)}); e != nil {
		return e
	}
	rd := bufio.NewReader(c)
	line, e := rd.ReadString('\n')
	if e != nil || line != "ok\n" {
		return errors.New("link delivery failed")
	}
	if worker {
		fmt.Println("ok")
		c.SetDeadline(time.Now().Add(16 * time.Minute))
		return cb.forward(rd, c)
	}
	return nil
}
func main() {
	if e := newRootCommand().Execute(); e != nil {
		fmt.Fprintln(os.Stderr, "teleopen:", e)
		os.Exit(1)
	}
}
