package cloud

import (
	"testing"
	"time"
)

func TestValidateCommandRemoteCallAndESIM(t *testing.T) {
	tests := []struct {
		name    string
		kind    string
		args    map[string]any
		wantErr bool
	}{
		{name: "call status", kind: CommandCallStatus, args: nil},
		{name: "call answer", kind: CommandCallAnswer, args: nil},
		{name: "call hangup", kind: CommandCallHangup, args: nil},
		{name: "call dial", kind: CommandCallDial, args: map[string]any{"number": "+86 138-0013-8000"}},
		{name: "call dial invalid", kind: CommandCallDial, args: map[string]any{"number": "not-a-number"}, wantErr: true},
		{name: "call status extra args", kind: CommandCallStatus, args: map[string]any{"x": 1}, wantErr: true},
		{name: "esim list", kind: CommandESIMList, args: nil},
		{
			name: "esim download",
			kind: CommandESIMDownload,
			args: map[string]any{
				"smdp": "smdp.example.com", "imei": "860000000000000",
				"matching_id": "MATCH", "confirmation_code": "123456",
				"aid": "A0000005591010FFFFFFFF8900000100",
			},
		},
		{name: "esim download missing imei", kind: CommandESIMDownload, args: map[string]any{"smdp": "smdp.example.com"}, wantErr: true},
		{name: "esim download bad imei", kind: CommandESIMDownload, args: map[string]any{"smdp": "smdp.example.com", "imei": "123"}, wantErr: true},
		{name: "esim download bad aid", kind: CommandESIMDownload, args: map[string]any{"smdp": "smdp.example.com", "imei": "860000000000000", "aid": "not-hex"}, wantErr: true},
		{name: "esim delete", kind: CommandESIMDelete, args: map[string]any{"iccid": "89860012345678901234"}},
		{name: "esim switch", kind: CommandESIMSwitch, args: map[string]any{"iccid": "89860012345678901234", "aid": "A0000005591010FFFFFFFF8900000100"}},
		{name: "esim rename", kind: CommandESIMRename, args: map[string]any{"iccid": "89860012345678901234", "name": "Primary"}},
		{name: "esim delete missing iccid", kind: CommandESIMDelete, args: nil, wantErr: true},
		{name: "esim delete invalid iccid", kind: CommandESIMDelete, args: map[string]any{"iccid": "bad iccid"}, wantErr: true},
		{name: "proxy status", kind: CommandProxyStatus, args: nil},
		{name: "proxy on", kind: CommandProxyOn, args: nil},
		{name: "proxy off", kind: CommandProxyOff, args: nil},
		{name: "proxy on extra args", kind: CommandProxyOn, args: map[string]any{"x": 1}, wantErr: true},
		{name: "proxy subscription", kind: CommandProxySubscription, args: map[string]any{"url": "https://sub.example.com/link?token=abc", "interval_minutes": 60, "auto_update": true}},
		{name: "proxy subscription bad scheme", kind: CommandProxySubscription, args: map[string]any{"url": "ftp://sub.example.com/link"}, wantErr: true},
		{name: "proxy subscription embedded creds", kind: CommandProxySubscription, args: map[string]any{"url": "https://user:pass@sub.example.com/link"}, wantErr: true},
		{name: "proxy subscription missing url", kind: CommandProxySubscription, args: nil, wantErr: true},
		{name: "proxy subscription bad interval", kind: CommandProxySubscription, args: map[string]any{"url": "https://sub.example.com/link", "interval_minutes": 0}, wantErr: true},
		{name: "proxy subscription extra arg", kind: CommandProxySubscription, args: map[string]any{"url": "https://sub.example.com/link", "x": 1}, wantErr: true},
		{name: "proxy subscription refresh", kind: CommandProxySubRefresh, args: nil},
		{name: "proxy subscription clear", kind: CommandProxySubClear, args: nil},
		{name: "proxy subscription clear extra", kind: CommandProxySubClear, args: map[string]any{"x": 1}, wantErr: true},
		{name: "wifi probe", kind: CommandWiFiProbe, args: nil},
		{name: "auto takeover on", kind: CommandAutoTakeoverOn, args: nil},
		{name: "auto takeover off", kind: CommandAutoTakeoverOff, args: nil},
		{name: "auto takeover status", kind: CommandAutoTakeoverStatus, args: nil},
		{name: "auto takeover extra args", kind: CommandAutoTakeoverOn, args: map[string]any{"enabled": true}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateCommand(test.kind, test.args)
			if test.wantErr && err == nil {
				t.Fatalf("ValidateCommand(%q) unexpectedly succeeded", test.kind)
			}
			if !test.wantErr && err != nil {
				t.Fatalf("ValidateCommand(%q): %v", test.kind, err)
			}
		})
	}
}

func TestCommandTimeoutAllowsLongESIMOperations(t *testing.T) {
	agent := &Agent{cfg: AgentConfig{RequestTimeoutSeconds: 30}}
	if got := agent.commandTimeout(CommandESIMDownload); got < 5*time.Minute {
		t.Fatalf("esim download timeout = %v, want at least 5m", got)
	}
	if got := agent.commandTimeout(CommandESIMSwitch); got < 2*time.Minute {
		t.Fatalf("esim switch timeout = %v, want at least 2m", got)
	}
	if got := agent.commandTimeout(CommandESIMList); got <= 30*time.Second {
		t.Fatalf("esim list timeout = %v, want longer than default request timeout", got)
	}
	if got := agent.commandTimeout(CommandAT); got != 30*time.Second {
		t.Fatalf("AT timeout = %v, want 30s", got)
	}
}
