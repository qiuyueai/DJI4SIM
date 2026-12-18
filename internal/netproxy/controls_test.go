package netproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestTUNOverlayAndToggle(t *testing.T) {
	dir := t.TempDir()
	manager := NewManager(dir)
	if err := os.WriteFile(filepath.Join(dir, tunDirectRulesFileName), []byte(
		"DOMAIN-SUFFIX,jiumeng.net.cn,DIRECT\nIP-CIDR,154.36.178.113/32,DIRECT,no-resolve\n",
	), 0600); err != nil {
		t.Fatalf("write TUN direct rules: %v", err)
	}
	raw := []byte("mixed-port: 7890\nallow-lan: false\nexternal-controller: 127.0.0.1:9090\nproxies:\n  - name: node\n    type: socks5\n    server: 127.0.0.1\n    port: 1080\nrules:\n  - MATCH,node\n")
	status, err := manager.SetConfig(raw)
	if err != nil {
		t.Fatalf("SetConfig() error = %v", err)
	}
	if status.ConfigTUN {
		t.Fatal("config unexpectedly has TUN before enabling it")
	}
	baseData, err := os.ReadFile(filepath.Join(dir, baseConfigFileName))
	if err != nil {
		t.Fatalf("read base config: %v", err)
	}
	if string(baseData) != string(raw) {
		t.Fatal("base config was not stored verbatim")
	}

	status, err = manager.SetTUNEnabled(true)
	if err != nil {
		t.Fatalf("SetTUNEnabled(true) error = %v", err)
	}
	if !status.ConfigTUN || status.ConfigAllowLAN {
		t.Fatalf("unexpected status after enabling TUN: %#v", status)
	}
	configData, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
	if err != nil {
		t.Fatalf("read TUN config: %v", err)
	}
	var document map[string]any
	if err := yaml.Unmarshal(configData, &document); err != nil {
		t.Fatalf("parse TUN config: %v", err)
	}
	tun, _ := document["tun"].(map[string]any)
	if tun == nil || !valueAsBool(tun["enable"]) {
		t.Fatalf("TUN block missing or disabled: %#v", document["tun"])
	}
	if excludes := stringValues(tun["route-exclude-address"]); !containsString(excludes, "154.36.178.113/32") {
		t.Fatalf("cloud/proxy server IP was not excluded from TUN route: %#v", tun["route-exclude-address"])
	}
	rules, _ := document["rules"].([]any)
	if len(rules) != 3 || rules[0] != "DOMAIN-SUFFIX,jiumeng.net.cn,DIRECT" ||
		rules[1] != "IP-CIDR,154.36.178.113/32,DIRECT,no-resolve" {
		t.Fatalf("TUN direct rules were not prepended correctly: %#v", rules)
	}
	dns, _ := document["dns"].(map[string]any)
	if dns == nil || !valueAsBool(dns["enable"]) {
		t.Fatalf("DNS block missing or disabled: %#v", document["dns"])
	}
	sniffer, _ := document["sniffer"].(map[string]any)
	if sniffer == nil || !valueAsBool(sniffer["enable"]) {
		t.Fatalf("sniffer block missing or disabled: %#v", document["sniffer"])
	}
	settingsData, err := os.ReadFile(filepath.Join(dir, settingsFileName))
	if err != nil {
		t.Fatalf("read proxy settings: %v", err)
	}
	var settings proxySettings
	if err := json.Unmarshal(settingsData, &settings); err != nil || !settings.TUNEnabled {
		t.Fatalf("TUN setting was not persisted: %s (%v)", settingsData, err)
	}

	status, err = manager.SetTUNEnabled(false)
	if err != nil {
		t.Fatalf("SetTUNEnabled(false) error = %v", err)
	}
	if status.ConfigTUN {
		t.Fatal("TUN is still enabled after disabling it")
	}
	restored, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
	if err != nil {
		t.Fatalf("read restored config: %v", err)
	}
	if string(restored) != string(raw) {
		t.Fatal("disabling TUN did not restore the base config")
	}
}

func newFakeProxyController(t *testing.T) (*httptest.Server, map[string]*string) {
	t.Helper()
	state := map[string]*string{}
	mode := "rule"
	proxies := map[string]map[string]any{
		"GLOBAL": {"type": "Selector", "now": "DIRECT", "all": []string{"DIRECT", "Proxy"}},
		"Proxy":  {"type": "Selector", "now": "HY2", "all": []string{"HY2", "Reality", "DIRECT"}},
		"Auto":   {"type": "URLTest", "now": "Reality", "all": []string{"HY2", "Reality"}},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/configs":
			_ = json.NewEncoder(w).Encode(map[string]any{"mode": mode})
		case r.Method == http.MethodPatch && r.URL.Path == "/configs":
			var body struct {
				Mode string `json:"mode"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			mode = body.Mode
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{"proxies": proxies})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			group := strings.TrimPrefix(r.URL.Path, "/proxies/")
			var body struct {
				Name string `json:"name"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			entry, ok := proxies[group]
			if !ok {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			allowed, _ := entry["all"].([]string)
			found := false
			for _, candidate := range allowed {
				if candidate == body.Name {
					found = true
					break
				}
			}
			if !found {
				http.Error(w, "invalid option", http.StatusBadRequest)
				return
			}
			entry["now"] = body.Name
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/providers/rules":
			_ = json.NewEncoder(w).Encode(map[string]any{"providers": state})
		default:
			http.Error(w, fmt.Sprintf("unhandled %s %s", r.Method, r.URL.Path), http.StatusNotFound)
		}
	}))
	return server, state
}

func TestProxyControllerOptionsSelectionAndMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell stub for the proxy core")
	}
	controller, _ := newFakeProxyController(t)
	defer controller.Close()
	controllerAddress := strings.TrimPrefix(controller.URL, "http://")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mihomo"), []byte("#!/bin/sh\nwhile true; do sleep 1; done\n"), 0700); err != nil {
		t.Fatalf("write fake core: %v", err)
	}
	config := fmt.Sprintf("mixed-port: 7890\nallow-lan: false\nexternal-controller: %s\nsecret: test-secret\nproxies:\n  - name: HY2\n    type: socks5\n    server: 127.0.0.1\n    port: 1080\n  - name: Reality\n    type: socks5\n    server: 127.0.0.1\n    port: 1080\nrules:\n  - MATCH,Proxy\n", controllerAddress)
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(config), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	manager := NewManager(dir)
	started, err := manager.Start()
	if err != nil || !started.Running {
		t.Fatalf("Start() = (%#v, %v), want running", started, err)
	}
	t.Cleanup(func() { _, _ = manager.Stop() })

	options := manager.ProxyOptions()
	if !options.Available || options.Mode != "rule" {
		t.Fatalf("unexpected options: %#v", options)
	}
	if len(options.Groups) != 2 {
		t.Fatalf("groups = %#v, want GLOBAL excluded and Proxy/Auto present", options.Groups)
	}
	if options.Groups[0].Name != "Proxy" || !options.Groups[0].Selectable || options.Groups[0].Now != "HY2" {
		t.Fatalf("first group = %#v, want selectable Proxy currently HY2", options.Groups[0])
	}
	if options.Groups[1].Name != "Auto" || options.Groups[1].Selectable || options.Groups[1].Now != "Reality" {
		t.Fatalf("second group = %#v, want read-only Auto currently Reality", options.Groups[1])
	}
	selected, err := manager.SelectProxy("Proxy", "Reality")
	if err != nil {
		t.Fatalf("SelectProxy() error = %v", err)
	}
	if selected.Groups[0].Now != "Reality" {
		t.Fatalf("Proxy now = %q, want Reality", selected.Groups[0].Now)
	}
	if _, err := manager.SelectProxy("Proxy", "missing"); !errors.Is(err, ErrInvalidProxyOption) {
		t.Fatalf("SelectProxy() error = %v, want ErrInvalidProxyOption", err)
	}
	if _, err := manager.SelectProxy("Auto", "Reality"); !errors.Is(err, ErrInvalidProxyOption) {
		t.Fatalf("SelectProxy(Auto) error = %v, want ErrInvalidProxyOption", err)
	}
	updated, err := manager.SetProxyMode("global")
	if err != nil {
		t.Fatalf("SetProxyMode() error = %v", err)
	}
	if updated.Mode != "global" {
		t.Fatalf("mode = %q, want global", updated.Mode)
	}
	if _, err := manager.SetProxyMode("invalid"); !errors.Is(err, ErrInvalidProxyOption) {
		t.Fatalf("SetProxyMode(invalid) error = %v, want ErrInvalidProxyOption", err)
	}
	if _, err := manager.UpdateRules(); !errors.Is(err, ErrRulesNotUpdatable) {
		t.Fatalf("UpdateRules() error = %v, want ErrRulesNotUpdatable", err)
	}
}

func TestStartDetectsTUNPermissionFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell stub for the proxy core")
	}
	dir := t.TempDir()
	stub := "#!/bin/sh\n" +
		"echo 'time=\"2026-12-18T00:00:00Z\" level=error msg=\"Start TUN listening error: configure tun interface: Connect: operation not permitted\"'\n" +
		"while true; do sleep 1; done\n"
	if err := os.WriteFile(filepath.Join(dir, "mihomo"), []byte(stub), 0700); err != nil {
		t.Fatalf("write fake core: %v", err)
	}
	config := "mixed-port: 7890\nallow-lan: false\nproxies:\n  - name: node\n    type: socks5\n    server: 127.0.0.1\n    port: 1080\ntun:\n  enable: true\n"
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(config), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	manager := NewManager(dir)
	status, err := manager.Start()
	if err == nil {
		t.Fatal("Start() succeeded despite the TUN permission error")
	}
	if !strings.Contains(err.Error(), "需要管理员权限") {
		t.Fatalf("Start() error = %v, want a TUN permission message", err)
	}
	if status.Running {
		t.Fatal("proxy is still running after TUN startup failure")
	}
}
