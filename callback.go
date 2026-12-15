package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type callback struct {
	u     *url.URL
	port  int
	state string
}

func redirect(raw string) *callback {
	u, e := url.Parse(raw)
	if e != nil {
		return nil
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil || len(q["redirect_uri"]) != 1 || len(q["state"]) > 1 {
		return nil
	}
	dest, e := url.Parse(q.Get("redirect_uri"))
	if e != nil || dest.Scheme != "http" || dest.User != nil || dest.Fragment != "" {
		return nil
	}
	switch dest.Hostname() {
	case "localhost", "127.0.0.1", "::1":
	default:
		return nil
	}
	port, e := strconv.Atoi(dest.Port())
	if e != nil || port < 1024 || port > 65535 {
		return nil
	}
	return &callback{dest, port, q.Get("state")}
}
func closeAll(ls []net.Listener) {
	for _, l := range ls {
		l.Close()
	}
}
func (b *callback) listen() ([]net.Listener, error) {
	hosts := []string{b.u.Hostname()}
	if hosts[0] == "localhost" {
		hosts = []string{"127.0.0.1", "::1"}
	}
	var ls []net.Listener
	for _, h := range hosts {
		l, e := net.Listen("tcp", net.JoinHostPort(h, b.u.Port()))
		if e != nil {
			closeAll(ls)
			return nil, e
		}
		ls = append(ls, l)
	}
	return ls, nil
}

// hostMatches accepts only the exact hostname and port of redirect_uri.
func (b *callback) hostMatches(host string) bool {
	h, p, e := net.SplitHostPort(host)
	return e == nil && strings.EqualFold(h, b.u.Hostname()) && p == b.u.Port()
}

// matches accepts any path and query on the callback origin. If the original
// link had a state, the callback must repeat it exactly once.
func (b *callback) matches(uri string) bool {
	if len(uri) > limit || !strings.HasPrefix(uri, "/") || strings.HasPrefix(uri, "//") {
		return false
	}
	u, e := url.ParseRequestURI(uri)
	if e != nil || u.IsAbs() || u.Host != "" {
		return false
	}
	if b.state == "" {
		return true
	}
	q, e := url.ParseQuery(u.RawQuery)
	return e == nil && len(q["state"]) == 1 && q.Get("state") == b.state
}

const forwardMode = "forward"

type pageRequest struct{ URI string }

func requestCallback(c io.ReadWriter, uri, mode string, w http.ResponseWriter) {
	// Preserve the original string/boolean protocol unless explicitly opted in.
	if mode != forwardMode {
		var ok bool
		if json.NewEncoder(c).Encode(uri) != nil || json.NewDecoder(io.LimitReader(c, 64)).Decode(&ok) != nil || !ok {
			http.Error(w, "The CLI did not confirm the callback.", http.StatusBadGateway)
			return
		}
		fmt.Fprintln(w, "Callback delivered. You can close this tab and check your terminal.")
		return
	}
	var reply callbackResponse
	if json.NewEncoder(c).Encode(pageRequest{uri}) != nil || json.NewDecoder(io.LimitReader(c, 2*maxPage)).Decode(&reply) != nil || !reply.valid() {
		http.Error(w, "Could not retrieve the CLI response.", http.StatusBadGateway)
		return
	}
	reply.writeTo(w)
}

func (b *callback) bridge(ls []net.Listener, c net.Conn, mode string) {
	done := make(chan struct{})
	var used atomic.Bool
	srv := &http.Server{ReadTimeout: 8 * time.Second, WriteTimeout: 22 * time.Second, MaxHeaderBytes: limit, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != "GET" || !b.hostMatches(r.Host) || !b.matches(r.RequestURI) || !used.CompareAndSwap(false, true) {
			http.Error(w, "Callback rejected", 400)
			return
		}
		defer close(done)
		c.SetDeadline(time.Now().Add(18 * time.Second))
		requestCallback(c, r.RequestURI, mode, w)
	})}
	srv.SetKeepAlivesEnabled(false)
	for _, l := range ls {
		go srv.Serve(l)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Minute):
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
}
func (b *callback) forward(rd io.Reader, wr io.Writer) error {
	var msg json.RawMessage
	// The receiver can acknowledge delivery and close without a callback.
	if err := json.NewDecoder(io.LimitReader(rd, limit*6+64)).Decode(&msg); err == io.EOF {
		return nil
	} else if err != nil {
		return denied
	}
	var uri string
	page := len(msg) > 0 && msg[0] == '{'
	if page {
		var r pageRequest
		if json.Unmarshal(msg, &r) != nil {
			return denied
		}
		uri = r.URI
	} else if json.Unmarshal(msg, &uri) != nil {
		return denied
	}
	if !b.matches(uri) {
		return denied
	}
	req, e := http.NewRequest("GET", "http://"+b.u.Host+uri, nil)
	if e != nil {
		return denied
	}
	host := b.u.Hostname()
	tr := &http.Transport{MaxResponseHeaderBytes: 64 << 10, DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		ips := []string{host}
		if host == "localhost" {
			ips = []string{"127.0.0.1", "::1"}
		}
		for _, ip := range ips {
			if c, e := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(ip, b.u.Port())); e == nil {
				return c, nil
			}
		}
		return nil, errors.New("no callback listener")
	}}
	// Resolve local success pages before closing the single-use listener.
	// The transport always dials the original loopback port.
	client := http.Client{Transport: tr, Timeout: 15 * time.Second, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if !page {
			return http.ErrUseLastResponse
		}
		if len(via) > 5 || next.URL.User != nil {
			return denied
		}
		if next.URL.Scheme == "https" {
			return http.ErrUseLastResponse
		}
		if next.URL.Scheme != "http" || next.URL.Port() != b.u.Port() {
			return denied
		}
		switch next.URL.Hostname() {
		case "localhost", "127.0.0.1", "::1":
		default:
			return denied
		}
		next.Header.Del("Referer")
		next.URL.Host = b.u.Host
		next.Host = b.u.Host
		return nil
	}}
	res, e := client.Do(req)
	if e != nil {
		return denied
	}
	defer res.Body.Close()
	if !page {
		return json.NewEncoder(wr).Encode(res.StatusCode >= 200 && res.StatusCode < 400)
	}
	body, e := io.ReadAll(io.LimitReader(res.Body, maxPage+1))
	if e != nil {
		return denied
	}
	reply := callbackResponse{Status: res.StatusCode, ContentType: res.Header.Get("Content-Type"), Body: body}
	if isRedirect(res.StatusCode) {
		reply.Location = res.Header.Get("Location")
	}
	if !reply.valid() {
		return denied
	}
	return json.NewEncoder(wr).Encode(reply)
}

