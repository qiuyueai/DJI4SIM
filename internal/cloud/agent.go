package cloud

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"dji4sim/internal/license"
)

const (
	localTelemetryTimeout = 40 * time.Second
	localRequestTimeout   = 15 * time.Second
	agentMaxBody          = 4 << 20
	networkRefreshPeriod  = 2 * time.Minute
)

type Agent struct {
	cfg               AgentConfig
	client            *http.Client
	localClient       *http.Client
	logger            *log.Logger
	pollErrorCount    int
	networkCache      map[string]any
	networkFetched    time.Time
	forceNetwork      bool
	deviceCode        string
	nextHandshake     time.Time
	lastHandshake     string
	handshakeFailures int
	agentKeyMu        sync.Mutex
	agentKey          ed25519.PrivateKey
}

func NewAgent(cfg AgentConfig, logger *log.Logger) (*Agent, error) {
	normalizeAgentConfig(&cfg)
	if err := validateServerURL(cfg.ServerURL); err != nil {
		return nil, err
	}
	cfg.ServerURL = strings.TrimRight(cfg.ServerURL, "/")
	cfg.LocalBaseURL = strings.TrimRight(cfg.LocalBaseURL, "/")
	if cfg.DeviceID == "" {
		return nil, errors.New("device_id is required")
	}
	if err := ValidateDeviceID(cfg.DeviceID); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = log.Default()
	}
	return &Agent{
		cfg:         cfg,
		client:      &http.Client{Timeout: time.Duration(cfg.RequestTimeoutSeconds) * time.Second},
		localClient: &http.Client{},
		logger:      logger,
	}, nil
}

func validateServerURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid server_url: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("server_url must use http or https")
	}
	if parsed.Host == "" {
		return errors.New("server_url is missing a host")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("server_url must not contain a query or fragment")
	}
	if parsed.Scheme == "http" && !privateHost(parsed.Hostname()) {
		return errors.New("remote cloud server must use https; http is only allowed for private or loopback hosts")
	}
	return nil
}

