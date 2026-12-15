package main

import (
	"net/http/httptest"
	"testing"
)

func TestLocalListenGuard(t *testing.T) {
	if err := listenGuard("127.0.0.1:7575", false); err != nil {
		t.Fatalf("loopback listen rejected: %v", err)
	}
	if err := listenGuard("localhost:7575", false); err != nil {
		t.Fatalf("localhost listen rejected: %v", err)
	}
	if err := listenGuard("0.0.0.0:7575", false); err == nil {
		t.Fatal("non-loopback listen should require explicit -allow-lan")
	}
	if err := listenGuard("0.0.0.0:7575", true); err != nil {
		t.Fatalf("explicit allow-lan rejected: %v", err)
	}
}

func TestLocalRequestOriginGuard(t *testing.T) {
	request := httptest.NewRequest("POST", "http://127.0.0.1:7575/api/proxy/on", nil)
	request.Host = "127.0.0.1:7575"
	if !localRequestAllowed(request, false) {
		t.Fatal("same loopback request rejected")
	}
	request.Header.Set("Origin", "https://evil.example")
	if localRequestAllowed(request, false) {
		t.Fatal("cross-site origin was allowed")
	}
	request.Header.Set("Origin", "http://127.0.0.1:7575")
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	if localRequestAllowed(request, false) {
		t.Fatal("cross-site fetch metadata was allowed")
	}
}
