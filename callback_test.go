package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCallbackResponse(t *testing.T) {
	for _, tc := range []struct {
		name, dest string
		status     int
	}{
		{"html", "", 200}, {"error", "", 403}, {"local", "/success", 200}, {"external", "https://example.org/return", 302}, {"blocked", "http://127.0.0.1:22/", 0}, {"scheme", "javascript:alert(1)", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Referer") != "" {
					t.Error("unexpected referrer")
				}
				if r.URL.Path == "/cb" && tc.dest != "" {
					http.Redirect(w, r, tc.dest, 302)
					return
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Set-Cookie", "foo=bar")
				w.WriteHeader(tc.status)
				w.Write([]byte("<h1>Authorization</h1>"))
			}))
			defer server.Close()
			b := redirect("https://example.org/?redirect_uri=" + url.QueryEscape(server.URL+"/cb"))
			var in, out bytes.Buffer
			json.NewEncoder(&in).Encode(pageRequest{"/cb?code=dummy"})
			e := b.forward(&in, &out)
			if tc.status == 0 {
				if e == nil {
					t.Fatal("unsafe redirect")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			var res callbackResponse
			if e = json.NewDecoder(&out).Decode(&res); e != nil || !res.valid() {
				t.Fatal(e)
			}
			w := httptest.NewRecorder()
			res.writeTo(w)
			if w.Code != tc.status || w.Header().Get("Set-Cookie") != "" {
				t.Fatal(w.Code)
			}
			if tc.status == 302 {
				if w.Header().Get("Location") != tc.dest {
					t.Fatal("location")
				}
			} else if w.Body.String() != "<h1>Authorization</h1>" || w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
				t.Fatal("page")
			}
		})
	}
}

func TestCallbackMode(t *testing.T) {
	for _, mode := range []string{"", "fixed_msg", "unknown", "forward"} {
		t.Run("mode="+mode, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/cb" {
					http.Redirect(w, r, "/success", 302)
					return
				}
				hits.Add(1)
				w.Write([]byte("original page"))
			}))
			defer srv.Close()
			b := redirect("https://example.org/?redirect_uri=" + url.QueryEscape(srv.URL+"/cb"))
			mac, linux := net.Pipe()
			defer mac.Close()
			defer linux.Close()
			mac.SetDeadline(time.Now().Add(4 * time.Second))
			result := make(chan error, 1)
			go func() { result <- b.forward(linux, linux) }()
			w := httptest.NewRecorder()
			requestCallback(mac, "/cb?code=dummy", mode, w)
			if e := <-result; e != nil {
				t.Fatal(e)
			}
			if mode == "forward" {
				if w.Body.String() != "original page" || hits.Load() != 1 {
					t.Fatal("missing callback page")
				}
			} else if !strings.HasPrefix(w.Body.String(), "Callback delivered.") || hits.Load() != 0 {
				t.Fatal("fixed response must not follow redirects")
			}
		})
	}
}

func TestBridgeAcceptsAnyPathOnce(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := redirect("https://example.org/?redirect_uri=" + url.QueryEscape("http://"+l.Addr().String()))
	mac, linux := net.Pipe()
	defer linux.Close()
	go func() {
		var uri string
		json.NewDecoder(linux).Decode(&uri)
		json.NewEncoder(linux).Encode(uri == "/signin/callback?login_option=builderid&state=s")
	}()
	finished := make(chan struct{})
	go func() { b.bridge([]net.Listener{l}, mac, ""); close(finished) }()
	base := "http://" + l.Addr().String()
	if res, err := http.Post(base+"/signin/callback", "text/plain", nil); err != nil || res.StatusCode != 400 {
		t.Fatal("POST must be rejected")
	}
	res, err := http.Get(base + "/signin/callback?login_option=builderid&state=s")
	if err != nil {
		t.Fatal(err)
	}
	body := new(bytes.Buffer)
	body.ReadFrom(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(body.String(), "Callback delivered.") {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
	select {
	case <-finished:
	case <-time.After(4 * time.Second):
		t.Fatal("bridge did not close after one callback")
	}
	if _, err := http.Get(base + "/again"); err == nil {
		t.Fatal("listener still open after one use")
	}
}
