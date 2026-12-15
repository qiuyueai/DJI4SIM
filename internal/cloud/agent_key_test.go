package cloud

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"testing"
)

func TestAgentKeyRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.key")
	first, err := loadOrCreateAgentPrivateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadOrCreateAgentPrivateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("persisted agent key changed")
	}
	if len(base64.StdEncoding.EncodeToString(first.Public().(ed25519.PublicKey))) != 44 {
		t.Fatal("unexpected public key encoding length")
	}
}

func TestAgentEndpointPathStripsPrefix(t *testing.T) {
	agent := &Agent{cfg: AgentConfig{ServerURL: "https://cloud.example.com/dji4sim"}}
	if got := agent.endpointPath("/dji4sim/api/agent/poll"); got != "/api/agent/poll" {
		t.Fatalf("endpointPath = %q", got)
	}
	if got := agent.endpointPath("/api/agent/poll"); got != "/api/agent/poll" {
		t.Fatalf("endpointPath = %q", got)
	}
}

func TestAgentRequestSignature(t *testing.T) {
	agent, err := NewAgent(AgentConfig{
		ServerURL:    "https://cloud.example.com/dji4sim",
		AgentToken:   "test",
		DeviceID:     "dji-test",
		AgentKeyFile: filepath.Join(t.TempDir(), "agent.key"),
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"device_id":"dji-test"}`)
	request, err := http.NewRequest(http.MethodPost, "https://cloud.example.com/dji4sim/api/agent/poll", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.signAgentHTTPRequest(request, body); err != nil {
		t.Fatal(err)
	}
	timestamp, nonce, signature, err := readAgentRequestSignature(request)
	if err != nil {
		t.Fatal(err)
	}
	key, err := agent.ensureAgentKey()
	if err != nil {
		t.Fatal(err)
	}
	message := agentRequestSigningMessage(http.MethodPost, "/api/agent/poll", timestamp, nonce, body)
	if !verifyAgentSignature(key.Public().(ed25519.PublicKey), signature, string(message)) {
		t.Fatal("agent request signature did not verify")
	}
}
