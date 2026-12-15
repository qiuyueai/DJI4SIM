package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestAgentHandshakeSignsRequestBody(t *testing.T) {
	var received AgentHandshakeRequest
	var signatureErr error
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/prefix/api/agent/handshake" {
			http.Error(w, "unexpected path", http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &received); err != nil {
			signatureErr = err
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		publicKey, err := parseAgentPublicKey(received.AgentPublicKey)
		if err != nil {
			signatureErr = err
			http.Error(w, "bad public key", http.StatusBadRequest)
			return
		}
		message := agentHandshakeSigningMessage(
			received.DeviceID, received.DeviceCode, received.AgentPublicKey, received.Timestamp, received.Nonce,
		)
		if !verifyAgentSignature(publicKey, received.Signature, string(message)) {
			signatureErr = errors.New("invalid agent handshake signature")
			http.Error(w, "bad signature", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(AgentHandshakeResponse{
			Authorized: true,
			DeviceCode: received.DeviceCode,
			Token:      "test-token",
			IssuedAt:   time.Now().UTC(),
			ExpiresAt:  time.Now().UTC().Add(time.Hour),
		})
	}))
	defer server.Close()

	dir := t.TempDir()
	agent, err := NewAgent(AgentConfig{
		ServerURL:    server.URL + "/prefix",
		AgentToken:   "test",
		DeviceID:     "dji-handshake",
		LicenseFile:  filepath.Join(dir, "license.json"),
		AgentKeyFile: filepath.Join(dir, "agent.key"),
		LocalBaseURL: "http://127.0.0.1:1",
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	agent.deviceCode = "860000000000000"
	outcome, err := agent.handshake(context.Background())
	if err != nil || outcome != handshakeAuthorized {
		t.Fatalf("handshake = %q, err=%v", outcome, err)
	}
	if signatureErr != nil {
		t.Fatalf("agent signature invalid: %v", signatureErr)
	}
	if received.AgentPublicKey == "" || received.Nonce == "" || received.Timestamp == 0 {
		t.Fatalf("agent did not send signing fields: %#v", received)
	}
}
