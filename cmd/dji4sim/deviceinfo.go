package main

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"dji4sim/internal/hostwifi"
	"dji4sim/internal/netproxy"
)

type hostInformation struct {
	Hostname      string         `json:"hostname"`
	OS            string         `json:"os"`
	Arch          string         `json:"arch"`
	GoVersion     string         `json:"go_version"`
	CPUCount      int            `json:"cpu_count"`
	PID           int            `json:"pid"`
	StartedAt     string         `json:"started_at,omitempty"`
	UptimeSeconds int64          `json:"uptime_seconds"`
	LocalUI       string         `json:"local_ui"`
	Interfaces    []netInterface `json:"interfaces"`
}

type netInterface struct {
	Name      string   `json:"name"`
	MAC       string   `json:"mac,omitempty"`
	Flags     []string `json:"flags,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
}

type moduleWiFiProbe struct {
	ProbedAt  string            `json:"probed_at,omitempty"`
	Supported bool              `json:"supported"`
	APCapable bool              `json:"ap_capable"`
	Message   string            `json:"message,omitempty"`
	Commands  map[string]string `json:"commands,omitempty"`
}

type wifiInformation struct {
	Host   hostwifi.Status  `json:"host"`
	Module *moduleWiFiProbe `json:"module,omitempty"`
}

type deviceInformation struct {
	Host         hostInformation             `json:"host"`
	Proxy        netproxy.Status             `json:"proxy"`
	Subscription netproxy.SubscriptionStatus `json:"subscription"`
	WiFi         wifiInformation             `json:"wifi"`
	Auto         autoTakeoverStatus          `json:"auto_takeover"`
	Demo         bool                        `json:"demo"`
	Port         string                      `json:"port,omitempty"`
	Discovery    string                      `json:"discovery_error,omitempty"`
	USBDevice    *usbDeviceStatus            `json:"usb_device,omitempty"`
}

func (a *app) initRuntimeFeatures() {
	if a.startedAt.IsZero() {
		a.startedAt = time.Now()
	}
	if a.proxy == nil {
		a.proxy = netproxy.NewManager(netproxy.DefaultDir())
		a.proxy.Subscription().Start()
	}
	if a.wifi == nil {
		a.wifi = hostwifi.NewManager()
	}
}

func (a *app) shutdownRuntimeFeatures() {
	if a.proxy == nil {
		return
	}
	a.proxy.Subscription().Stop()
	if _, err := a.proxy.Stop(); err != nil {
		log.Printf("stop Clash proxy: %v", err)
	}
}

func (a *app) deviceInfo(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	host := hostInformation{
		Hostname:      hostnameOrEmpty(),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		GoVersion:     runtime.Version(),
		CPUCount:      runtime.NumCPU(),
		PID:           os.Getpid(),
		UptimeSeconds: int64(time.Since(a.startedAt).Seconds()),
		LocalUI:       localUIURL(r),
		Interfaces:    collectNetInterfaces(),
	}
	if !a.startedAt.IsZero() {
		host.StartedAt = a.startedAt.UTC().Format(time.RFC3339)
	}
	wifiCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	wifi := wifiInformation{Host: a.wifi.Status(wifiCtx)}
	if cached, ok := a.cachedModuleWiFiProbe(false); ok {
		wifi.Module = &cached
	}
	writeJSON(w, http.StatusOK, deviceInformation{
		Host:         host,
		Proxy:        a.proxy.Status(),
		Subscription: a.proxy.Subscription().Status(),
		WiFi:         wifi,
		Auto:         a.autoTakeoverSnapshot(),
		Demo:         a.demo,
		Port:         a.port,
		Discovery:    a.discoveryError,
		USBDevice:    a.currentUSBDevice(),
	})
}

func (a *app) proxyStatus(w http.ResponseWriter, _ *http.Request) {
	a.initRuntimeFeatures()
	writeJSON(w, http.StatusOK, a.proxy.Status())
}

func (a *app) proxyStart(w http.ResponseWriter, _ *http.Request) {
	a.initRuntimeFeatures()
	status, err := a.proxy.Start()
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": status})
}

func (a *app) proxyStop(w http.ResponseWriter, _ *http.Request) {
	a.initRuntimeFeatures()
	if a.autoTakeoverHoldsClashProxy() {
		writeError(w, http.StatusConflict, "全自动接管模式会保持 TUN 代理运行；请先关闭全自动接管模式")
		return
	}
	status, err := a.proxy.Stop()
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": status})
}

func (a *app) proxyUploadConfig(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	const limit = 4 << 20
	var data []byte
	var err error
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		if parseErr := r.ParseMultipartForm(limit + 4096); parseErr != nil {
			writeError(w, http.StatusBadRequest, "无法解析上传表单")
			return
		}
		file, _, fileErr := r.FormFile("file")
		if fileErr != nil {
			writeError(w, http.StatusBadRequest, "缺少 file 上传字段")
			return
		}
		defer file.Close()
		data, err = io.ReadAll(io.LimitReader(file, limit+1))
	} else {
		data, err = io.ReadAll(io.LimitReader(r.Body, limit+1))
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取 Clash 配置失败")
		return
	}
	if len(data) > limit {
		writeError(w, http.StatusRequestEntityTooLarge, "Clash 配置超过 4 MiB")
		return
	}
	status, err := a.proxy.SetConfig(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": status})
}

func (a *app) proxySubscriptionStatus(w http.ResponseWriter, _ *http.Request) {
	a.initRuntimeFeatures()
	writeJSON(w, http.StatusOK, a.proxy.Subscription().Status())
}

func (a *app) proxySubscriptionUpdate(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	var body struct {
		URL             string `json:"url"`
		IntervalMinutes int    `json:"interval_minutes"`
		AutoUpdate      *bool  `json:"auto_update"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	auto := true
	if body.AutoUpdate != nil {
		auto = *body.AutoUpdate
	}
	status, err := a.proxy.Subscription().Set(body.URL, body.IntervalMinutes, auto)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.URL) != "" {
		updated, updateErr := a.proxy.Subscription().Update(r.Context())
		if updateErr != nil {
			writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "subscription": status, "last_error": updateErr.Error()})
			return
		}
		_ = updated
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscription": status})
}

