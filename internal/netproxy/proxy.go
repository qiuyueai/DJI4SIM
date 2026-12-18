// Package netproxy manages an optional mihomo/Clash core as the device's
// source-level proxy. The core runs with a user-supplied YAML configuration;
// when that configuration enables TUN mode, traffic is captured at the host
// network stack rather than only by applications that honour a local proxy.
package netproxy

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Manager struct {
	mu           sync.Mutex
	dir          string
	configPath   string
	logPath      string
	cmd          *exec.Cmd
	waitCh       chan error
	logFile      *os.File
	startedAt    time.Time
	lastError    string
	subscription *Subscription
}

type Status struct {
	Supported      bool       `json:"supported"`
	Running        bool       `json:"running"`
	BinaryFound    bool       `json:"binary_found"`
	BinaryPath     string     `json:"binary_path,omitempty"`
	ConfigPath     string     `json:"config_path"`
	ConfigExists   bool       `json:"config_exists"`
	ConfigTUN      bool       `json:"config_tun"`
	ConfigAllowLAN bool       `json:"config_allow_lan"`
	PID            int        `json:"pid,omitempty"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	LastError      string     `json:"last_error,omitempty"`
	LogTail        []string   `json:"log_tail,omitempty"`
	Directory      string     `json:"directory"`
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
	m := &Manager{
		dir:        dir,
		configPath: filepath.Join(dir, "config.yaml"),
		logPath:    filepath.Join(dir, "clash.log"),
	}
	m.subscription = newSubscription(m, filepath.Join(dir, "subscription.json"), SubscriptionOptions{})
	return m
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
	var searchDirs []string
	if runtime.GOOS == "darwin" {
		if exe, err := os.Executable(); err == nil {
			binDir := filepath.Dir(exe)
			searchDirs = append(searchDirs, binDir, filepath.Join(filepath.Dir(binDir), "bin"))
		}
	}
	searchDirs = append(searchDirs, m.dir, filepath.Join(m.dir, "bin"))
	for _, name := range names {
		for _, dir := range searchDirs {
			path := filepath.Join(dir, name)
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
	return m.statusLocked(), nil
}

func (m *Manager) Stop() (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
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
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refreshLocked()
	if m.cmd != nil {
		return m.statusLocked(), errors.New("请先停止代理再替换配置")
	}
	if len(data) == 0 {
		return m.statusLocked(), errors.New("Clash 配置为空")
	}
	if len(data) > 4<<20 {
		return m.statusLocked(), errors.New("Clash 配置超过 4 MiB")
	}
	if err := validateClashConfig(data); err != nil {
		return m.statusLocked(), err
	}
	if err := os.MkdirAll(m.dir, 0700); err != nil {
		return m.statusLocked(), fmt.Errorf("create proxy directory: %w", err)
	}
	temp := m.configPath + ".tmp"
	if err := os.WriteFile(temp, data, 0600); err != nil {
		return m.statusLocked(), fmt.Errorf("write Clash config: %w", err)
	}
	if err := os.Rename(temp, m.configPath); err != nil {
		_ = os.Remove(temp)
		return m.statusLocked(), fmt.Errorf("install Clash config: %w", err)
	}
	return m.statusLocked(), nil
}

// Subscription returns the subscription manager bound to this proxy manager.
func (m *Manager) Subscription() *Subscription {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.subscription == nil {
		m.subscription = newSubscription(m, filepath.Join(m.dir, "subscription.json"), SubscriptionOptions{})
	}
	return m.subscription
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
