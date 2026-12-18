package netproxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNormalizeSubscriptionURL(t *testing.T) {
	if _, _, err := normalizeSubscriptionURL("ftp://example.com/x"); err == nil {
		t.Fatal("expected ftp scheme to be rejected")
	}
	if _, _, err := normalizeSubscriptionURL("https://user:pass@example.com/x"); err == nil {
		t.Fatal("expected embedded credentials to be rejected")
	}
	if _, host, err := normalizeSubscriptionURL("https://sub.example.com/api"); err != nil || host != "sub.example.com" {
		t.Fatalf("unexpected parse result host=%q err=%v", host, err)
	}
	if _, _, err := normalizeSubscriptionURL(""); err != nil {
		t.Fatalf("empty url should clear: %v", err)
	}
}

func TestSubscriptionUpdateAndPersistence(t *testing.T) {
	subBody := "mixed-port: 7890\nallow-lan: false\nexternal-controller: 127.0.0.1:9090\ntun:\n  enable: true\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sub" || r.URL.Query().Get("token") != "abc" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(subBody))
	}))
	defer server.Close()
	dir := t.TempDir()
	m := NewManager(dir)
	sub := newSubscription(m, filepath.Join(dir, "subscription.json"), SubscriptionOptions{DisableScheduler: true})
	status, err := sub.Set(server.URL+"/sub?token=abc", 30, true)
	if err != nil {
		t.Fatalf("set subscription: %v", err)
	}
	if !status.HasURL || status.URLHost == "" || status.IntervalMins != 30 {
		t.Fatalf("unexpected status: %+v", status)
	}
	updated, err := sub.Update(context.Background())
	if err != nil {
		t.Fatalf("update subscription: %v", err)
	}
	if updated.LastStatus != 200 || updated.LastBytes != len(subBody) || updated.LastConfigH == "" || updated.UpdatedAt == nil {
		t.Fatalf("unexpected update result: %+v", updated)
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
	if err != nil || string(data) != subBody {
		t.Fatalf("config not installed: %v %q", err, string(data))
	}
	stateData, err := os.ReadFile(filepath.Join(dir, "subscription.json"))
	if err != nil || !strings.Contains(string(stateData), "token=abc") {
		t.Fatalf("subscription state missing url: %v %s", err, string(stateData))
	}
	// Status must not leak the token-bearing URL.
	if strings.Contains(strings.ToLower(statusString(updated)), "abc") {
		t.Fatal("public status leaked subscription token")
	}
	cleared, err := sub.Clear()
	if err != nil || cleared.HasURL {
		t.Fatalf("clear subscription: %v %+v", err, cleared)
	}
}

func statusString(s SubscriptionStatus) string {
	return s.URLHost + s.LastError + s.LastConfigH
}

func TestSubscriptionNextUpdate(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	base := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	sub := newSubscription(m, filepath.Join(dir, "subscription.json"), SubscriptionOptions{Now: func() time.Time { return base }, DisableScheduler: true})
	_, err := sub.Set("https://example.com/sub", 15, true)
	if err != nil {
		t.Fatal(err)
	}
	sub.mu.Lock()
	sub.state.LastAttempt = base
	next := sub.nextUpdateLocked()
	sub.mu.Unlock()
	if !next.Equal(base.Add(15 * time.Minute)) {
		t.Fatalf("next update = %v", next)
	}
}
