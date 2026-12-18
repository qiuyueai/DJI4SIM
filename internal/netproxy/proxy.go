// Package netproxy manages an optional mihomo/Clash core as the device's
// source-level proxy. The core runs with a user-supplied YAML configuration;
// when that configuration enables TUN mode, traffic is captured at the host
// network stack rather than only by applications that honour a local proxy.
package netproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	maxClashConfigSize               = 4 << 20
	maxSubscriptionURLSize           = 4096
	defaultSubscriptionIntervalHours = 6
	minSubscriptionIntervalHours     = 1
	maxSubscriptionIntervalHours     = 24 * 7
	defaultSubscriptionUserAgent     = "clash-verge/v2.2.3"
	subscriptionFetchTimeout         = 30 * time.Second
	subscriptionRetryInterval        = 5 * time.Minute
	subscriptionFileName             = "subscription.json"
	baseConfigFileName               = "config.base.yaml"
	settingsFileName                 = "settings.json"
	tunDirectRulesFileName           = "tun-direct-rules.txt"
	controllerRequestTimeout         = 60 * time.Second
	maxControllerResponseSize        = 16 << 20
)

var (
	ErrSubscriptionNotConfigured = errors.New("尚未配置 Clash 订阅地址")
	ErrProxyNotRunning           = errors.New("Clash 代理未运行，请先启动代理")
	ErrInvalidProxyOption        = errors.New("无效的代理节点或模式选择")
	ErrRulesNotUpdatable         = errors.New("当前规则内嵌在 config.yaml 且未配置 Clash 订阅；请上传新配置或配置 Clash 订阅")
)

type Manager struct {
	subscriptionPtr    *Subscription
	mu                 sync.Mutex
	configMu           sync.Mutex
	dir                string
	configPath         string
	baseConfigPath     string
	subscriptionPath   string
	settingsPath       string
	logPath            string
	cmd                *exec.Cmd
	waitCh             chan error
	logFile            *os.File
	startedAt          time.Time
	lastError          string
	settingsLoaded     bool
	tunEnabled         bool
	subscriptionLoaded bool
	subscription       legacySubscriptionState
	httpClient         *http.Client
	controllerClient   *http.Client
}

type Status struct {
	Supported      bool                `json:"supported"`
	Running        bool                `json:"running"`
	BinaryFound    bool                `json:"binary_found"`
	BinaryPath     string              `json:"binary_path,omitempty"`
	ConfigPath     string              `json:"config_path"`
	ConfigExists   bool                `json:"config_exists"`
	ConfigTUN      bool                `json:"config_tun"`
	ConfigAllowLAN bool                `json:"config_allow_lan"`
	PID            int                 `json:"pid,omitempty"`
	StartedAt      *time.Time          `json:"started_at,omitempty"`
	LastError      string              `json:"last_error,omitempty"`
	LogTail        []string            `json:"log_tail,omitempty"`
	Directory      string              `json:"directory"`
	Subscription   SubscriptionSummary `json:"subscription"`
}

// SubscriptionSummary is safe to expose through Status and device telemetry.
// It intentionally never contains the subscription URL.
type SubscriptionSummary struct {
	Configured    bool       `json:"configured"`
	IntervalHours int        `json:"interval_hours,omitempty"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
}

// SubscriptionDetail is returned only by the local subscription settings API.
type SubscriptionDetail struct {
	SubscriptionSummary
	URL       string `json:"url,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
}

