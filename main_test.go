package main

import "testing"

func TestValid(t *testing.T) {
	for s, want := range map[string]bool{"https://example.org": true, "http://localhost:3000/a?q=x#hello": true, "https://a.com/?redirect_uri=http%3A%2F%2Flocalhost%3A1234": true, "file:///tmp/test": false, "javascript:x": false, "https://user@evil.example": false, "https://": false, "https://example.org\nfoo": false, "https://a\\b": false} {
		if valid(s) != want {
			t.Errorf("%q", s)
		}
	}
}
