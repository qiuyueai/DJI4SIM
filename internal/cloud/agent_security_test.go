package cloud

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestSignedAgentFlowAndReplayRejection(t *testing.T) {
	cfg, _, err := GenerateServerConfig("127.0.0.1:0", t.TempDir(), "admin", "")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(cfg, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := server.store.UpsertLicense(AuthorizedDevice{
		DeviceCode: "860000000000000",
		Label:      "security test",
		Enabled:    true,
	}, now); err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(server.Handler())
	defer testServer.Close()

	unsignedBody, _ := json.Marshal(AgentHandshakeRequest{
		DeviceID:     "dji-signed",
		DeviceCode:   "860000000000000",
		DeviceName:   "unsigned test",
		AgentVersion: Version,
	})
	if status, _ := agentPost(t, testServer.URL+"/api/agent/handshake", cfg.AgentToken, unsignedBody, nil); status != http.StatusUnauthorized {
		t.Fatalf("unsigned handshake status=%d, want 401", status)
	}

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicText := base64.StdEncoding.EncodeToString(publicKey)
	timestamp := time.Now().Unix()
	nonce, err := randomHex(16)
	if err != nil {
		t.Fatal(err)
	}
	handshake := AgentHandshakeRequest{
		DeviceID:       "dji-signed",
		DeviceCode:     "860000000000000",
		DeviceName:     "signed test",
		AgentVersion:   Version,
		AgentPublicKey: publicText,
		Timestamp:      timestamp,
		Nonce:          nonce,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(
			privateKey,
			agentHandshakeSigningMessage("dji-signed", "860000000000000", publicText, timestamp, nonce),
		)),
	}
	encoded, _ := json.Marshal(handshake)
	status, body := agentPost(t, testServer.URL+"/api/agent/handshake", cfg.AgentToken, encoded, nil)
	if status != http.StatusOK {
		t.Fatalf("signed handshake status=%d body=%s", status, body)
	}
	snap, ok := server.store.Snapshot("dji-signed")
	if !ok || snap.AgentPublicKey != publicText {
		t.Fatalf("agent key was not bound: %#v", snap.AgentPublicKey)
	}

	pollBody, _ := json.Marshal(AgentPollRequest{
		DeviceID:     "dji-signed",
		AgentVersion: Version,
		Telemetry:    json.RawMessage(`{"status":{"operator":"Test"}}`),
	})
	ts := time.Now().Unix()
	pollNonce, _ := randomHex(16)
	pollSig := base64.StdEncoding.EncodeToString(ed25519.Sign(
		privateKey,
		agentRequestSigningMessage(http.MethodPost, "/api/agent/poll", ts, pollNonce, pollBody),
	))
	pollHeaders := map[string]string{
		agentTimestampHeader: strconv.FormatInt(ts, 10),
		agentNonceHeader:     pollNonce,
		agentSignatureHeader: pollSig,
	}
	status, body = agentPost(t, testServer.URL+"/api/agent/poll", cfg.AgentToken, pollBody, pollHeaders)
	if status != http.StatusOK {
		t.Fatalf("signed poll status=%d body=%s", status, body)
	}
	status, _ = agentPost(t, testServer.URL+"/api/agent/poll", cfg.AgentToken, pollBody, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("unsigned poll status=%d, want 401", status)
	}
	status, _ = agentPost(t, testServer.URL+"/api/agent/poll", cfg.AgentToken, pollBody, pollHeaders)
	if status != http.StatusUnauthorized {
		t.Fatalf("replayed poll status=%d, want 401", status)
	}

	otherPublic, otherPrivate, otherErr := ed25519.GenerateKey(rand.Reader)
	if otherErr != nil {
		t.Fatal(otherErr)
	}
	otherPublicText := base64.StdEncoding.EncodeToString(otherPublic)
	otherNonce, _ := randomHex(16)
	otherTimestamp := time.Now().Unix()
	otherHandshake := AgentHandshakeRequest{
		DeviceID:       "dji-signed",
		DeviceCode:     "860000000000000",
		AgentVersion:   Version,
		AgentPublicKey: otherPublicText,
		Timestamp:      otherTimestamp,
		Nonce:          otherNonce,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(
			otherPrivate,
			agentHandshakeSigningMessage("dji-signed", "860000000000000", otherPublicText, otherTimestamp, otherNonce),
		)),
	}
	otherBody, _ := json.Marshal(otherHandshake)
	status, _ = agentPost(t, testServer.URL+"/api/agent/handshake", cfg.AgentToken, otherBody, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("handshake with mismatched public key status=%d, want 401", status)
	}
}

func agentPost(t *testing.T, url, token string, body []byte, headers map[string]string) (int, []byte) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	responseBody, _ := io.ReadAll(response.Body)
	return response.StatusCode, responseBody
}