type legacySubscriptionState struct {
	URL           string     `json:"url,omitempty"`
	IntervalHours int        `json:"interval_hours,omitempty"`
	UserAgent     string     `json:"user_agent,omitempty"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
}

type ProxyGroupInfo struct {
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Now        string   `json:"now"`
	Selectable bool     `json:"selectable"`
	Options    []string `json:"options"`
}

type ProxyOptions struct {
	Available         bool             `json:"available"`
	Message           string           `json:"message,omitempty"`
	TunEnabled        bool             `json:"tun_enabled"`
	Mode              string           `json:"mode,omitempty"`
	Modes             []string         `json:"modes"`
	Groups            []ProxyGroupInfo `json:"groups"`
	RuleCount         int              `json:"rule_count"`
	RuleProviderCount int              `json:"rule_provider_count"`
	RuleSource        string           `json:"rule_source,omitempty"`
}

type RuleUpdateResult struct {
	Source    string  `json:"source"`
	Providers int     `json:"providers,omitempty"`
	Status    *Status `json:"status,omitempty"`
}

type proxySettings struct {
	TUNEnabled bool `json:"tun_enabled"`
}

func DefaultDir() string {
	if value := strings.TrimSpace(os.Getenv("DJI4SIM_PROXY_DIR")); value != "" {
		return value
	}
	if runtime.GOOS == "windows" {
		programData := strings.TrimSpace(os.Getenv("ProgramData"))
		if programData == "" {
			programData = `C:\ProgramData`
		}
		return filepath.Join(programData, "DJI4SIM", "proxy")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "dji4sim-proxy")
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "DJI4SIM", "proxy")
	}
	return filepath.Join(home, ".config", "dji4sim", "proxy")
}

func NewManager(dir string) *Manager {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultDir()
	}
	dir = filepath.Clean(dir)
	return &Manager{
		dir:              dir,
		configPath:       filepath.Join(dir, "config.yaml"),
		baseConfigPath:   filepath.Join(dir, baseConfigFileName),
		subscriptionPath: filepath.Join(dir, subscriptionFileName),
		settingsPath:     filepath.Join(dir, settingsFileName),
		logPath:          filepath.Join(dir, "clash.log"),
		httpClient:       &http.Client{Timeout: subscriptionFetchTimeout},
		controllerClient: &http.Client{
			Timeout:   controllerRequestTimeout,
			Transport: &http.Transport{Proxy: nil},
		},
	}
}

func (m *Manager) Directory() string {
	return m.dir
}

func (m *Manager) ConfigPath() string {
	return m.configPath
}

func (m *Manager) resolveBinaryLocked() string {
	if value := strings.TrimSpace(os.Getenv("DJI4SIM_CLASH_BIN")); value != "" {
		if info, err := os.Stat(value); err == nil && !info.IsDir() {
			return value
		}
	}
	names := []string{"mihomo", "clash", "clash-meta"}
	if runtime.GOOS == "windows" {
		for i := range names {
			names[i] += ".exe"
		}
	}
	for _, name := range names {
		for _, path := range []string{
			filepath.Join(m.dir, name),
			filepath.Join(m.dir, "bin", name),
		} {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path
			}
		}
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked()
}

func (m *Manager) statusLocked() Status {
	m.refreshLocked()
	m.ensureSubscriptionLoadedLocked()
	configData, configErr := os.ReadFile(m.configPath)
	allowLAN, _, tunEnabled := scanClashConfig(configData)
	binary := m.resolveBinaryLocked()
	status := Status{
		Supported:      runtime.GOOS == "windows" || runtime.GOOS == "darwin",
		Running:        m.cmd != nil,
		BinaryFound:    binary != "",
		BinaryPath:     binary,
		ConfigPath:     m.configPath,
		ConfigExists:   configErr == nil,
		ConfigTUN:      tunEnabled,
		ConfigAllowLAN: allowLAN,
		LastError:      m.lastError,
		LogTail:        readLogTail(m.logPath, 24),
		Directory:      m.dir,
		Subscription:   m.subscriptionSummaryLocked(),
	}
	if m.cmd != nil && m.cmd.Process != nil {
		status.PID = m.cmd.Process.Pid
	}
	if !m.startedAt.IsZero() {
		started := m.startedAt
		status.StartedAt = &started
	}
	return status
}

func (m *Manager) refreshLocked() {
	if m.waitCh == nil {
		return
	}
	select {
	case err := <-m.waitCh:
		if err != nil && m.lastError == "" {
			m.lastError = "proxy process exited: " + err.Error()
		} else if err == nil && m.lastError == "" {
			m.lastError = "proxy process exited"
		}
		if m.logFile != nil {
			_ = m.logFile.Close()
			m.logFile = nil
		}
		m.cmd = nil
		m.waitCh = nil
		m.startedAt = time.Time{}
	default:
	}
}

func (m *Manager) Start() (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startLocked()
}

func (m *Manager) startLocked() (Status, error) {
	m.refreshLocked()
	if m.cmd != nil {
		return m.statusLocked(), nil
	}
	binary := m.resolveBinaryLocked()
	if binary == "" {
		return m.statusLocked(), fmt.Errorf("未找到 Clash/mihomo 核心，请把 mihomo.exe 放到 %s", m.dir)
	}
	configData, err := os.ReadFile(m.configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return m.statusLocked(), fmt.Errorf("未找到 Clash 配置 %s，请先上传配置", m.configPath)
		}
		return m.statusLocked(), fmt.Errorf("read Clash config: %w", err)
	}
	if err := validateClashConfig(configData); err != nil {
		return m.statusLocked(), err
	}
	if err := os.MkdirAll(m.dir, 0700); err != nil {
		return m.statusLocked(), fmt.Errorf("create proxy directory: %w", err)
	}
	logFile, err := os.OpenFile(m.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return m.statusLocked(), fmt.Errorf("open proxy log: %w", err)
	}
	var logOffset int64
	if info, statErr := logFile.Stat(); statErr == nil {
		logOffset = info.Size()
	}
	m.lastError = ""
	cmd := exec.Command(binary, "-d", m.dir, "-f", m.configPath)
	cmd.Dir = m.dir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	configureProcess(cmd)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		m.lastError = err.Error()
		return m.statusLocked(), fmt.Errorf("start Clash: %w", err)
	}
	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()
	m.cmd = cmd
	m.waitCh = waitCh
	m.logFile = logFile
	m.startedAt = time.Now()
	select {
	case waitErr := <-waitCh:
		if waitErr != nil {
			m.lastError = "proxy process exited: " + waitErr.Error()
		} else {
			m.lastError = "proxy process exited"
		}
		_ = logFile.Close()
		m.cmd = nil
		m.waitCh = nil
		m.logFile = nil
		m.startedAt = time.Time{}
		return m.statusLocked(), errors.New("Clash exited immediately; check config and clash.log")
	case <-time.After(1200 * time.Millisecond):
	}
	if _, _, tunEnabled := scanClashConfig(configData); tunEnabled {
		if detail := tunStartErrorDetail(readLogSince(m.logPath, logOffset)); detail != "" {
			if process := cmd.Process; process != nil {
				_ = process.Kill()
			}
			select {
			case <-waitCh:
			case <-time.After(5 * time.Second):
			}
			_ = logFile.Close()
			m.cmd = nil
			m.waitCh = nil
			m.logFile = nil
			m.startedAt = time.Time{}
			m.lastError = "Clash TUN 启动失败（需要管理员权限）"
			return m.statusLocked(), fmt.Errorf("Clash TUN 启动失败（需要管理员权限）: %s", detail)
		}
	}
	return m.statusLocked(), nil
}

func (m *Manager) Stop() (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stopLocked()
}

func (m *Manager) stopLocked() (Status, error) {
	m.refreshLocked()
	if m.cmd == nil {
		return m.statusLocked(), nil
	}
	m.lastError = ""
	process := m.cmd.Process
	waitCh := m.waitCh
	if process != nil {
		if err := process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			m.lastError = err.Error()
		}
	}
	select {
	case <-waitCh:
	case <-time.After(5 * time.Second):
		m.lastError = "proxy process did not exit within 5 seconds"
	}
	if m.logFile != nil {
		_ = m.logFile.Close()
		m.logFile = nil
	}
	m.cmd = nil
	m.waitCh = nil
	m.startedAt = time.Time{}
	return m.statusLocked(), nil
}

func (m *Manager) SetConfig(data []byte) (Status, error) {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refreshLocked()
	if m.cmd != nil {
		return m.statusLocked(), errors.New("请先停止代理再替换配置")
	}
	if err := m.installConfigLocked(data); err != nil {
		return m.statusLocked(), err
	}
	return m.statusLocked(), nil
}

func (m *Manager) installConfigLocked(data []byte) error {
	if len(data) == 0 {
		return errors.New("Clash 配置为空")
	}
	if len(data) > maxClashConfigSize {
		return errors.New("Clash 配置超过 4 MiB")
	}
	if err := validateClashConfig(data); err != nil {
		return err
	}
	m.ensureSettingsLoadedLocked()
	if err := m.writeFileAtomic(m.baseConfigPath, data); err != nil {
		return fmt.Errorf("保存原始 Clash 配置失败: %w", err)
	}
	finalData := data
	if m.tunEnabled {
		var err error
		finalData, err = m.buildTUNConfigLocked(data)
		if err != nil {
			return err
		}
		if err := validateClashConfig(finalData); err != nil {
			return fmt.Errorf("TUN 配置校验失败: %w", err)
		}
	}
	if err := m.writeFileAtomic(m.configPath, finalData); err != nil {
		return fmt.Errorf("安装 Clash 配置失败: %w", err)
	}
	return nil
}

func (m *Manager) writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0600); err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	if err := os.Chmod(temp, 0600); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("set file permissions: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("install file: %w", err)
	}
	return nil
}

func (m *Manager) replaceConfigLocked(data []byte, restart bool) (bool, Status, error) {
	m.refreshLocked()
	wasRunning := m.cmd != nil
	if wasRunning {
		if _, err := m.stopLocked(); err != nil {
			return false, m.statusLocked(), fmt.Errorf("停止现有代理失败: %w", err)
		}
	}
	if err := m.installConfigLocked(data); err != nil {
		return false, m.statusLocked(), err
	}
	if wasRunning && restart {
		if _, err := m.startLocked(); err != nil {
			return true, m.statusLocked(), fmt.Errorf("配置已更新，但代理重启失败: %w", err)
		}
	}
	return true, m.statusLocked(), nil
}

var proxyControllerModes = []string{"rule", "global", "direct"}

type proxyControllerGroup struct {
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
}

type controllerProxiesResponse struct {
	Proxies map[string]proxyControllerGroup `json:"proxies"`
}

func (m *Manager) ProxyOptions() ProxyOptions {
	options := ProxyOptions{
		Mode:   "rule",
		Modes:  append([]string(nil), proxyControllerModes...),
		Groups: []ProxyGroupInfo{},
	}
	m.mu.Lock()
	m.ensureSettingsLoadedLocked()
	options.TunEnabled = m.tunEnabled
	m.mu.Unlock()
	configData, err := os.ReadFile(m.configPath)
	if err == nil {
		if info, ok := inspectClashConfig(configData); ok {
			if info.mode != "" {
				options.Mode = info.mode
			}
			options.RuleCount = info.ruleCount
			options.RuleProviderCount = info.ruleProviderCount
			switch {
			case info.ruleProviderCount > 0:
				options.RuleSource = "rule-providers"
			case m.Subscription().Status().HasURL:
				options.RuleSource = "subscription"
			default:
				options.RuleSource = "inline"
			}
		}
	}
	baseURL, secret, err := m.controllerAccess()
	if err != nil {
		options.Message = err.Error()
		return options
	}
	var configResponse struct {
		Mode string `json:"mode"`
	}
	if err := m.controllerRequest(baseURL, secret, http.MethodGet, "/configs", nil, &configResponse); err != nil {
		options.Message = err.Error()
		return options
	}
	if mode := strings.ToLower(strings.TrimSpace(configResponse.Mode)); mode != "" {
		options.Mode = mode
	}
	proxies, err := m.fetchControllerProxies(baseURL, secret)
	if err != nil {
		options.Message = err.Error()
		return options
	}
	groups := make([]ProxyGroupInfo, 0)
	for name, group := range proxies {
		if name == "GLOBAL" {
			continue
		}
		switch group.Type {
		case "Selector", "URLTest", "Fallback", "LoadBalance":
			groups = append(groups, ProxyGroupInfo{
				Name:       name,
				Type:       group.Type,
				Now:        group.Now,
				Selectable: group.Type == "Selector",
				Options:    append([]string(nil), group.All...),
			})
		}
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Selectable != groups[j].Selectable {
			return groups[i].Selectable
		}
		return strings.ToLower(groups[i].Name) < strings.ToLower(groups[j].Name)
	})
	options.Available = true
	options.Groups = groups
	options.Message = ""
	return options
}

func (m *Manager) SelectProxy(group, name string) (ProxyOptions, error) {
	group = strings.TrimSpace(group)
	name = strings.TrimSpace(name)
	if group == "" || name == "" {
		return ProxyOptions{}, fmt.Errorf("%w: 节点组和节点名称不能为空", ErrInvalidProxyOption)
	}
	baseURL, secret, err := m.controllerAccess()
	if err != nil {
		return ProxyOptions{}, err
	}
	proxies, err := m.fetchControllerProxies(baseURL, secret)
	if err != nil {
		return ProxyOptions{}, err
	}
	entry, ok := proxies[group]
	if !ok {
		return ProxyOptions{}, fmt.Errorf("%w: 节点组 %q 不存在", ErrInvalidProxyOption, group)
	}
	if !strings.EqualFold(entry.Type, "Selector") {
		return ProxyOptions{}, fmt.Errorf("%w: 节点组 %q 不支持手动选择", ErrInvalidProxyOption, group)
	}
	if !containsString(entry.All, name) {
		return ProxyOptions{}, fmt.Errorf("%w: 节点 %q 不在节点组 %q 中", ErrInvalidProxyOption, name, group)
	}
	endpoint := "/proxies/" + url.PathEscape(group)
	if err := m.controllerRequest(baseURL, secret, http.MethodPut, endpoint, map[string]string{"name": name}, nil); err != nil {
		return ProxyOptions{}, err
	}
	return m.ProxyOptions(), nil
}

func (m *Manager) SetProxyMode(mode string) (ProxyOptions, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if !containsString(proxyControllerModes, mode) {
		return ProxyOptions{}, fmt.Errorf("%w: 不支持的代理模式 %q", ErrInvalidProxyOption, mode)
	}
	baseURL, secret, err := m.controllerAccess()
	if err != nil {
		return ProxyOptions{}, err
	}
	if err := m.controllerRequest(baseURL, secret, http.MethodPatch, "/configs", map[string]string{"mode": mode}, nil); err != nil {
		return ProxyOptions{}, err
	}
	return m.ProxyOptions(), nil
}

func (m *Manager) UpdateRules() (RuleUpdateResult, error) {
	if m.Subscription().Status().HasURL {
		status, err := m.RefreshSubscription()
		if err != nil {
			return RuleUpdateResult{}, err
		}
		return RuleUpdateResult{Source: "subscription", Status: &status}, nil
	}
	baseURL, secret, err := m.controllerAccess()
	if err != nil {
		return RuleUpdateResult{}, err
	}
	var response struct {
		Providers map[string]json.RawMessage `json:"providers"`
	}
	if err := m.controllerRequest(baseURL, secret, http.MethodGet, "/providers/rules", nil, &response); err != nil {
		return RuleUpdateResult{}, err
	}
	if len(response.Providers) == 0 {
		return RuleUpdateResult{}, ErrRulesNotUpdatable
	}
	names := make([]string, 0, len(response.Providers))
	for name := range response.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := m.controllerRequest(baseURL, secret, http.MethodPut, "/providers/rules/"+url.PathEscape(name), nil, nil); err != nil {
			return RuleUpdateResult{}, fmt.Errorf("更新规则集 %s 失败: %w", name, err)
		}
	}
	return RuleUpdateResult{Source: "rule-providers", Providers: len(names)}, nil
}

func (m *Manager) controllerAccess() (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refreshLocked()
	if m.cmd == nil {
		return "", "", ErrProxyNotRunning
	}
	return m.controllerAccessLocked()
}

func (m *Manager) controllerAccessLocked() (string, string, error) {
	data, err := os.ReadFile(m.configPath)
	if err != nil {
		return "", "", fmt.Errorf("读取 Clash 配置失败: %w", err)
	}
	info, ok := inspectClashConfig(data)
	if !ok {
		return "", "", errors.New("无法解析 Clash 配置，无法连接控制接口")
	}
	controller := strings.TrimSpace(info.externalController)
	if controller == "" {
		return "", "", errors.New("当前 Clash 配置未设置 external-controller（需为环回地址），无法切换节点或模式")
	}
	if !loopbackHostPort(controller) {
		return "", "", errors.New("Clash external-controller 不是环回地址，拒绝使用控制接口")
	}
	return "http://" + controller, strings.TrimSpace(info.secret), nil
}

func (m *Manager) fetchControllerProxies(baseURL, secret string) (map[string]proxyControllerGroup, error) {
	var response controllerProxiesResponse
	if err := m.controllerRequest(baseURL, secret, http.MethodGet, "/proxies", nil, &response); err != nil {
		return nil, err
	}
	return response.Proxies, nil
}

func (m *Manager) controllerRequest(baseURL, secret, method, endpoint string, body any, result any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("编码 Clash 控制请求失败: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, baseURL+endpoint, reader)
	if err != nil {
		return fmt.Errorf("创建 Clash 控制请求失败: %w", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if secret != "" {
		request.Header.Set("Authorization", "Bearer "+secret)
	}
	client := m.controllerClient
	if client == nil {
		client = &http.Client{Timeout: controllerRequestTimeout}
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("连接 Clash 控制接口失败: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		bodyData, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		if message := strings.TrimSpace(string(bodyData)); message != "" {
			return fmt.Errorf("Clash 控制接口返回 HTTP %s: %s", response.Status, message)
		}
		return fmt.Errorf("Clash 控制接口返回 HTTP %s", response.Status)
	}
	if result == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxControllerResponseSize)).Decode(result); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("解析 Clash 控制接口响应失败: %w", err)
	}
	return nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (m *Manager) SetTUNEnabled(enabled bool) (Status, error) {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refreshLocked()
	m.ensureSettingsLoadedLocked()
	if m.tunEnabled == enabled {
		return m.statusLocked(), nil
	}
	raw, hasConfig, err := m.readBaseConfigLocked()
	if err != nil {
		return m.statusLocked(), err
	}
	finalData := raw
	if hasConfig {
		if enabled {
			finalData, err = m.buildTUNConfigLocked(raw)
			if err != nil {
				return m.statusLocked(), err
			}
			if err := validateClashConfig(finalData); err != nil {
				return m.statusLocked(), fmt.Errorf("TUN 配置校验失败: %w", err)
			}
		} else if err := validateClashConfig(finalData); err != nil {
			return m.statusLocked(), err
		}
	}
	wasRunning := m.cmd != nil
	if wasRunning {
		if _, err := m.stopLocked(); err != nil {
			return m.statusLocked(), fmt.Errorf("停止现有代理失败: %w", err)
		}
	}
	if hasConfig {
		if err := m.writeFileAtomic(m.configPath, finalData); err != nil {
			return m.statusLocked(), fmt.Errorf("写入 Clash 配置失败: %w", err)
		}
	}
	m.tunEnabled = enabled
	if err := m.saveSettingsLocked(); err != nil {
		return m.statusLocked(), fmt.Errorf("保存代理设置失败: %w", err)
	}
	if wasRunning && hasConfig {
		if _, err := m.startLocked(); err != nil {
			return m.statusLocked(), fmt.Errorf("代理设置已保存，但代理重启失败: %w", err)
		}
	}
	return m.statusLocked(), nil
}

func (m *Manager) ensureSettingsLoadedLocked() {
	if m.settingsLoaded {
		return
	}
	m.settingsLoaded = true
	data, err := os.ReadFile(m.settingsPath)
	if err != nil {
		return
	}
	var settings proxySettings
	if err := json.Unmarshal(data, &settings); err != nil {
		return
	}
	m.tunEnabled = settings.TUNEnabled
}

func (m *Manager) saveSettingsLocked() error {
	data, err := json.MarshalIndent(proxySettings{TUNEnabled: m.tunEnabled}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode proxy settings: %w", err)
	}
	data = append(data, '\n')
	return m.writeFileAtomic(m.settingsPath, data)
}

func (m *Manager) readBaseConfigLocked() ([]byte, bool, error) {
	data, err := os.ReadFile(m.baseConfigPath)
	if err == nil {
		return data, true, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, fmt.Errorf("读取原始 Clash 配置失败: %w", err)
	}
	data, err = os.ReadFile(m.configPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("读取 Clash 配置失败: %w", err)
	}
	if err := m.writeFileAtomic(m.baseConfigPath, data); err != nil {
		return nil, false, fmt.Errorf("保存原始 Clash 配置失败: %w", err)
	}
	return data, true, nil
}

func (m *Manager) buildTUNConfigLocked(raw []byte) ([]byte, error) {
	var document map[string]any
	if err := yaml.Unmarshal(raw, &document); err != nil || document == nil {
		return nil, errors.New("无法解析 Clash 配置以启用 TUN")
	}
	tun, _ := document["tun"].(map[string]any)
	if tun == nil {
		tun = map[string]any{}
	}
	tun["enable"] = true
	if _, ok := tun["stack"]; !ok {
		tun["stack"] = "system"
	}
	tun["auto-route"] = true
	tun["auto-detect-interface"] = true
	tun["dns-hijack"] = []any{"any:53"}

	exclusions := append([]string(nil), tunExclusionDefaults()...)
	exclusions = appendUniqueStrings(exclusions, stringValues(tun["route-exclude-address"])...)
	directRules := m.readTUNDirectRulesLocked()
	for _, rule := range directRules {
		if cidr := directRuleCIDR(rule); cidr != "" {
			exclusions = appendUniqueStrings(exclusions, cidr)
		}
	}
	tun["route-exclude-address"] = stringValuesToAny(exclusions)
	document["tun"] = tun

	dns, _ := document["dns"].(map[string]any)
	if dns == nil {
		dns = map[string]any{}
	}
	dns["enable"] = true
	if _, ok := dns["enhanced-mode"]; !ok {
		dns["enhanced-mode"] = "fake-ip"
	}
	if _, ok := dns["fake-ip-range"]; !ok {
		dns["fake-ip-range"] = "198.18.0.1/16"
	}
	if _, ok := dns["nameserver"]; !ok {
		dns["nameserver"] = []any{"223.5.5.5", "119.29.29.29"}
	}
	if _, ok := dns["fake-ip-filter"]; !ok {
		dns["fake-ip-filter"] = []any{
			"*.lan",
			"*.local",
			"localhost.ptlogin2.qq.com",
			"+.msftconnecttest.com",
			"+.msftncsi.com",
		}
	}
	document["dns"] = dns

	sniffer, _ := document["sniffer"].(map[string]any)
	if sniffer == nil {
		sniffer = map[string]any{}
	}
	sniffer["enable"] = true
	sniffer["force-dns-mapping"] = true
	sniffer["parse-pure-ip"] = true
	sniffer["override-destination"] = true
	sniffer["sniff"] = map[string]any{
		"HTTP": map[string]any{
			"ports":                []any{80, "8080-8880"},
			"override-destination": true,
		},
		"TLS": map[string]any{
			"ports": []any{443, 8443},
		},
		"QUIC": map[string]any{
			"ports": []any{443, 8443},
		},
	}
	document["sniffer"] = sniffer

	if len(directRules) > 0 {
		existingRules, _ := document["rules"].([]any)
		seen := map[string]bool{}
		for _, item := range existingRules {
			if value, ok := item.(string); ok {
				seen[value] = true
			}
		}
		prefix := make([]any, 0, len(directRules))
		for _, rule := range directRules {
			if seen[rule] {
				continue
			}
			seen[rule] = true
			prefix = append(prefix, rule)
		}
		document["rules"] = append(prefix, existingRules...)
	}
	data, err := yaml.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("生成 TUN 配置失败: %w", err)
	}
	return data, nil
}

func (m *Manager) readTUNDirectRulesLocked() []string {
	data, err := os.ReadFile(filepath.Join(m.dir, tunDirectRulesFileName))
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	rules := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		rules = append(rules, line)
	}
	return rules
}

func directRuleCIDR(rule string) string {
	parts := strings.Split(rule, ",")
	if len(parts) < 3 {
		return ""
	}
	ruleType := strings.TrimSpace(parts[0])
	if ruleType != "IP-CIDR" && ruleType != "IP-CIDR6" {
		return ""
	}
	if !strings.EqualFold(strings.TrimSpace(parts[2]), "DIRECT") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func tunExclusionDefaults() []string {
	return []string{
		"0.0.0.0/8",
		"10.0.0.0/8",
		"100.64.0.0/10",
		"127.0.0.0/8",
		"169.254.0.0/16",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"224.0.0.0/4",
		"240.0.0.0/4",
	}
}

func stringValues(value any) []string {
	switch typed := value.(type) {
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	case []string:
		return append([]string(nil), typed...)
	default:
		return nil
	}
}

func stringValuesToAny(values []string) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

func appendUniqueStrings(values []string, additions ...string) []string {
	for _, addition := range additions {
		addition = strings.TrimSpace(addition)
		if addition == "" || containsString(values, addition) {
			continue
		}
		values = append(values, addition)
	}
	return values
}

func (m *Manager) ensureSubscriptionLoadedLocked() {
	if m.subscriptionLoaded {
		return
	}
	m.subscriptionLoaded = true
	data, err := os.ReadFile(m.subscriptionPath)
	if err != nil {
		return
	}
	var state legacySubscriptionState
	if err := json.Unmarshal(data, &state); err != nil {
		return
	}
	normalizedURL, err := normalizeLegacySubscriptionURL(state.URL)
	if err != nil {
		return
	}
	interval, err := normalizeSubscriptionIntervalHours(state.IntervalHours)
	if err != nil {
		interval = defaultSubscriptionIntervalHours
	}
	userAgent, err := normalizeSubscriptionUserAgent(state.UserAgent)
	if err != nil {
		userAgent = ""
	}
	state.URL = normalizedURL
	state.IntervalHours = interval
	state.UserAgent = userAgent
	m.subscription = state
}

func (m *Manager) saveSubscriptionLocked() error {
	if err := os.MkdirAll(m.dir, 0700); err != nil {
		return fmt.Errorf("create proxy directory: %w", err)
	}
	data, err := json.MarshalIndent(m.subscription, "", "  ")
	if err != nil {
		return fmt.Errorf("encode subscription settings: %w", err)
	}
	data = append(data, '\n')
	temp := m.subscriptionPath + ".tmp"
	if err := os.WriteFile(temp, data, 0600); err != nil {
		return fmt.Errorf("write subscription settings: %w", err)
	}
	if err := os.Chmod(temp, 0600); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("set subscription permissions: %w", err)
	}
	if err := os.Rename(temp, m.subscriptionPath); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("install subscription settings: %w", err)
	}
	return nil
}

func (m *Manager) subscriptionSummaryLocked() SubscriptionSummary {
	configured := strings.TrimSpace(m.subscription.URL) != ""
	summary := SubscriptionSummary{
		Configured:    configured,
		LastAttemptAt: cloneTimePointer(m.subscription.LastAttemptAt),
		LastSuccessAt: cloneTimePointer(m.subscription.LastSuccessAt),
		LastError:     m.subscription.LastError,
	}
	if configured {
		interval, err := normalizeSubscriptionIntervalHours(m.subscription.IntervalHours)
		if err != nil {
			interval = defaultSubscriptionIntervalHours
		}
		summary.IntervalHours = interval
	}
	return summary
}

func (m *Manager) subscriptionDetailLocked() SubscriptionDetail {
	detail := SubscriptionDetail{SubscriptionSummary: m.subscriptionSummaryLocked()}
	if detail.Configured {
		detail.URL = m.subscription.URL
		detail.UserAgent = m.subscription.UserAgent
	}
	return detail
}

func (m *Manager) fetchSubscription(rawURL, userAgent string) ([]byte, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, errors.New("订阅地址格式无效")
	}
	request, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errors.New("无法创建订阅请求")
	}
	effectiveUserAgent := strings.TrimSpace(userAgent)
	if effectiveUserAgent == "" {
		effectiveUserAgent = defaultSubscriptionUserAgent
	}
	request.Header.Set("User-Agent", effectiveUserAgent)
	request.Header.Set("Accept", "application/yaml, text/yaml, text/plain, */*")
	request.Header.Set("Cache-Control", "no-cache")
	client := m.httpClient
	if client == nil {
		client = &http.Client{Timeout: subscriptionFetchTimeout}
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, subscriptionRequestError(parsed.Host, err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("订阅服务器返回 HTTP %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxClashConfigSize+1))
	if err != nil {
		return nil, fmt.Errorf("读取订阅内容失败: %w", err)
	}
	if len(data) > maxClashConfigSize {
		return nil, errors.New("订阅返回的 Clash 配置超过 4 MiB")
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("订阅返回空内容")
	}
	if !looksLikeClashConfig(data) {
		return nil, errors.New("订阅内容不是 Clash YAML（可能返回了 Base64 或 HTML）；请把订阅格式设为 Clash/Mihomo")
	}
	if err := validateClashConfig(data); err != nil {
		return nil, fmt.Errorf("订阅内容不符合安全限制: %w", err)
	}
	return data, nil
}

func subscriptionRequestError(host string, err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	if strings.TrimSpace(host) == "" {
		host = "订阅服务器"
	}
	return fmt.Errorf("请求订阅服务器 %s 失败: %w", host, err)
}

func normalizeLegacySubscriptionURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", errors.New("订阅地址不能为空")
	}
	if len(value) > maxSubscriptionURLSize {
		return "", errors.New("订阅地址过长")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return "", errors.New("订阅地址格式无效")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("订阅地址只支持 http 或 https")
	}
	return value, nil
}

func normalizeSubscriptionIntervalHours(hours int) (int, error) {
	if hours == 0 {
		return defaultSubscriptionIntervalHours, nil
	}
	if hours < minSubscriptionIntervalHours || hours > maxSubscriptionIntervalHours {
		return 0, fmt.Errorf("自动更新间隔需为 %d-%d 小时", minSubscriptionIntervalHours, maxSubscriptionIntervalHours)
	}
	return hours, nil
}

func normalizeSubscriptionUserAgent(value string) (string, error) {
	value = strings.TrimSpace(value)
	if strings.ContainsAny(value, "\r\n") {
		return "", errors.New("User-Agent 不能包含换行")
	}
	if len(value) > 256 {
		return "", errors.New("User-Agent 过长")
	}
	return value, nil
}

type clashConfigInspection struct {
	allowLAN           bool
	externalController string
	secret             string
	tunEnabled         bool
	hasProxySource     bool
	mode               string
	ruleCount          int
	ruleProviderCount  int
}

func inspectClashConfig(data []byte) (clashConfigInspection, bool) {
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err != nil || document == nil {
		return clashConfigInspection{}, false
	}
	info := clashConfigInspection{}
	info.allowLAN = valueAsBool(document["allow-lan"])
	if value, ok := document["external-controller"].(string); ok {
		info.externalController = strings.Trim(strings.TrimSpace(value), `"'`)
	}
	if value, exists := document["secret"]; exists && value != nil {
		info.secret = fmt.Sprint(value)
	}
	if tun, ok := document["tun"].(map[string]any); ok {
		info.tunEnabled = valueAsBool(tun["enable"])
	}
	if value, exists := document["proxies"]; exists && value != nil {
		info.hasProxySource = true
	}
	if value, exists := document["proxy-providers"]; exists && value != nil {
		info.hasProxySource = true
	}
	if value, ok := document["mode"].(string); ok {
		info.mode = strings.ToLower(strings.TrimSpace(value))
	}
	if rules, ok := document["rules"].([]any); ok {
		info.ruleCount = len(rules)
	}
	if providers, ok := document["rule-providers"].(map[string]any); ok {
		info.ruleProviderCount = len(providers)
	}
	return info, true
}

