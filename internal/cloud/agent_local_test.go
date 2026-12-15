package cloud

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAgentExecutesRemoteCallAndESIMCommands(t *testing.T) {
	type capture struct {
		method string
		path   string
		body   map[string]any
	}
	var got capture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = capture{method: r.Method, path: r.URL.Path}
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &got.body)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()

	agent, err := NewAgent(AgentConfig{
		ServerURL:    "https://cloud.example.com",
		AgentToken:   "test-token",
		DeviceID:     "dji-test",
		LocalBaseURL: server.URL,
	}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	cases := []struct {
		command AgentCommand
		method  string
		path    string
	}{
		{AgentCommand{Type: CommandCallStatus}, http.MethodGet, "/api/calls"},
		{AgentCommand{Type: CommandCallDial, Args: map[string]any{"number": "13800138000"}}, http.MethodPost, "/api/calls/dial"},
		{AgentCommand{Type: CommandCallAnswer}, http.MethodPost, "/api/calls/answer"},
		{AgentCommand{Type: CommandCallHangup}, http.MethodPost, "/api/calls/hangup"},
		{AgentCommand{Type: CommandESIMList}, http.MethodGet, "/api/esim"},
		{AgentCommand{Type: CommandESIMDelete, Args: map[string]any{"iccid": "89860012345678901234"}}, http.MethodDelete, "/api/esim/profile"},
		{AgentCommand{Type: CommandESIMDownload, Args: map[string]any{"smdp": "smdp.example.com", "imei": "860000000000000"}}, http.MethodPost, "/api/esim/download"},
		{AgentCommand{Type: CommandESIMSwitch, Args: map[string]any{"iccid": "89860012345678901234"}}, http.MethodPost, "/api/esim/switch"},
		{AgentCommand{Type: CommandESIMRename, Args: map[string]any{"iccid": "89860012345678901234", "name": "Primary"}}, http.MethodPatch, "/api/esim/profile"},
		{AgentCommand{Type: CommandProxyStatus}, http.MethodGet, "/api/proxy/status"},
		{AgentCommand{Type: CommandProxyOn}, http.MethodPost, "/api/proxy/on"},
		{AgentCommand{Type: CommandProxyOff}, http.MethodPost, "/api/proxy/off"},
		{AgentCommand{Type: CommandWiFiProbe}, http.MethodPost, "/api/wifi/probe"},
		{AgentCommand{Type: CommandAutoTakeoverOn}, http.MethodPost, "/api/auto-takeover"},
		{AgentCommand{Type: CommandAutoTakeoverOff}, http.MethodPost, "/api/auto-takeover"},
		{AgentCommand{Type: CommandAutoTakeoverStatus}, http.MethodGet, "/api/auto-takeover"},
	}
	for _, test := range cases {
		t.Run(test.command.Type, func(t *testing.T) {
			got = capture{}
			if _, err := agent.executeCommand(ctx, test.command); err != nil {
				t.Fatalf("executeCommand(%s): %v", test.command.Type, err)
			}
			if got.method != test.method || got.path != test.path {
				t.Fatalf("local request = %s %s, want %s %s", got.method, got.path, test.method, test.path)
			}
		})
	}

	for _, test := range []struct {
		command AgentCommand
		want    bool
	}{
		{AgentCommand{Type: CommandAutoTakeoverOn}, true},
		{AgentCommand{Type: CommandAutoTakeoverOff}, false},
	} {
		got = capture{}
		if _, err := agent.executeCommand(ctx, test.command); err != nil {
			t.Fatalf("executeCommand(%s): %v", test.command.Type, err)
		}
		enabled, ok := got.body["enabled"].(bool)
		if !ok || enabled != test.want {
			t.Fatalf("%s request body = %#v, want enabled=%v", test.command.Type, got.body, test.want)
		}
	}
}
