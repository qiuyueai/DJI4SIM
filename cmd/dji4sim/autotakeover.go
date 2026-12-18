package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type autoTakeoverStep struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type autoTakeoverStatus struct {
	Enabled   bool               `json:"enabled"`
	Phase     string             `json:"phase"`
	Message   string             `json:"message,omitempty"`
	LastRun   string             `json:"last_run,omitempty"`
	LastError string             `json:"last_error,omitempty"`
	Steps     []autoTakeoverStep `json:"steps,omitempty"`
	UpdatedAt string             `json:"updated_at,omitempty"`
}

type autoTakeoverFile struct {
	Enabled   bool   `json:"enabled"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func defaultAutoTakeoverPath(licenseFile string) string {
	if value := strings.TrimSpace(os.Getenv("DJI4SIM_AUTO_TAKEOVER_FILE")); value != "" {
		return value
	}
	if path := strings.TrimSpace(licenseFile); path != "" {
		return filepath.Join(filepath.Dir(path), "auto-takeover.json")
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "DJI4SIM", "auto-takeover.json")
	}
	return filepath.Join(os.TempDir(), "dji4sim-auto-takeover.json")
}

func (a *app) initAutoTakeover() {
	a.autoTakeoverMu.Lock()
	if a.autoTakeoverStarted {
		a.autoTakeoverMu.Unlock()
		return
	}
	a.autoTakeoverStarted = true
	a.autoTakeoverStopping = false
	if a.autoTakeoverWake == nil {
		a.autoTakeoverWake = make(chan struct{}, 1)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	a.autoTakeover = autoTakeoverStatus{
		Phase:     "disabled",
		Message:   "全自动接管模式未开启",
		UpdatedAt: now,
	}
	if state, err := a.readAutoTakeoverFile(); err != nil {
		a.autoTakeover.Phase = "error"
		a.autoTakeover.Message = "读取自动接管状态失败"
		a.autoTakeover.LastError = err.Error()
	} else if state.Enabled {
		now = time.Now().UTC().Format(time.RFC3339)
		a.autoTakeover.Enabled = true
		a.autoTakeover.Phase = "applying"
		a.autoTakeover.Message = "服务已启动，正在恢复全自动接管"
		a.autoTakeover.UpdatedAt = now
	}
	wake := a.autoTakeoverWake
	ctx, cancel := context.WithCancel(context.Background())
	a.autoTakeoverCancel = cancel
	a.autoTakeoverMu.Unlock()

	go a.autoTakeoverLoop(ctx, wake)
	if a.autoTakeoverEnabled() {
		a.signalAutoTakeover()
	}
}

func (a *app) shutdownAutoTakeover() {
	a.autoTakeoverMu.Lock()
	a.autoTakeoverStopping = true
	cancel := a.autoTakeoverCancel
	a.autoTakeoverCancel = nil
	a.autoTakeoverMu.Unlock()
	if cancel != nil {
		cancel()
	}
	// Wait for an in-flight AT/proxy reconciliation to finish before the proxy
	// manager is stopped by shutdownRuntimeFeatures.
	a.autoTakeoverRunMu.Lock()
	a.autoTakeoverRunMu.Unlock()
}

func (a *app) autoTakeoverEnabled() bool {
	a.autoTakeoverMu.Lock()
	defer a.autoTakeoverMu.Unlock()
	return a.autoTakeoverStarted && !a.autoTakeoverStopping && a.autoTakeover.Enabled
}

func (a *app) signalAutoTakeover() {
	a.autoTakeoverMu.Lock()
	wake := a.autoTakeoverWake
	a.autoTakeoverMu.Unlock()
	if wake == nil {
		return
	}
	select {
	case wake <- struct{}{}:
	default:
	}
}

func (a *app) autoTakeoverLoop(ctx context.Context, wake <-chan struct{}) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
			a.runAutoTakeoverIfEnabled()
		case <-ticker.C:
			a.runAutoTakeoverIfEnabled()
		}
	}
}

func (a *app) runAutoTakeoverIfEnabled() {
	if !a.autoTakeoverEnabled() {
		return
	}
	a.autoTakeoverRunMu.Lock()
	defer a.autoTakeoverRunMu.Unlock()
	if !a.autoTakeoverEnabled() {
		return
	}
	a.applyAutoTakeover()
}

func (a *app) applyAutoTakeover() {
	a.initRuntimeFeatures()
	steps := []autoTakeoverStep{
		{Key: "usbnet", Label: "4G 自动模式", Status: "pending", Detail: "正在检查 usbnet 模式"},
		{Key: "sms", Label: "短信自动接收", Status: "pending"},
		{Key: "proxy", Label: "Clash TUN 代理", Status: "pending"},
	}

	phase := "ready"
	message := "全自动接管已就绪"
	lastError := ""
	modulePending := false

	response, err := a.runATCommand(`AT+QCFG="usbnet"`, 5*time.Second)
	if err != nil {
		steps[0].Status = "error"
		steps[0].Detail = err.Error()
		phase = "error"
		message = "读取模块 USB 模式失败"
		lastError = err.Error()
	} else if atResponseIsError(response) {
		steps[0].Status = "error"
		steps[0].Detail = "模块拒绝读取 usbnet 模式"
		phase = "error"
		message = "读取模块 USB 模式失败"
		lastError = "AT+QCFG=\"usbnet\" returned ERROR"
	} else {
		mode := parseUSBNetMode(response)
		switch mode {
		case "1":
			steps[0].Status = "ok"
			steps[0].Detail = "模块已处于 usbnet=1（短信 + 4G ECM）"
		case "":
			steps[0].Status = "error"
			steps[0].Detail = "无法解析 usbnet 模式"
			phase = "error"
			message = "无法确认模块 USB 模式"
			lastError = "unable to parse usbnet mode"
		default:
			writeResponse, writeErr := a.runATCommand(`AT+QCFG="usbnet",1`, 8*time.Second)
			if writeErr != nil || atResponseIsError(writeResponse) {
				steps[0].Status = "error"
				steps[0].Detail = "写入 usbnet=1 失败"
				if writeErr != nil {
					steps[0].Detail = writeErr.Error()
					lastError = writeErr.Error()
				} else {
					lastError = "AT+QCFG=\"usbnet\",1 returned ERROR"
				}
				phase = "error"
				message = "切换到 4G 自动模式失败"
			} else {
				steps[0].Status = "pending"
				steps[0].Detail = fmt.Sprintf("已从 usbnet=%s 切换到 usbnet=1，USB 正在重新枚举", mode)
				modulePending = true
				phase = "applying"
				message = "已切换 USB 自动模式，等待模块重新枚举"
			}
		}
	}

	if a.smsPollInterval > 0 {
		steps[1].Status = "ok"
		steps[1].Detail = fmt.Sprintf("自动轮询间隔 %d 秒", int(a.smsPollInterval.Seconds()))
		a.smsMu.RLock()
		lastPollError := a.smsLastPollError
		a.smsMu.RUnlock()
		if lastPollError != "" {
			steps[1].Detail += "；最近一次轮询失败：" + lastPollError
		}
	} else {
		steps[1].Status = "skipped"
		steps[1].Detail = "未启用短信自动轮询"
	}

	if phase == "error" {
		steps[2].Status = "skipped"
		steps[2].Detail = "USB 模式未就绪，暂不启动代理"
	} else if modulePending {
		steps[2].Status = "pending"
		steps[2].Detail = "等待 USB 重新枚举后自动启动"
		phase = "applying"
	} else {
		proxyStep := a.reconcileAutoTakeoverProxy()
		steps[2] = proxyStep
		switch proxyStep.Status {
		case "ok":
			message = "全自动接管已就绪：4G 自动模式、短信和 TUN 代理运行中"
		case "skipped":
			phase = "partial"
			message = "4G 自动模式与短信任管已就绪；" + proxyStep.Detail
		case "error":
			phase = "partial"
			message = "4G 自动模式与短信任管已就绪；Clash 代理未就绪"
			lastError = proxyStep.Detail
		default:
			phase = "partial"
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	a.autoTakeoverMu.Lock()
	if a.autoTakeoverStarted && a.autoTakeover.Enabled && !a.autoTakeoverStopping {
		a.autoTakeover.Phase = phase
		a.autoTakeover.Message = message
		a.autoTakeover.LastError = lastError
		a.autoTakeover.LastRun = now
		a.autoTakeover.UpdatedAt = now
		a.autoTakeover.Steps = steps
	}
	a.autoTakeoverMu.Unlock()
}

func (a *app) reconcileAutoTakeoverProxy() autoTakeoverStep {
	step := autoTakeoverStep{Key: "proxy", Label: "Clash TUN 代理", Status: "pending"}
	status := a.proxy.Status()
	switch {
	case !status.ConfigExists:
		step.Status = "skipped"
		step.Detail = "未配置 Clash，未自动启动代理"
	case !status.ConfigTUN:
		step.Status = "skipped"
		step.Detail = "Clash 配置未启用 TUN，未自动启动代理"
	case !status.BinaryFound:
		step.Status = "error"
		step.Detail = "未找到 mihomo/Clash 核心；请安装或配置 DJI4SIM_CLASH_BIN"
	case status.Running:
		step.Status = "ok"
		step.Detail = "TUN 代理运行中"
	default:
		started, err := a.proxy.Start()
		if err != nil {
			step.Status = "error"
			step.Detail = err.Error()
		} else if started.Running {
			step.Status = "ok"
			step.Detail = "TUN 代理已自动启动"
		} else {
			step.Status = "error"
			step.Detail = "代理进程没有保持运行"
		}
	}
	return step
}

func (a *app) readAutoTakeoverFile() (autoTakeoverFile, error) {
	var state autoTakeoverFile
	if strings.TrimSpace(a.autoTakeoverPath) == "" {
		return state, nil
	}
	data, err := os.ReadFile(a.autoTakeoverPath)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, fmt.Errorf("read auto takeover state: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return state, nil
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, fmt.Errorf("parse auto takeover state: %w", err)
	}
	return state, nil
}

func (a *app) persistAutoTakeover(enabled bool) error {
	if strings.TrimSpace(a.autoTakeoverPath) == "" {
		return nil
	}
	state := autoTakeoverFile{
		Enabled:   enabled,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode auto takeover state: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(a.autoTakeoverPath), 0o700); err != nil {
		return fmt.Errorf("create auto takeover state directory: %w", err)
	}
	temporary := a.autoTakeoverPath + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return fmt.Errorf("write auto takeover state: %w", err)
	}
	if err := os.Rename(temporary, a.autoTakeoverPath); err != nil {
		return fmt.Errorf("replace auto takeover state: %w", err)
	}
	return nil
}

func (a *app) setAutoTakeover(enabled bool) (autoTakeoverStatus, error) {
	a.initAutoTakeover()
	a.autoTakeoverMu.Lock()
	if a.autoTakeover.Enabled == enabled {
		status := a.autoTakeoverSnapshotLocked()
		a.autoTakeoverMu.Unlock()
		if enabled {
			a.signalAutoTakeover()
		}
		return status, nil
	}
	if err := a.persistAutoTakeover(enabled); err != nil {
		a.autoTakeover.LastError = err.Error()
		status := a.autoTakeoverSnapshotLocked()
		a.autoTakeoverMu.Unlock()
		return status, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	a.autoTakeover.Enabled = enabled
	a.autoTakeover.UpdatedAt = now
	if enabled {
		a.autoTakeover.Phase = "applying"
		a.autoTakeover.Message = "正在启动全自动接管"
		a.autoTakeover.LastError = ""
		a.autoTakeover.Steps = nil
	} else {
		a.autoTakeover.Phase = "disabled"
		a.autoTakeover.Message = "自动接管已关闭；当前 USB 模式和 Clash 状态保持不变"
		a.autoTakeover.LastError = ""
	}
	status := a.autoTakeoverSnapshotLocked()
	a.autoTakeoverMu.Unlock()
	if enabled {
		a.signalAutoTakeover()
	}
	return status, nil
}

func (a *app) autoTakeoverSnapshot() autoTakeoverStatus {
	a.autoTakeoverMu.Lock()
	defer a.autoTakeoverMu.Unlock()
	return a.autoTakeoverSnapshotLocked()
}

func (a *app) autoTakeoverSnapshotLocked() autoTakeoverStatus {
	status := a.autoTakeover
	if status.Phase == "" {
		status.Phase = "disabled"
		status.Message = "全自动接管模式未开启"
	}
	status.Steps = append([]autoTakeoverStep(nil), status.Steps...)
	return status
}

func (a *app) autoTakeoverEndpoint(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	a.initAutoTakeover()
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, a.autoTakeoverSnapshot())
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return
	}
	status, err := a.setAutoTakeover(*body.Enabled)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (a *app) autoTakeoverHoldsClashProxy() bool {
	if !a.autoTakeoverEnabled() {
		return false
	}
	a.initRuntimeFeatures()
	status := a.proxy.Status()
	return status.ConfigExists && status.ConfigTUN
}