func valueAsBool(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

func looksLikeClashConfig(data []byte) bool {
	if info, ok := inspectClashConfig(data); ok {
		return info.hasProxySource
	}
	return looksLikeClashConfigLines(data)
}

func looksLikeClashConfigLines(data []byte) bool {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for _, rawLine := range lines {
		if strings.HasPrefix(rawLine, " ") || strings.HasPrefix(rawLine, "\t") {
			continue
		}
		line := strings.TrimSpace(stripYAMLComment(rawLine))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, ok := splitTopLevelValue(line)
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "proxies", "proxy-providers":
			return true
		}
	}
	return false
}

func cloneTimePointer(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copyValue := value.UTC()
	return &copyValue
}

// SubscriptionClassic returns a detail view for the subscription manager.
// The legacy detail API maps the current manager status into the newer local page shape.
func (m *Manager) SubscriptionDetail() SubscriptionDetail {
	status := m.Subscription().Status()
	return SubscriptionDetail{
		SubscriptionSummary: SubscriptionSummary{
			Configured: status.HasURL,
			IntervalHours: func() int {
				if status.IntervalMins <= 0 {
					return 0
				}
				return (status.IntervalMins + 59) / 60
			}(),
			LastAttemptAt: status.LastAttempt,
			LastSuccessAt: status.UpdatedAt,
			LastError:     status.LastError,
		},
	}
}