func privateHost(host string) bool {
	host = strings.TrimSpace(host)
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func (a *Agent) Run(ctx context.Context) error {
	pollInterval := time.Duration(a.cfg.PollIntervalSeconds) * time.Second
	telemetryInterval := time.Duration(a.cfg.TelemetryIntervalSeconds) * time.Second
	licenseRecheck := time.Duration(a.cfg.LicenseRecheckSeconds) * time.Second
	a.logger.Printf("cloud agent %s started for device %s; server=%s poll=%s telemetry=%s",
		Version, a.cfg.DeviceID, a.cfg.ServerURL, pollInterval, telemetryInterval)
	a.clearLicenseFile()
	a.logger.Printf("cleared local license state; waiting for boot handshake")
	a.nextHandshake = time.Now()
	forceTelemetry := true
	var lastTelemetry time.Time
	for {
		if !time.Now().Before(a.nextHandshake) {
			outcome, err := a.handshake(ctx)
			now := time.Now()
			switch outcome {
			case handshakeAuthorized:
				a.nextHandshake = now.Add(licenseRecheck)
				a.handshakeFailures = 0
				if a.lastHandshake != handshakeAuthorized {
					a.logger.Printf("cloud handshake authorized device %s", a.deviceCode)
				}
			case handshakeUnauthorized:
				a.nextHandshake = now.Add(licenseRecheck)
				a.handshakeFailures++
				if a.lastHandshake != handshakeUnauthorized || a.handshakeFailures%20 == 1 {
					a.logger.Printf("cloud handshake rejected (device %s): %v", a.deviceCode, err)
				}
			case handshakeLocalUnavailable:
				a.nextHandshake = now.Add(pollInterval)
				a.handshakeFailures++
				if a.handshakeFailures == 1 || a.handshakeFailures%20 == 0 {
					a.logger.Printf("cloud handshake waiting for local device code: %v", err)
				}
			default:
				a.nextHandshake = now.Add(licenseRecheck)
				a.handshakeFailures++
				if a.handshakeFailures == 1 || a.handshakeFailures%12 == 0 {
					a.logger.Printf("cloud handshake failed: %v", err)
				}
			}
			a.lastHandshake = outcome
		}
		sendTelemetry := forceTelemetry || lastTelemetry.IsZero() || time.Since(lastTelemetry) >= telemetryInterval
		var telemetry json.RawMessage
		if sendTelemetry {
			collected := a.collectTelemetry(ctx)
			encoded, err := json.Marshal(collected)
			if err != nil {
				a.logger.Printf("encode telemetry: %v", err)
			} else {
				telemetry = encoded
			}
		}
		commands, err := a.poll(ctx, telemetry)
		if err != nil {
			a.pollErrorCount++
			if a.pollErrorCount == 1 || a.pollErrorCount%12 == 0 {
				a.logger.Printf("cloud poll failed (%d): %v", a.pollErrorCount, err)
			}
		} else {
			if a.pollErrorCount > 0 {
				a.logger.Printf("cloud connection recovered after %d failed polls", a.pollErrorCount)
				a.pollErrorCount = 0
			}
			if sendTelemetry {
				lastTelemetry = time.Now()
				forceTelemetry = false
			}
			if len(commands) > 0 {
				for _, command := range commands {
					a.executeAndReport(ctx, command)
				}
				forceTelemetry = true
			}
		}
		timer := time.NewTimer(pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

const (
	handshakeAuthorized       = "authorized"
	handshakeUnauthorized     = "unauthorized"
	handshakeLocalUnavailable = "local-unavailable"
	handshakeServerError      = "server-error"
)

func (a *Agent) clearLicenseFile() {
	if a.cfg.LicenseFile == "" {
		return
	}
	if err := os.Remove(a.cfg.LicenseFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		a.logger.Printf("remove local license file: %v", err)
	}
}

func (a *Agent) handshake(ctx context.Context) (string, error) {
	code := a.deviceCode
	if code == "" {
		var status struct {
			IMEI string `json:"imei"`
		}
		if err := a.getLocalJSON(ctx, "/api/status", &status); err != nil {
			return handshakeLocalUnavailable, fmt.Errorf("read local IMEI: %w", err)
		}
		code = NormalizeDeviceCode(status.IMEI)
		if err := ValidateDeviceCode(code); err != nil {
			return handshakeLocalUnavailable, fmt.Errorf("local device has no valid IMEI/device code: %w", err)
		}
		a.deviceCode = code
	}
	privateKey, err := a.ensureAgentKey()
	if err != nil {
		return handshakeServerError, err
	}
	publicKey := base64.StdEncoding.EncodeToString(privateKey.Public().(ed25519.PublicKey))
	timestamp := time.Now().Unix()
	nonce, err := randomHex(16)
	if err != nil {
		return handshakeServerError, fmt.Errorf("generate handshake nonce: %w", err)
	}
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(
		privateKey,
		agentHandshakeSigningMessage(a.cfg.DeviceID, code, publicKey, timestamp, nonce),
	))
	requestBody := AgentHandshakeRequest{
		DeviceID:       a.cfg.DeviceID,
		DeviceCode:     code,
		DeviceName:     a.cfg.DeviceName,
		AgentVersion:   Version,
		AgentPublicKey: publicKey,
		Timestamp:      timestamp,
		Nonce:          nonce,
		Signature:      signature,
	}
	encoded, err := json.Marshal(requestBody)
	if err != nil {
		return handshakeServerError, err
	}
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, a.cfg.ServerURL+"/api/agent/handshake", bytes.NewReader(encoded))
	if err != nil {
		return handshakeServerError, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+a.cfg.AgentToken)
	response, err := a.client.Do(request)
	if err != nil {
		return handshakeServerError, err
	}
	body, readErr := io.ReadAll(io.LimitReader(response.Body, agentMaxBody))
	_ = response.Body.Close()
	if readErr != nil {
		return handshakeServerError, readErr
	}
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		a.clearLicenseFile()
		return handshakeUnauthorized, fmt.Errorf("cloud returned %s: %s", response.Status, summarizeHTTPBody(body))
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return handshakeServerError, fmt.Errorf("cloud handshake returned %s: %s", response.Status, summarizeHTTPBody(body))
	}
	var handshakeResponse AgentHandshakeResponse
	if err := json.Unmarshal(body, &handshakeResponse); err != nil {
		return handshakeServerError, fmt.Errorf("decode handshake response: %w", err)
	}
	if !handshakeResponse.Authorized || handshakeResponse.Token == "" {
		a.clearLicenseFile()
		return handshakeUnauthorized, errors.New("cloud handshake did not authorize the device")
	}
	if handshakeResponse.DeviceCode != "" && NormalizeDeviceCode(handshakeResponse.DeviceCode) != code {
		a.clearLicenseFile()
		return handshakeUnauthorized, errors.New("cloud handshake returned a mismatched device code")
	}
	if handshakeResponse.ExpiresAt.IsZero() || !handshakeResponse.ExpiresAt.After(time.Now()) {
		a.clearLicenseFile()
		return handshakeUnauthorized, errors.New("cloud handshake returned an expired license")
	}
	state := license.StoredLicense{
		Token:      handshakeResponse.Token,
		DeviceCode: handshakeResponse.DeviceCode,
		LicenseID:  handshakeResponse.LicenseID,
		IssuedAt:   handshakeResponse.IssuedAt,
		ExpiresAt:  handshakeResponse.ExpiresAt,
	}
	if state.DeviceCode == "" {
		state.DeviceCode = code
	}
	if err := a.writeLicenseState(state); err != nil {
		return handshakeServerError, fmt.Errorf("write local license: %w", err)
	}
	return handshakeAuthorized, nil
}

func (a *Agent) writeLicenseState(state license.StoredLicense) error {
	if a.cfg.LicenseFile == "" {
		return errors.New("license_file is not configured")
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := a.cfg.LicenseFile
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		if writeErr := os.WriteFile(path, data, 0600); writeErr != nil {
			return writeErr
		}
	}
	return nil
}

func (a *Agent) collectTelemetry(ctx context.Context) map[string]any {
	telemetry := map[string]any{
		"collected_at": time.Now().UTC().Format(time.RFC3339Nano),
	}
	errorsByEndpoint := map[string]string{}
	ctx, cancel := context.WithTimeout(ctx, localTelemetryTimeout)
	defer cancel()
	successes := 0

	var health map[string]any
	if err := a.getLocalJSON(ctx, "/api/health", &health); err != nil {
		errorsByEndpoint["health"] = err.Error()
	} else {
		telemetry["health"] = health
		successes++
	}

	var status map[string]any
	if err := a.getLocalJSON(ctx, "/api/status", &status); err != nil {
		errorsByEndpoint["status"] = err.Error()
	} else {
		telemetry["status"] = status
		successes++
	}

	if !a.forceNetwork && a.networkCache != nil && time.Since(a.networkFetched) < networkRefreshPeriod {
		telemetry["network"] = a.networkCache
		successes++
	} else {
		var network map[string]any
		if err := a.getLocalJSON(ctx, "/api/network", &network); err != nil {
			errorsByEndpoint["network"] = err.Error()
			if a.networkCache != nil {
				telemetry["network"] = a.networkCache
				successes++
			}
		} else {
			selected := selectMap(network,
				"usbnet_mode", "usbcfg", "active_contexts", "pdp_addresses",
				"mac_interfaces", "default_route", "usb_network_present", "usb_device")
			a.networkCache = selected
			a.networkFetched = time.Now()
			a.forceNetwork = false
			telemetry["network"] = selected
			successes++
		}
	}

	var traffic map[string]any
	if err := a.getLocalJSON(ctx, "/api/network/traffic", &traffic); err != nil {
		errorsByEndpoint["traffic"] = err.Error()
	} else {
		telemetry["traffic"] = traffic
		successes++
	}

	var smsStatus map[string]any
	if err := a.getLocalJSON(ctx, "/api/sms/status", &smsStatus); err != nil {
		errorsByEndpoint["sms_status"] = err.Error()
	} else {
		telemetry["sms_status"] = smsStatus
		successes++
	}

	rawSMS, err := a.getLocalRaw(ctx, "/api/sms")
	if err != nil {
		errorsByEndpoint["sms"] = err.Error()
	} else {
		messages, decodeErr := decodeSMSMessages(rawSMS)
		if decodeErr != nil {
			errorsByEndpoint["sms"] = decodeErr.Error()
		} else {
			telemetry["sms"] = trimRecentSMS(messages, 20)
			successes++
		}
	}

	var deviceInfo map[string]any
	if err := a.getLocalJSON(ctx, "/api/device-info", &deviceInfo); err != nil {
		errorsByEndpoint["device_info"] = err.Error()
	} else {
		telemetry["device_info"] = deviceInfo
		successes++
	}

	if len(errorsByEndpoint) > 0 {
		telemetry["errors"] = errorsByEndpoint
	}
	if successes == 0 {
		telemetry["local_error"] = "DJI4SIM local API is unreachable"
	}
	return telemetry
}

func selectMap(input map[string]any, keys ...string) map[string]any {
	output := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok {
			output[key] = value
		}
	}
	return output
}

