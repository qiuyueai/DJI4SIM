package netproxy

import "testing"

func TestValidateClashConfigSecurity(t *testing.T) {
	tests := []struct {
		name    string
		config  string
		wantErr bool
	}{
		{name: "loopback", config: "mixed-port: 7890\nallow-lan: false\nexternal-controller: 127.0.0.1:9090\ntun:\n  enable: true\n"},
		{name: "allow lan", config: "allow-lan: true\nexternal-controller: 127.0.0.1:9090\n", wantErr: true},
		{name: "comment allow lan", config: "allow-lan: true # exposed\n", wantErr: true},
		{name: "public controller", config: "allow-lan: false\nexternal-controller: 0.0.0.0:9090\n", wantErr: true},
		{name: "localhost controller", config: "allow-lan: false\nexternal-controller: localhost:9090\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateClashConfig([]byte(test.config))
			if test.wantErr && err == nil {
				t.Fatal("expected config to be rejected")
			}
			if !test.wantErr && err != nil {
				t.Fatalf("config rejected: %v", err)
			}
		})
	}
}

func TestScanClashConfigTUN(t *testing.T) {
	allowLAN, controller, tun := scanClashConfig([]byte("allow-lan: false\nexternal-controller: 127.0.0.1:9090\ntun:\n  enable: true\n  stack: system\n"))
	if allowLAN || controller != "127.0.0.1:9090" || !tun {
		t.Fatalf("unexpected scan result: allowLAN=%v controller=%q tun=%v", allowLAN, controller, tun)
	}
	_, _, tun = scanClashConfig([]byte("tun:\n  enable: false\n"))
	if tun {
		t.Fatal("TUN should be disabled")
	}
}

const jsonClashConfigWithComments = `# subscription header
# another comment line
{
  "mixed-port": 7892,
  "allow-lan": false,
  "external-controller": "127.0.0.1:9090",
  "tun": { "enable": false },
  "proxies": [
    {
      "name": "test-node",
      "type": "hysteria2",
      "server": "example.com",
      "port": 443
    }
  ]
}
`

func TestInspectJSONClashConfig(t *testing.T) {
	info, ok := inspectClashConfig([]byte(jsonClashConfigWithComments))
	if !ok {
		t.Fatal("JSON Clash config with leading comments was not recognized")
	}
	if info.allowLAN || info.externalController != "127.0.0.1:9090" || info.tunEnabled || !info.hasProxySource {
		t.Fatalf("unexpected JSON config inspection: %#v", info)
	}
	if !looksLikeClashConfig([]byte(jsonClashConfigWithComments)) {
		t.Fatal("looksLikeClashConfig rejected JSON Clash config")
	}
	if err := validateClashConfig([]byte(jsonClashConfigWithComments)); err != nil {
		t.Fatalf("validateClashConfig rejected JSON Clash config: %v", err)
	}
}

func TestInspectJSONClashConfigSecurity(t *testing.T) {
	tests := []struct {
		name       string
		config     string
		wantLAN    bool
		wantTUN    bool
		wantReject bool
	}{
		{
			name:       "allow lan",
			config:     `{"allow-lan": true, "proxies": []}`,
			wantLAN:    true,
			wantReject: true,
		},
		{
			name:       "public controller",
			config:     `{"allow-lan": false, "external-controller": "0.0.0.0:9090", "proxies": []}`,
			wantReject: true,
		},
		{
			name:    "tun enabled",
			config:  `{"allow-lan": false, "tun": {"enable": true}, "proxies": []}`,
			wantTUN: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			info, ok := inspectClashConfig([]byte(test.config))
			if !ok {
				t.Fatal("JSON config was not recognized")
			}
			if info.allowLAN != test.wantLAN || info.tunEnabled != test.wantTUN {
				t.Fatalf("inspection = %#v, want allowLAN=%v tun=%v", info, test.wantLAN, test.wantTUN)
			}
			err := validateClashConfig([]byte(test.config))
			if test.wantReject && err == nil {
				t.Fatal("expected config to be rejected")
			}
			if !test.wantReject && err != nil {
				t.Fatalf("config rejected: %v", err)
			}
		})
	}
}
