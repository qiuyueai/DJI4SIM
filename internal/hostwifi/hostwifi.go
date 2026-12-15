// Package hostwifi probes the host computer's Wi-Fi adapter and makes a
// best-effort attempt to raise a Windows hosted network. The QDC507 module has
// no supported Wi-Fi AT interface, so the host adapter is the only practical
// AP path on the current project hardware.
package hostwifi

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const commandTimeout = 12 * time.Second

type Manager struct{}

func NewManager() *Manager {
	return &Manager{}
}

type Status struct {
	Platform       string `json:"platform"`
	Supported      bool   `json:"supported"`
	ServiceState   string `json:"service_state,omitempty"`
	ServiceRunning bool   `json:"service_running"`
	Adapter        string `json:"adapter,omitempty"`
	Available      bool   `json:"available"`
	APRunning      bool   `json:"ap_running"`
	Message        string `json:"message,omitempty"`
}

type APResult struct {
	Attempted bool   `json:"attempted"`
	Success   bool   `json:"success"`
	SSID      string `json:"ssid,omitempty"`
	Message   string `json:"message,omitempty"`
	Output    string `json:"output,omitempty"`
}

var interfaceNamePattern = regexp.MustCompile(`(?im)^\s*(?:Name|名称)\s*:\s*(.+?)\s*$`)

func (m *Manager) Status(ctx context.Context) Status {
	status := Status{Platform: runtime.GOOS}
	if runtime.GOOS != "windows" {
		status.Message = "当前平台未实现主机 Wi-Fi AP 控制"
		return status
	}
	status.Supported = true
	status.ServiceState = windowsServiceState(ctx, "WlanSvc")
	status.ServiceRunning = strings.Contains(strings.ToUpper(status.ServiceState), "RUNNING")
	output, err := run(ctx, "netsh", "wlan", "show", "interfaces")
	if err != nil {
		status.Message = strings.TrimSpace(output)
		if status.Message == "" {
			status.Message = err.Error()
		}
		return status
	}
	if match := interfaceNamePattern.FindStringSubmatch(output); len(match) == 2 {
		status.Adapter = strings.TrimSpace(match[1])
		status.Available = true
	}
	if !status.Available {
		status.Message = summarizeOutput(output)
		return status
	}
	if hosted, hostedErr := run(ctx, "netsh", "wlan", "show", "hostednetwork"); hostedErr == nil {
		status.APRunning = strings.Contains(strings.ToLower(hosted), "status") &&
			(strings.Contains(strings.ToLower(hosted), "started") || strings.Contains(hosted, "已启动"))
	}
	return status
}

func (m *Manager) TryAP(ctx context.Context, ssid, password string) APResult {
	result := APResult{Attempted: true, SSID: strings.TrimSpace(ssid)}
	ssid = strings.TrimSpace(ssid)
	if runtime.GOOS != "windows" {
		result.Message = "当前平台未实现主机 Wi-Fi AP 控制"
		return result
	}
	if ssid == "" || utf8.RuneCountInString(ssid) > 32 {
		result.Message = "SSID 必须为 1-32 个字符"
		return result
	}
	if len(password) < 8 || len(password) > 63 {
		result.Message = "WPA2 密码必须为 8-63 个 ASCII 字符"
		return result
	}
	status := m.Status(ctx)
	if !status.Available {
		if status.Message != "" {
			result.Message = "没有可用的 Wi-Fi 网卡: " + status.Message
		} else {
			result.Message = "没有可用的 Wi-Fi 网卡"
		}
		return result
	}
	if !status.ServiceRunning {
		if out, err := run(ctx, "sc.exe", "config", "WlanSvc", "start=", "demand"); err != nil {
			result.Message = "启动 WlanSvc 失败: " + firstNonEmpty(strings.TrimSpace(out), err.Error())
			return result
		}
		if out, err := run(ctx, "sc.exe", "start", "WlanSvc"); err != nil {
			result.Message = "启动 WlanSvc 失败: " + firstNonEmpty(strings.TrimSpace(out), err.Error())
			return result
		}
		for index := 0; index < 20; index++ {
			if strings.Contains(strings.ToUpper(windowsServiceState(ctx, "WlanSvc")), "RUNNING") {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	setOutput, setErr := run(ctx, "netsh", "wlan", "set", "hostednetwork", "mode=allow",
		"ssid="+ssid, "key="+password, "keyUsage=persistent")
	if setErr != nil {
		result.Message = "设置热点失败: " + firstNonEmpty(strings.TrimSpace(setOutput), setErr.Error())
		result.Output = setOutput
		return result
	}
	startOutput, startErr := run(ctx, "netsh", "wlan", "start", "hostednetwork")
	result.Output = strings.TrimSpace(setOutput + "\n" + startOutput)
	if startErr != nil {
		result.Message = "热点启动失败: " + firstNonEmpty(strings.TrimSpace(startOutput), startErr.Error())
		return result
	}
	result.Success = true
	result.Message = "热点启动命令已执行；客户端上网仍需配置 Windows 网络共享（ICS）"
	return result
}

func windowsServiceState(ctx context.Context, name string) string {
	output, err := run(ctx, "sc.exe", "query", name)
	if err != nil {
		return strings.TrimSpace(output)
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(strings.ToUpper(line), "STATE") {
			parts := strings.Fields(line)
			if len(parts) > 0 {
				return parts[len(parts)-1]
			}
		}
	}
	return strings.TrimSpace(output)
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	output, err := exec.CommandContext(runCtx, name, args...).CombinedOutput()
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return decodeCommandOutput(output), fmt.Errorf("command timed out")
	}
	return decodeCommandOutput(output), err
}

// Windows console tools such as netsh emit OEM code-page bytes when their
// stdout is a pipe. Prefer valid UTF-8, otherwise decode the common Chinese
// OEM code page and fall back to Windows-1252 if that produces replacement
// characters.
func decodeCommandOutput(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	gbk, gbkErr := simplifiedchinese.GBK.NewDecoder().Bytes(data)
	windows1252, cpErr := charmap.Windows1252.NewDecoder().Bytes(data)
	switch {
	case gbkErr == nil && (cpErr != nil || strings.Count(string(gbk), "\uFFFD") <= strings.Count(string(windows1252), "\uFFFD")):
		return string(gbk)
	case cpErr == nil:
		return string(windows1252)
	default:
		return string(data)
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func summarizeOutput(output string) string {
	text := strings.TrimSpace(output)
	if text == "" {
		return ""
	}
	if len(text) > 500 {
		text = text[:500] + "..."
	}
	return text
}