func decodeSMSMessages(data []byte) ([]map[string]any, error) {
	var direct []map[string]any
	if err := json.Unmarshal(data, &direct); err == nil {
		if direct == nil {
			direct = []map[string]any{}
		}
		return direct, nil
	}
	var wrapped map[string]json.RawMessage
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return nil, errors.New("unexpected /api/sms payload")
	}
	for _, key := range []string{"value", "Value", "messages"} {
		raw, ok := wrapped[key]
		if !ok {
			continue
		}
		var messages []map[string]any
		if err := json.Unmarshal(raw, &messages); err != nil {
			return nil, fmt.Errorf("unexpected /api/sms messages payload: %w", err)
		}
		if messages == nil {
			messages = []map[string]any{}
		}
		return messages, nil
	}
	return nil, errors.New("unexpected /api/sms payload")
}

func trimRecentSMS(messages []map[string]any, limit int) []map[string]any {
	sort.SliceStable(messages, func(i, j int) bool {
		return smsTime(messages[i]).After(smsTime(messages[j]))
	})
	if len(messages) > limit {
		messages = messages[:limit]
	}
	if messages == nil {
		return []map[string]any{}
	}
	return messages
}

func smsTime(message map[string]any) time.Time {
	text, _ := message["timestamp"].(string)
	parsed, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

func (a *Agent) getLocalRaw(ctx context.Context, path string) ([]byte, error) {
	requestCtx, cancel := context.WithTimeout(ctx, localRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, a.cfg.LocalBaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := a.localClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, agentMaxBody))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("local API %s returned %s: %s", path, response.Status, summarizeHTTPBody(body))
	}
	return body, nil
}