func (a *app) proxySubscriptionClear(w http.ResponseWriter, _ *http.Request) {
	a.initRuntimeFeatures()
	status, err := a.proxy.Subscription().Clear()
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscription": status})
}

func (a *app) proxySubscriptionRefresh(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	status, err := a.proxy.Subscription().Update(r.Context())
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "subscription": status, "last_error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscription": status})
}

func (a *app) wifiStatus(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	info := wifiInformation{Host: a.wifi.Status(ctx)}
	if cached, ok := a.cachedModuleWiFiProbe(false); ok {
		info.Module = &cached
	}
	writeJSON(w, http.StatusOK, info)
}

func (a *app) wifiProbe(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	module := a.probeModuleWiFi(true)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, wifiInformation{Host: a.wifi.Status(ctx), Module: &module})
}

func (a *app) wifiTryAP(w http.ResponseWriter, r *http.Request) {
	a.initRuntimeFeatures()
	var body struct {
		SSID     string `json:"ssid"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	result := a.wifi.TryAP(r.Context(), body.SSID, body.Password)
	writeJSON(w, http.StatusOK, result)
}

func (a *app) probeModuleWiFi(force bool) moduleWiFiProbe {
	a.wifiProbeMu.Lock()
	defer a.wifiProbeMu.Unlock()
	if !force && !a.wifiProbeAt.IsZero() && time.Since(a.wifiProbeAt) < 2*time.Minute {
		return a.wifiProbeCache
	}
	result := moduleWiFiProbe{
		ProbedAt: time.Now().UTC().Format(time.RFC3339),
		Commands: map[string]string{},
	}
	if a.demo {
		result.Message = "演示模式不探测模块 Wi-Fi"
		a.wifiProbeCache = result
		a.wifiProbeAt = time.Now()
		return result
	}
	commands := []string{
		`AT+QWIFICFG?`,
		`AT+QWIFICFG=?`,
		`AT+QWIFICFG="version"`,
		`AT+QCFG="wifi"`,
	}
	for _, command := range commands {
		response, err := a.runATCommand(command, 1500*time.Millisecond)
		if err != nil && response == "" {
			response = err.Error()
		}
		response = strings.TrimSpace(response)
		if len(response) > 500 {
			response = response[:500] + "..."
		}
		result.Commands[command] = response
		upper := strings.ToUpper(response)
		if strings.Contains(upper, "OK") && !strings.Contains(upper, "ERROR") {
			result.Supported = true
			if strings.Contains(upper, "AP") || strings.Contains(upper, "WORKMODE") {
				result.APCapable = true
			}
		}
	}
	if result.Supported {
		result.Message = "模块固件响应了 Quectel Wi-Fi AT 命令；AP 模式仍需按卡片固件文档单独配置"
	} else {
		result.Message = "当前 QDC507 固件未实现 AT+QWIFICFG / AT+QCFG=\"wifi\""
	}
	a.wifiProbeCache = result
	a.wifiProbeAt = time.Now()
	return result
}

func (a *app) cachedModuleWiFiProbe(force bool) (moduleWiFiProbe, bool) {
	if force {
		return a.probeModuleWiFi(true), true
	}
	a.wifiProbeMu.Lock()
	defer a.wifiProbeMu.Unlock()
	if a.wifiProbeAt.IsZero() {
		return moduleWiFiProbe{}, false
	}
	return a.wifiProbeCache, true
}

func collectNetInterfaces() []netInterface {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	result := make([]netInterface, 0, len(interfaces))
	for _, iface := range interfaces {
		entry := netInterface{
			Name:  iface.Name,
			MAC:   iface.HardwareAddr.String(),
			Flags: interfaceFlags(iface),
		}
		addresses, _ := iface.Addrs()
		for _, address := range addresses {
			entry.Addresses = append(entry.Addresses, address.String())
		}
		sort.Strings(entry.Addresses)
		result = append(result, entry)
	}
	return result
}

func interfaceFlags(iface net.Interface) []string {
	var flags []string
	if iface.Flags&net.FlagUp != 0 {
		flags = append(flags, "up")
	}
	if iface.Flags&net.FlagLoopback != 0 {
		flags = append(flags, "loopback")
	}
	if iface.Flags&net.FlagBroadcast != 0 {
		flags = append(flags, "broadcast")
	}
	if iface.Flags&net.FlagMulticast != 0 {
		flags = append(flags, "multicast")
	}
	return flags
}

func hostnameOrEmpty() string {
	hostname, err := os.Hostname()
	if err != nil {
		return ""
	}
	return hostname
}

func localUIURL(r *http.Request) string {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "127.0.0.1:7575"
	}
	return "http://" + host
}

func (a *app) runProxySubscriptionUpdater(ctx context.Context) {
	if a.proxy == nil {
		return
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if sub := a.proxy.Subscription(); sub != nil {
				status := sub.Status()
				due := status.HasURL && status.AutoUpdate && (status.UpdatedAt == nil || status.NextUpdateAt == nil || !status.NextUpdateAt.After(time.Now()))
				if due {
					_, _ = sub.Update(ctx)
				}
			}
			timer.Reset(time.Minute)
		}
	}
}