func (m *Manager) SetSubscriptionClassic(rawURL string, intervalMins int, auto bool) (SubscriptionDetail, error) {
	if intervalMins <= 0 {
		intervalMins = 360
	}
	status, err := m.Subscription().Set(rawURL, intervalMins, auto)
	if err != nil {
		return m.SubscriptionDetail(), err
	}
	return SubscriptionDetail{SubscriptionSummary: SubscriptionSummary{Configured: status.HasURL, IntervalHours: (status.IntervalMins + 59) / 60, LastError: status.LastError}}, nil
}

func (m *Manager) ClearSubscriptionClassic() (SubscriptionDetail, error) {
	_, err := m.Subscription().Clear()
	if err != nil {
		return m.SubscriptionDetail(), err
	}
	return m.SubscriptionDetail(), nil
}

func (m *Manager) SubscriptionDueNow(now time.Time) bool {
	s := m.Subscription()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.URL == "" || !s.state.AutoUpdate {
		return false
	}
	return s.nextUpdateLocked().Sub(s.opts.Now()) <= 0
}

func (m *Manager) RefreshSubscription() (Status, error) {
	_, err := m.Subscription().Update(context.Background())
	if err != nil {
		return m.Status(), err
	}
	return m.Status(), nil
}

func (m *Manager) Subscription() *Subscription {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.subscriptionPtr == nil {
		m.subscriptionPtr = newSubscription(m, filepath.Join(m.dir, "subscription.json"), SubscriptionOptions{})
	}
	return m.subscriptionPtr
}