func (a *Agent) getLocalJSON(ctx context.Context, path string, target any) error {
	body, err := a.getLocalRaw(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("decode local API %s: %w", path, err)
	}
	return nil
}

func (a *Agent) postLocal(ctx context.Context, path string, payload any) (string, error) {
	if payload == nil {
		payload = map[string]any{}
	}
	return a.doLocal(ctx, http.MethodPost, path, payload)
}

func (a *Agent) doLocal(ctx context.Context, method, path string, payload any) (string, error) {
	requestBody, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	var requestReader io.Reader
	if payload != nil {
		requestReader = bytes.NewReader(requestBody)
	}
	request, err := http.NewRequestWithContext(ctx, method, a.cfg.LocalBaseURL+path, requestReader)
	if err != nil {
		return "", err
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Accept", "application/json")
	response, err := a.localClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, agentMaxBody))
	if err != nil {
		return "", err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("local API %s returned %s: %s", path, response.Status, summarizeHTTPBody(body))
	}
	if formatted, ok := prettyJSON(body); ok {
		return formatted, nil
	}
	return strings.TrimSpace(string(body)), nil
}

func (a *Agent) commandTimeout(kind string) time.Duration {
	timeout := time.Duration(a.cfg.RequestTimeoutSeconds) * time.Second
	minTimeout := time.Duration(0)
	switch kind {
	case CommandESIMDownload:
		minTimeout = 6 * time.Minute
	case CommandESIMSwitch:
		minTimeout = 3 * time.Minute
	case CommandESIMList, CommandESIMDelete, CommandESIMRename:
		minTimeout = 2 * time.Minute
	}
	if timeout < minTimeout {
		timeout = minTimeout
	}
	if limit := pendingCommandTTL - time.Minute; timeout > limit {
		timeout = limit
	}
	if timeout <= 0 {
		timeout = time.Minute
	}
	return timeout
}

func prettyJSON(data []byte) (string, bool) {
	if len(bytes.TrimSpace(data)) == 0 {
		return "", false
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return "", false
	}
	pretty, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", false
	}
	return string(pretty), true
}

func summarizeHTTPBody(data []byte) string {
	text := strings.TrimSpace(string(data))
	if len(text) > 300 {
		text = text[:300] + "..."
	}
	return text
}

