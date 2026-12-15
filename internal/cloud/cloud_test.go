package cloud

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPasswordRoundTrip(t *testing.T) {
	cfg := ServerConfig{}
	if err := SetAdminPassword(&cfg, "correct-horse-battery"); err != nil {
		t.Fatalf("SetAdminPassword: %v", err)
	}
	if !verifyAdminPassword(cfg, "correct-horse-battery") {
		t.Fatal("password did not verify")
	}
	if verifyAdminPassword(cfg, "wrong-password") {
		t.Fatal("wrong password verified")
	}
}

func TestStoreCommandLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	now := time.Now().UTC()
	if err := store.Heartbeat("dji-test", "DJI test", "1.0", json.RawMessage(`{"status":{"operator":"Test"}}`), now); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	command, err := store.QueueCommand("dji-test", CommandAT, map[string]any{"command": "AT+CSQ"}, "admin", now)
	if err != nil {
		t.Fatalf("QueueCommand: %v", err)
	}
	commands, err := store.TakeCommands("dji-test", now.Add(time.Second))
	if err != nil {
		t.Fatalf("TakeCommands: %v", err)
	}
	if len(commands) != 1 || commands[0].ID != command.ID || commands[0].Type != CommandAT {
		t.Fatalf("unexpected commands: %#v", commands)
	}
	if err := store.CompleteCommand("dji-test", command.ID, true, "OK", "", now.Add(2*time.Second)); err != nil {
		t.Fatalf("CompleteCommand: %v", err)
	}
	snap, ok := store.Snapshot("dji-test")
	if !ok {
		t.Fatal("snapshot missing")
	}
	if len(snap.Commands) != 1 || snap.Commands[0].Status != commandDone || snap.Commands[0].Output != "OK" {
		t.Fatalf("unexpected snapshot commands: %#v", snap.Commands)
	}

	reloaded, err := NewStore(path)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	snap, ok = reloaded.Snapshot("dji-test")
	if !ok || len(snap.Commands) != 1 || snap.Commands[0].Status != commandDone {
		t.Fatalf("reloaded store lost command: %#v", snap.Commands)
	}
}