const maxPage = 2 << 20

type callbackResponse struct {
	Status                int
	ContentType, Location string
	Body                  []byte
}

func isRedirect(status int) bool {
	switch status {
	case 301, 302, 303, 307, 308:
		return true
	}
	return false
}

func (r callbackResponse) valid() bool {
	if r.Status < 200 || r.Status > 599 || len(r.Body) > maxPage || len(r.ContentType) > 1024 || len(r.Location) > limit {
		return false
	}
	if r.Location != "" {
		u, e := url.Parse(r.Location)
		if !isRedirect(r.Status) || e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(r.Location, "\\\r\n") {
			return false
		}
	}
	return true
}

func (r callbackResponse) writeTo(w http.ResponseWriter) {
	h := w.Header()
	// Never propagate cookies or give the remote page access to the Mac's localhost origin.
	h.Set("Content-Security-Policy", "sandbox allow-scripts; base-uri 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Location != "" {
		h.Set("Location", r.Location)
	}
	if _, _, e := mime.ParseMediaType(r.ContentType); e == nil && !strings.ContainsAny(r.ContentType, "\r\n") {
		h.Set("Content-Type", r.ContentType)
	} else if len(r.Body) > 0 {
		h.Set("Content-Type", http.DetectContentType(r.Body))
	}
	w.WriteHeader(r.Status)
	if len(r.Body) > 0 {
		_, _ = w.Write(r.Body)
	}
}