func (a *Agent) poll(ctx context.Context, telemetry json.RawMessage) ([]AgentCommand, error) {
	requestBody := AgentPollRequest{
		DeviceID:     a.cfg.DeviceID,
		Name:         a.cfg.DeviceName,
		AgentVersion: Version,
		Telemetry:    telemetry,
	}
	encoded, err := json.Marshal(requestBody)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.ServerURL+"/api/agent/poll", bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+a.cfg.AgentToken)
	if err := a.signAgentHTTPRequest(request, encoded); err != nil {
		return nil, err
	}
	response, err := a.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, agentMaxBody))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("cloud poll returned %s: %s", response.Status, summarizeHTTPBody(body))
	}
	var pollResponse AgentPollResponse
	if err := json.Unmarshal(body, &pollResponse); err != nil {
		return nil, fmt.Errorf("decode cloud poll response: %w", err)
	}
	return pollResponse.Commands, nil
}

func (a *Agent) executeAndReport(ctx context.Context, command AgentCommand) {
	output, err := a.executeCommand(ctx, command)
	ok := err == nil
	message := ""
	if err != nil {
		message = err.Error()
	}
	if !ok {
		output = ""
	}
	a.logger.Printf("executed command %s (%s) ok=%v", command.Type, command.ID, ok)
	result := AgentResultRequest{
		DeviceID:  a.cfg.DeviceID,
		CommandID: command.ID,
		OK:        ok,
		Output:    output,
		Error:     message,
	}
	if postErr := a.postResult(ctx, result); postErr != nil {
		a.logger.Printf("report command %s (%s) result: %v", command.Type, command.ID, postErr)
	}
	if ok && (command.Type == CommandAutoMode || command.Type == CommandSMSMode ||
		command.Type == CommandUSBNet || command.Type == CommandRebootModule ||
		command.Type == CommandProxySubscription || command.Type == CommandProxySubRefresh ||
		command.Type == CommandProxySubClear) {
		a.forceNetwork = true
	}
}

func (a *Agent) postResult(ctx context.Context, result AgentResultRequest) error {
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		request, requestErr := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.ServerURL+"/api/agent/result", bytes.NewReader(encoded))
		if requestErr != nil {
			return requestErr
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+a.cfg.AgentToken)
		if signErr := a.signAgentHTTPRequest(request, encoded); signErr != nil {
			return signErr
		}
		response, doErr := a.client.Do(request)
		if doErr != nil {
			lastErr = doErr
		} else {
			body, readErr := io.ReadAll(io.LimitReader(response.Body, agentMaxBody))
			_ = response.Body.Close()
			if readErr != nil {
				lastErr = readErr
			} else if response.StatusCode >= 200 && response.StatusCode < 300 {
				return nil
			} else if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
				return fmt.Errorf("cloud rejects agent token: %s", summarizeHTTPBody(body))
			} else {
				lastErr = fmt.Errorf("cloud result returned %s: %s", response.Status, summarizeHTTPBody(body))
			}
		}
		timer := time.NewTimer(time.Duration(attempt) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return lastErr
}

