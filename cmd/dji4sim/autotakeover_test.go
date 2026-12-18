package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dji4sim/internal/netproxy"
)

func waitForAutoTakeover(t *testing.T, baseURL, phase string) autoTakeoverStatus {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		resp, err := http.Get(baseURL + "/api/auto-takeover")
		if err != nil {
			t.Fatal(err)
		}
		var status autoTakeoverStatus
		decodeErr := json.NewDecoder(resp.Body).Decode(&status)
		resp.Body.Close()
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		if status.Phase == phase {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("auto takeover phase = %q, want %q", status.Phase, phase)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func postAutoTakeover(t *testing.T, baseURL string, enabled bool) autoTakeoverStatus {
	t.Helper()
	data, _ := json.Marshal(map[string]bool{"enabled": enabled})
	resp, err := http.Post(baseURL+"/api/auto-takeover", "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/auto-takeover status=%d body=%s", resp.StatusCode, body)
	}
	var status autoTakeoverStatus
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatal(err)
	}
	return status
}

func TestAutoTakeoverPersistsAndRebuildsEndpoint(t *testing.T) {
	// Linux CI has no bundled Clash core; keep the proxy step skipped so the
	// test expects the documented "partial" phase deterministically.
	t.Setenv("DJI4SIM_CLASH_BIN", "")
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "auto-takeover.json")
	app := newDemoApp()
	app.autoTakeoverPath = stateFile
	app.proxy = netproxy.NewManager(filepath.Join(dir, "proxy"))
	app.initAutoTakeover()
	server := httptest.NewServer(app.routes())
	status := postAutoTakeover(t, server.URL, true)
	if !status.Enabled {
		t.Fatalf("enable response = %#v", status)
	}
	waitForAutoTakeover(t, server.URL, "partial")

	infoResp, err := http.Get(server.URL + "/api/device-info")
	if err != nil {
		t.Fatal(err)
	}
	var info deviceInformation
	if err := json.NewDecoder(infoResp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	infoResp.Body.Close()
	if !info.Auto.Enabled {
		t.Fatalf("device info did not carry auto takeover state: %#v", info.Auto)
	}

	proxyDir := filepath.Join(dir, "proxy")
	if err := os.MkdirAll(proxyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proxyDir, "config.yaml"), []byte("allow-lan: false\nexternal-controller: 127.0.0.1:9090\ntun:\n  enable: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stopResp, err := http.Post(server.URL+"/api/proxy/off", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	stopResp.Body.Close()
	if stopResp.StatusCode != http.StatusConflict {
		t.Fatalf("manual proxy stop during takeover status=%d, want 409", stopResp.StatusCode)
	}

	blockedResp, err := http.Post(server.URL+"/api/network/usbnet", "application/json", bytes.NewBufferString(`{"mode":0}`))
	if err != nil {
		t.Fatal(err)
	}
	blockedResp.Body.Close()
	if blockedResp.StatusCode != http.StatusConflict {
		t.Fatalf("manual usbnet mode during takeover status=%d, want 409", blockedResp.StatusCode)
	}

	server.Close()
	app.shutdownAutoTakeover()
	app.shutdownRuntimeFeatures()
	raw, err := os.ReadFile(stateFile)
	if err != nil {
		t.Fatal(err)
	}
	var persisted autoTakeoverFile
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if !persisted.Enabled {
		t.Fatal("enabled state was not persisted")
	}

	restarted := newDemoApp()
	restarted.autoTakeoverPath = stateFile
	restarted.proxy = netproxy.NewManager(filepath.Join(dir, "proxy"))
	restarted.initAutoTakeover()
	restartedServer := httptest.NewServer(restarted.routes())
	defer restarted.shutdownRuntimeFeatures()
	defer restarted.shutdownAutoTakeover()
	defer restartedServer.Close()
	waitForAutoTakeover(t, restartedServer.URL, "partial")

	disabled := postAutoTakeover(t, restartedServer.URL, false)
	if disabled.Enabled || disabled.Phase != "disabled" {
		t.Fatalf("disable response = %#v", disabled)
	}
}