func TestStoreExpiresUndeliveredCommands(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.Heartbeat("dji-test", "", "", nil, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.QueueCommand("dji-test", CommandRefreshSMS, nil, "admin", now); err != nil {
		t.Fatal(err)
	}
	commands, err := store.TakeCommands("dji-test", now.Add(pendingCommandTTL+time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 0 {
		t.Fatalf("expired command was delivered: %#v", commands)
	}
	snap, _ := store.Snapshot("dji-test")
	if len(snap.Commands) != 1 || snap.Commands[0].Status != commandExpired {
		t.Fatalf("command was not expired: %#v", snap.Commands)
	}
}

func TestCloudServerFlow(t *testing.T) {
	cfg, password, err := GenerateServerConfig("127.0.0.1:0", t.TempDir(), "admin", "")
	if err != nil {
		t.Fatalf("GenerateServerConfig: %v", err)
	}
	cfg.SecureCookies = false
	cfg.AllowLegacyAgent = true
	server, err := NewServer(cfg, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	testServer := httptest.NewServer(server.Handler())
	defer testServer.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	loginBody, _ := json.Marshal(map[string]string{"username": cfg.AdminUser, "password": password})
	loginResponse, err := client.Post(testServer.URL+"/api/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("login request: %v", err)
	}
	defer loginResponse.Body.Close()
	if loginResponse.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(loginResponse.Body)
		t.Fatalf("login status %d: %s", loginResponse.StatusCode, body)
	}
	var loginResult struct {
		Username string `json:"username"`
		CSRF     string `json:"csrf"`
	}
	if err := json.NewDecoder(loginResponse.Body).Decode(&loginResult); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	if loginResult.CSRF == "" {
		t.Fatal("login did not return a CSRF token")
	}

	telemetry := map[string]any{
		"collected_at": time.Now().UTC().Format(time.RFC3339Nano),
		"health":       map[string]any{"ok": true, "port": "COM4"},
		"status": map[string]any{
			"operator": "TestNet", "signal_dbm": -60, "network_mode": "LTE",
			"usbnet_mode": 1, "firmware": "test", "phone_number": "+8613800138000",
		},
		"network": map[string]any{
			"usbnet_mode": "1",
			"default_route": map[string]any{
				"interface": "以太网", "gateway": "192.168.225.1",
			},
		},
		"sms_status": map[string]any{"count": 0},
		"traffic":    map[string]any{"session_total_bytes": 12345},
		"sms":        []any{},
	}
	pollBody, _ := json.Marshal(map[string]any{
		"device_id":     "dji-test",
		"name":          "DJI test device",
		"agent_version": "test",
		"telemetry":     telemetry,
	})
	poll := func() (int, AgentPollResponse, []byte) {
		request, reqErr := http.NewRequest(http.MethodPost, testServer.URL+"/api/agent/poll", bytes.NewReader(pollBody))
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+cfg.AgentToken)
		response, doErr := http.DefaultClient.Do(request)
		if doErr != nil {
			t.Fatal(doErr)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		var decoded AgentPollResponse
		if response.StatusCode == http.StatusOK {
			if err := json.Unmarshal(body, &decoded); err != nil {
				t.Fatalf("decode poll: %v", err)
			}
		}
		return response.StatusCode, decoded, body
	}
	status, _, body := poll()
	if status != http.StatusOK {
		t.Fatalf("first poll status %d: %s", status, body)
	}

	request, _ := http.NewRequest(http.MethodGet, testServer.URL+"/api/devices", nil)
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("list request: %v", err)
	}
	body, _ = io.ReadAll(response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"online":true`) ||
		!strings.Contains(string(body), `"phone_number":"+8613800138000"`) {
		t.Fatalf("list response status=%d body=%s", response.StatusCode, body)
	}

	commandBody, _ := json.Marshal(map[string]any{
		"type": CommandAT,
		"args": map[string]any{"command": "AT+CSQ"},
	})
	request, _ = http.NewRequest(http.MethodPost, testServer.URL+"/api/devices/dji-test/commands", bytes.NewReader(commandBody))
	request.Header.Set("Content-Type", "application/json")
	response, err = client.Do(request)
	if err != nil {
		t.Fatalf("command without CSRF: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("command without CSRF returned %d, want 403", response.StatusCode)
	}

	request, _ = http.NewRequest(http.MethodPost, testServer.URL+"/api/devices/dji-test/commands", bytes.NewReader(commandBody))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-CSRF-Token", loginResult.CSRF)
	response, err = client.Do(request)
	if err != nil {
		t.Fatalf("command before license: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("command before license returned %d, want 403", response.StatusCode)
	}

	handshakeBody, _ := json.Marshal(map[string]any{
		"device_id":     "dji-test",
		"device_code":   "860000000000000",
		"device_name":   "DJI test device",
		"agent_version": "test",
	})
	handshake := func() (int, AgentHandshakeResponse) {
		handshakeRequest, setupErr := http.NewRequest(http.MethodPost, testServer.URL+"/api/agent/handshake", bytes.NewReader(handshakeBody))
		if setupErr != nil {
			t.Fatal(setupErr)
		}
		handshakeRequest.Header.Set("Content-Type", "application/json")
		handshakeRequest.Header.Set("Authorization", "Bearer "+cfg.AgentToken)
		handshakeResponse, doErr := http.DefaultClient.Do(handshakeRequest)
		if doErr != nil {
			t.Fatal(doErr)
		}
		handshakeRaw, _ := io.ReadAll(handshakeResponse.Body)
		_ = handshakeResponse.Body.Close()
		var decoded AgentHandshakeResponse
		if handshakeResponse.StatusCode == http.StatusOK {
			if err := json.Unmarshal(handshakeRaw, &decoded); err != nil {
				t.Fatalf("decode handshake: %v", err)
			}
		}
		return handshakeResponse.StatusCode, decoded
	}
	if code, _ := handshake(); code != http.StatusForbidden {
		t.Fatalf("handshake before license returned %d, want 403", code)
	}

	licenseBody, _ := json.Marshal(map[string]any{
		"device_code": "860000000000000",
		"label":       "test license",
		"enabled":     true,
	})
	licenseRequest, _ := http.NewRequest(http.MethodPost, testServer.URL+"/api/licenses", bytes.NewReader(licenseBody))
	licenseRequest.Header.Set("Content-Type", "application/json")
	licenseRequest.Header.Set("X-CSRF-Token", loginResult.CSRF)
	licenseResponse, err := client.Do(licenseRequest)
	if err != nil {
		t.Fatalf("license request: %v", err)
	}
	licenseRaw, _ := io.ReadAll(licenseResponse.Body)
	_ = licenseResponse.Body.Close()
	if licenseResponse.StatusCode != http.StatusOK {
		t.Fatalf("license request returned %d: %s", licenseResponse.StatusCode, licenseRaw)
	}
	if code, handshakeResponse := handshake(); code != http.StatusOK || handshakeResponse.Token == "" {
		t.Fatalf("authorized handshake returned %d, token=%q", code, handshakeResponse.Token)
	}

	request, _ = http.NewRequest(http.MethodPost, testServer.URL+"/api/devices/dji-test/commands", bytes.NewReader(commandBody))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-CSRF-Token", loginResult.CSRF)
	response, err = client.Do(request)
	if err != nil {
		t.Fatalf("queue command: %v", err)
	}
	var queued struct {
		Command Command `json:"command"`
	}
	if err := json.NewDecoder(response.Body).Decode(&queued); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || queued.Command.ID == "" {
		t.Fatalf("queue command status %d id=%q", response.StatusCode, queued.Command.ID)
	}

	status, polled, body := poll()
	if status != http.StatusOK || len(polled.Commands) != 1 || polled.Commands[0].Type != CommandAT {
		t.Fatalf("second poll status=%d commands=%#v body=%s", status, polled.Commands, body)
	}

	resultBody, _ := json.Marshal(map[string]any{
		"device_id":  "dji-test",
		"command_id": queued.Command.ID,
		"ok":         true,
		"output":     "OK",
	})
	resultRequest, _ := http.NewRequest(http.MethodPost, testServer.URL+"/api/agent/result", bytes.NewReader(resultBody))
	resultRequest.Header.Set("Content-Type", "application/json")
	resultRequest.Header.Set("Authorization", "Bearer "+cfg.AgentToken)
	resultResponse, err := http.DefaultClient.Do(resultRequest)
	if err != nil {
		t.Fatal(err)
	}
	_ = resultResponse.Body.Close()
	if resultResponse.StatusCode != http.StatusOK {
		t.Fatalf("result status %d", resultResponse.StatusCode)
	}

	detailRequest, _ := http.NewRequest(http.MethodGet, testServer.URL+"/api/devices/dji-test", nil)
	detailResponse, err := client.Do(detailRequest)
	if err != nil {
		t.Fatal(err)
	}
	detailBytes, _ := io.ReadAll(detailResponse.Body)
	_ = detailResponse.Body.Close()
	if detailResponse.StatusCode != http.StatusOK ||
		!strings.Contains(string(detailBytes), `"authorized":true`) ||
		!strings.Contains(string(detailBytes), `"status":"done"`) ||
		!strings.Contains(string(detailBytes), `"output":"OK"`) {
		t.Fatalf("detail response status=%d body=%s", detailResponse.StatusCode, detailBytes)
	}
}

func TestAgentRejectsPublicHTTP(t *testing.T) {
	_, err := NewAgent(AgentConfig{
		ServerURL:  "http://example.com:8080",
		AgentToken: "token",
		DeviceID:   "dji-test",
	}, log.New(io.Discard, "", 0))
	if err == nil {
		t.Fatal("expected public HTTP server URL to be rejected")
	}
	if _, err := NewAgent(AgentConfig{
		ServerURL:  "http://127.0.0.1:8080",
		AgentToken: "token",
		DeviceID:   "dji-test",
	}, log.New(io.Discard, "", 0)); err != nil {
		t.Fatalf("loopback HTTP should be allowed: %v", err)
	}
}

func TestAgentAllowsServerURLPathPrefix(t *testing.T) {
	agent, err := NewAgent(AgentConfig{
		ServerURL:  "https://cloud.example.com/dji4sim/",
		AgentToken: "token",
		DeviceID:   "dji-test",
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("HTTPS server URL with a path prefix should be allowed: %v", err)
	}
	if agent.cfg.ServerURL != "https://cloud.example.com/dji4sim" {
		t.Fatalf("server URL was not normalized: %q", agent.cfg.ServerURL)
	}
}

func TestDecodeSMSMessages(t *testing.T) {
	arrayPayload := []byte(`[{"sender":"10086","content":"hello","timestamp":"2026-01-01T00:00:00Z"}]`)
	messages, err := decodeSMSMessages(arrayPayload)
	if err != nil || len(messages) != 1 || messages[0]["content"] != "hello" {
		t.Fatalf("array payload: %#v, %v", messages, err)
	}
	wrappedPayload := []byte(`{"value":[{"sender":"10086","content":"wrapped"}]}`)
	messages, err = decodeSMSMessages(wrappedPayload)
	if err != nil || len(messages) != 1 || messages[0]["content"] != "wrapped" {
		t.Fatalf("wrapped payload: %#v, %v", messages, err)
	}
	if _, err := decodeSMSMessages([]byte(`{"unexpected":true}`)); err == nil {
		t.Fatal("expected invalid payload to fail")
	}
}

func TestConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "server.json")
	cfg, _, err := GenerateServerConfig("127.0.0.1:8080", dir, "admin", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveServerConfig(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadServerConfig(cfgPath)
	if err != nil || loaded.AdminUser != cfg.AdminUser {
		t.Fatalf("loaded config mismatch: %#v, %v", loaded, err)
	}
}