func validateClashConfig(data []byte) error {
	if len(data) == 0 {
		return errors.New("Clash 配置为空")
	}
	allowLAN, externalController, _ := scanClashConfig(data)
	if allowLAN {
		return errors.New("配置拒绝 allow-lan: true；Clash 仅应监听环回地址")
	}
	if externalController != "" && !loopbackHostPort(externalController) {
		return errors.New("配置拒绝非环回地址的 external-controller")
	}
	return nil
}

func scanClashConfig(data []byte) (allowLAN bool, externalController string, tunEnabled bool) {
	if info, ok := inspectClashConfig(data); ok {
		return info.allowLAN, info.externalController, info.tunEnabled
	}
	return scanClashConfigLines(data)
}

func scanClashConfigLines(data []byte) (allowLAN bool, externalController string, tunEnabled bool) {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	inTun := false
	for _, rawLine := range lines {
		line := strings.TrimRight(stripYAMLComment(rawLine), " \t")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == 0 {
			if strings.HasPrefix(trimmed, "tun:") {
				inTun = true
				continue
			}
			inTun = false
			key, value, ok := splitTopLevelValue(trimmed)
			if !ok {
				continue
			}
			switch key {
			case "allow-lan":
				allowLAN = strings.EqualFold(strings.TrimSpace(value), "true")
			case "external-controller":
				externalController = strings.Trim(strings.TrimSpace(value), `"'`)
			}
			continue
		}
		if inTun {
			key, value, ok := splitTopLevelValue(trimmed)
			if ok && key == "enable" {
				tunEnabled = strings.EqualFold(strings.TrimSpace(value), "true")
			}
		}
	}
	return allowLAN, externalController, tunEnabled
}

