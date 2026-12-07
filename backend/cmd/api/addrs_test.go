package main

import (
	"strings"
	"testing"
)

func TestNetworkURLs(t *testing.T) {
	if got := networkURLs("127.0.0.1:8080"); len(got) != 1 || got[0] != "http://127.0.0.1:8080" {
		t.Fatalf("specific host: %v", got)
	}
	for _, u := range networkURLs(":8080") {
		if !strings.HasPrefix(u, "http://") || !strings.HasSuffix(u, ":8080") || strings.Contains(u, "127.0.0.1") {
			t.Fatalf("unexpected url %q", u)
		}
	}
	if got := networkURLs("not an address"); got != nil {
		t.Fatalf("bad address: %v", got)
	}
}