func (a *Agent) executeCommand(ctx context.Context, command AgentCommand) (string, error) {
	if err := ValidateCommand(command.Type, command.Args); err != nil {
		return "", err
	}
	commandCtx, cancel := context.WithTimeout(ctx, a.commandTimeout(command.Type))
	defer cancel()
	switch command.Type {
	case CommandAutoMode:
		return a.postLocal(commandCtx, "/api/network/auto", nil)
	case CommandSMSMode:
		return a.postLocal(commandCtx, "/api/network/usbnet", map[string]any{"mode": 0})
	case CommandUSBNet:
		mode, err := intArg(command.Args, "mode")
		if err != nil {
			return "", err
		}
		return a.postLocal(commandCtx, "/api/network/usbnet", map[string]any{"mode": mode})
	case CommandRebootModule:
		return a.postLocal(commandCtx, "/api/network/reboot-module", nil)
	case CommandRefreshSMS:
		return a.postLocal(commandCtx, "/api/sms/refresh", nil)
	case CommandClearModuleSMS:
		return a.postLocal(commandCtx, "/api/sms/clear-module", nil)
	case CommandNetworkCheck:
		return a.postLocal(commandCtx, "/api/network/check-4g", nil)
	case CommandAT:
		commandText, _ := command.Args["command"].(string)
		return a.postLocal(commandCtx, "/api/at", map[string]any{"command": commandText})
	case CommandSMSSend:
		phone, _ := command.Args["phone"].(string)
		message, _ := command.Args["message"].(string)
		return a.postLocal(commandCtx, "/api/sms/send", map[string]any{"phone": phone, "message": message})
	case CommandCallStatus:
		return a.doLocal(commandCtx, http.MethodGet, "/api/calls", nil)
	case CommandCallDial:
		number, _ := command.Args["number"].(string)
		return a.postLocal(commandCtx, "/api/calls/dial", map[string]any{"number": strings.TrimSpace(number)})
	case CommandCallAnswer:
		return a.postLocal(commandCtx, "/api/calls/answer", nil)
	case CommandCallHangup:
		return a.postLocal(commandCtx, "/api/calls/hangup", nil)
	case CommandESIMList:
		return a.doLocal(commandCtx, http.MethodGet, "/api/esim", nil)
	case CommandESIMDownload:
		payload := map[string]any{
			"smdp": strings.TrimSpace(stringArgValue(command.Args, "smdp")),
			"imei": strings.TrimSpace(stringArgValue(command.Args, "imei")),
		}
		for _, key := range []string{"matching_id", "confirmation_code", "aid"} {
			if value := strings.TrimSpace(stringArgValue(command.Args, key)); value != "" {
				payload[key] = value
			}
		}
		return a.postLocal(commandCtx, "/api/esim/download", payload)
	case CommandESIMDelete:
		payload := map[string]any{"iccid": strings.TrimSpace(stringArgValue(command.Args, "iccid"))}
		if aid := strings.TrimSpace(stringArgValue(command.Args, "aid")); aid != "" {
			payload["aid"] = aid
		}
		return a.doLocal(commandCtx, http.MethodDelete, "/api/esim/profile", payload)
	case CommandESIMSwitch:
		payload := map[string]any{"iccid": strings.TrimSpace(stringArgValue(command.Args, "iccid"))}
		if aid := strings.TrimSpace(stringArgValue(command.Args, "aid")); aid != "" {
			payload["aid"] = aid
		}
		return a.postLocal(commandCtx, "/api/esim/switch", payload)
	case CommandESIMRename:
		payload := map[string]any{
			"iccid": strings.TrimSpace(stringArgValue(command.Args, "iccid")),
			"name":  strings.TrimSpace(stringArgValue(command.Args, "name")),
		}
		if aid := strings.TrimSpace(stringArgValue(command.Args, "aid")); aid != "" {
			payload["aid"] = aid
		}
		return a.doLocal(commandCtx, http.MethodPatch, "/api/esim/profile", payload)
	case CommandProxyStatus:
		return a.doLocal(commandCtx, http.MethodGet, "/api/proxy/status", nil)
	case CommandProxyOn:
		return a.postLocal(commandCtx, "/api/proxy/on", nil)
	case CommandProxyOff:
		return a.postLocal(commandCtx, "/api/proxy/off", nil)
	case CommandProxySubscription:
		payload := map[string]any{"url": strings.TrimSpace(stringArgValue(command.Args, "url"))}
		if _, ok := command.Args["interval_minutes"]; ok {
			payload["interval_minutes"] = command.Args["interval_minutes"]
		}
		if value, ok := command.Args["auto_update"].(bool); ok {
			payload["auto_update"] = value
		}
		return a.postLocal(commandCtx, "/api/proxy/subscription", payload)
	case CommandProxySubRefresh:
		return a.postLocal(commandCtx, "/api/proxy/subscription/refresh", nil)
	case CommandProxySubClear:
		return a.doLocal(commandCtx, http.MethodDelete, "/api/proxy/subscription", nil)
	case CommandWiFiProbe:
		return a.postLocal(commandCtx, "/api/wifi/probe", nil)
	case CommandAutoTakeoverOn:
		return a.postLocal(commandCtx, "/api/auto-takeover", map[string]any{"enabled": true})
	case CommandAutoTakeoverOff:
		return a.postLocal(commandCtx, "/api/auto-takeover", map[string]any{"enabled": false})
	case CommandAutoTakeoverStatus:
		return a.doLocal(commandCtx, http.MethodGet, "/api/auto-takeover", nil)
	default:
		return "", fmt.Errorf("unsupported command %q", command.Type)
	}
}

func stringArgValue(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}