func splitTopLevelValue(line string) (string, string, bool) {
	index := strings.Index(line, ":")
	if index <= 0 {
		return "", "", false
	}
	key := strings.TrimSpace(line[:index])
	value := strings.TrimSpace(line[index+1:])
	return key, value, true
}

func stripYAMLComment(line string) string {
	var quote rune
	escaped := false
	for index, character := range line {
		if escaped {
			escaped = false
			continue
		}
		if character == '\\' && quote != 0 {
			escaped = true
			continue
		}
		if quote != 0 {
			if character == quote {
				quote = 0
			}
			continue
		}
		if character == '\'' || character == '"' {
			quote = character
			continue
		}
		if character == '#' {
			return line[:index]
		}
	}
	return line
}

func loopbackHostPort(value string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(value))
	if err != nil {
		if parsed := net.ParseIP(strings.Trim(strings.TrimSpace(value), "[]")); parsed != nil {
			return parsed.IsLoopback()
		}
		host = strings.TrimSpace(value)
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func readLogTail(path string, maxLines int) []string {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil
	}
	const maxTailBytes = 16 << 10
	if len(data) > maxTailBytes {
		data = data[len(data)-maxTailBytes:]
	}
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r")
	}
	return lines
}

func readLogSince(path string, offset int64) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	if offset < 0 {
		offset = 0
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(file, 64<<10))
	if err != nil {
		return ""
	}
	return string(data)
}

func tunStartErrorDetail(logs string) string {
	for _, line := range strings.Split(logs, "\n") {
		lower := strings.ToLower(line)
		if !strings.Contains(lower, "start tun listening error") &&
			!strings.Contains(lower, "start tun failed") &&
			!(strings.Contains(lower, "tun") && strings.Contains(lower, "operation not permitted")) {
			continue
		}
		line = strings.TrimSpace(line)
		if len(line) > 300 {
			line = line[:300]
		}
		return line
	}
	return ""
}
