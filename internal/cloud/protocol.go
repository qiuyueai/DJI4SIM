// Package cloud implements the DJI4SIM cloud management server and the
// outbound device agent protocol.
package cloud

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const Version = "1.1.0"

const (
	CommandAutoMode           = "auto_mode"
	CommandSMSMode            = "sms_mode"
	CommandUSBNet             = "usbnet"
	CommandRebootModule       = "reboot_module"
	CommandRefreshSMS         = "refresh_sms"
	CommandClearModuleSMS     = "clear_module_sms"
	CommandNetworkCheck       = "network_check"
	CommandAT                 = "at"
	CommandSMSSend            = "sms_send"
	CommandCallStatus         = "call_status"
	CommandCallDial           = "call_dial"
	CommandCallAnswer         = "call_answer"
	CommandCallHangup         = "call_hangup"
	CommandESIMList           = "esim_list"
	CommandESIMDownload       = "esim_download"
	CommandESIMDelete         = "esim_delete"
	CommandESIMSwitch         = "esim_switch"
	CommandESIMRename         = "esim_rename"
	CommandProxyStatus        = "proxy_status"
	CommandProxyOn            = "proxy_on"
	CommandProxyOff           = "proxy_off"
	CommandProxySubscription  = "proxy_subscription"
	CommandProxySubRefresh    = "proxy_subscription_refresh"
	CommandProxySubClear      = "proxy_subscription_clear"
	CommandWiFiProbe          = "wifi_probe"
	CommandAutoTakeoverOn     = "auto_takeover_on"
	CommandAutoTakeoverOff    = "auto_takeover_off"
	CommandAutoTakeoverStatus = "auto_takeover_status"
)

var deviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
var deviceCodePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{3,63}$`)
var callNumberPattern = regexp.MustCompile(`^[+]?[0-9]{1,32}$`)
var imeiPattern = regexp.MustCompile(`^[0-9]{15}$`)
var esimIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)
var hexIdentifierPattern = regexp.MustCompile(`^[A-Fa-f0-9]{1,64}$`)

// ValidateDeviceID validates an agent-supplied device identifier.
func ValidateDeviceID(id string) error {
	if !deviceIDPattern.MatchString(id) {
		return errors.New("device_id must be 1-64 characters of letters, digits, '.', '_', ':' or '-'")
	}
	return nil
}

func NormalizeDeviceCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func ValidateDeviceCode(code string) error {
	normalized := NormalizeDeviceCode(code)
	if !deviceCodePattern.MatchString(normalized) {
		return errors.New("device code must be 4-64 characters of letters, digits, '.', '_', ':' or '-'")
	}
	return nil
}

// ValidateCommand checks a command type and its arguments before it is
// accepted by the server. The agent validates again before execution.
func ValidateCommand(kind string, args map[string]any) error {
	if args == nil {
		args = map[string]any{}
	}
	switch kind {
	case CommandAutoMode, CommandSMSMode, CommandRebootModule, CommandRefreshSMS,
		CommandClearModuleSMS, CommandNetworkCheck, CommandCallStatus,
		CommandCallAnswer, CommandCallHangup, CommandESIMList,
		CommandProxyStatus, CommandProxyOn, CommandProxyOff, CommandWiFiProbe,
		CommandAutoTakeoverOn, CommandAutoTakeoverOff, CommandAutoTakeoverStatus:
		if len(args) != 0 {
			return fmt.Errorf("%s does not take arguments", kind)
		}
		return nil
	case CommandProxySubscription:
		urlValue, err := requiredStringArg(args, "url", 2048)
		if err != nil {
			return err
		}
		if err := validateSubscriptionURL(urlValue); err != nil {
			return err
		}
		for k := range args {
			if k == "url" || k == "interval_minutes" || k == "auto_update" {
				continue
			}
			return fmt.Errorf("proxy_subscription unknown argument %q", k)
		}
		if _, exists := args["interval_minutes"]; exists {
			interval, err := intArg(args, "interval_minutes")
			if err != nil {
				return err
			}
			if interval < 1 || interval > 1440 {
				return errors.New("interval_minutes must be between 1 and 1440")
			}
		}
		if _, exists := args["auto_update"]; exists {
			if _, ok := args["auto_update"].(bool); !ok {
				return errors.New("auto_update must be a boolean")
			}
		}
		return nil
	case CommandProxySubRefresh, CommandProxySubClear:
		if len(args) != 0 {
			return fmt.Errorf("%s does not take arguments", kind)
		}
		return nil
	case CommandCallDial:
		number, err := requiredStringArg(args, "number", 64)
		if err != nil {
			return err
		}
		if err := validateCallNumber(number); err != nil {
			return err
		}
		return nil
	case CommandESIMDownload:
		if _, err := requiredStringArg(args, "smdp", 255); err != nil {
			return err
		}
		imei, err := requiredStringArg(args, "imei", 15)
		if err != nil {
			return err
		}
		if !imeiPattern.MatchString(imei) {
			return errors.New("imei must contain exactly 15 digits")
		}
		for _, key := range []string{"matching_id", "confirmation_code"} {
			if _, err := optionalStringArg(args, key, 255); err != nil {
				return err
			}
		}
		if _, err := optionalESIMAID(args); err != nil {
			return err
		}
		return nil
	case CommandESIMDelete, CommandESIMSwitch:
		iccid, err := requiredStringArg(args, "iccid", 64)
		if err != nil {
			return err
		}
		if !esimIdentifierPattern.MatchString(iccid) {
			return errors.New("iccid must contain 1-64 letters or digits")
		}
		if _, err := optionalESIMAID(args); err != nil {
			return err
		}
		return nil
	case CommandESIMRename:
		iccid, err := requiredStringArg(args, "iccid", 64)
		if err != nil {
			return err
		}
		if !esimIdentifierPattern.MatchString(iccid) {
			return errors.New("iccid must contain 1-64 letters or digits")
		}
		if _, err := requiredStringArg(args, "name", 128); err != nil {
			return err
		}
		if _, err := optionalESIMAID(args); err != nil {
			return err
		}
		return nil
	case CommandUSBNet:
		mode, err := intArg(args, "mode")
		if err != nil {
			return err
		}
		if mode < 0 || mode > 3 {
			return errors.New("usbnet mode must be between 0 and 3")
		}
		return nil
	case CommandAT:
		command, err := stringArg(args, "command")
		if err != nil {
			return err
		}
		command = strings.TrimSpace(command)
		if command == "" || utf8.RuneCountInString(command) > 512 {
			return errors.New("AT command must contain 1-512 characters")
		}
		return nil
	case CommandSMSSend:
		phone, err := stringArg(args, "phone")
		if err != nil {
			return err
		}
		message, err := stringArg(args, "message")
		if err != nil {
			return err
		}
		if strings.TrimSpace(phone) == "" || utf8.RuneCountInString(phone) > 40 {
			return errors.New("phone must contain 1-40 characters")
		}
		if strings.TrimSpace(message) == "" || utf8.RuneCountInString(message) > 1000 {
			return errors.New("message must contain 1-1000 characters")
		}
		return nil
	default:
		return fmt.Errorf("unsupported command type %q", kind)
	}
}

func stringArg(args map[string]any, key string) (string, error) {
	value, ok := args[key]
	if !ok {
		return "", fmt.Errorf("missing argument %q", key)
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("argument %q must be a string", key)
	}
	return text, nil
}

func requiredStringArg(args map[string]any, key string, maxRunes int) (string, error) {
	value, err := stringArg(args, key)
	if err != nil {
		return "", err
	}
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > maxRunes {
		return "", fmt.Errorf("%s must contain 1-%d characters", key, maxRunes)
	}
	return value, nil
}

func optionalStringArg(args map[string]any, key string, maxRunes int) (string, error) {
	value, ok := args[key]
	if !ok || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("argument %q must be a string", key)
	}
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > maxRunes {
		return "", fmt.Errorf("%s must be at most %d characters", key, maxRunes)
	}
	return text, nil
}

func optionalESIMAID(args map[string]any) (string, error) {
	aid, err := optionalStringArg(args, "aid", 64)
	if err != nil {
		return "", err
	}
	if aid != "" && !hexIdentifierPattern.MatchString(aid) {
		return "", errors.New("aid must be 1-64 hexadecimal characters")
	}
	return aid, nil
}

func validateCallNumber(raw string) error {
	value := strings.TrimSpace(raw)
	value = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", "\t", "").Replace(value)
	if value == "" {
		return errors.New("phone number is required")
	}
	if !callNumberPattern.MatchString(value) {
		return errors.New("phone number may contain digits and an optional leading +")
	}
	return nil
}

func validateSubscriptionURL(raw string) error {
	urlValue := strings.TrimSpace(raw)
	if urlValue == "" || len(urlValue) > 2048 {
		return errors.New("url must contain 1-2048 characters")
	}
	parsed, err := url.Parse(urlValue)
	if err != nil {
		return errors.New("url is not a valid URL")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return errors.New("url must use http or https")
	}
	if parsed.Host == "" {
		return errors.New("url must include a host")
	}
	if parsed.User != nil {
		return errors.New("url must not embed credentials; use a query token")
	}
	return nil
}

func intArg(args map[string]any, key string) (int, error) {
	value, ok := args[key]
	if !ok {
		return 0, fmt.Errorf("missing argument %q", key)
	}
	switch number := value.(type) {
	case float64:
		if math.Trunc(number) != number {
			return 0, fmt.Errorf("argument %q must be an integer", key)
		}
		return int(number), nil
	case json.Number:
		parsed, err := number.Int64()
		if err != nil {
			return 0, fmt.Errorf("argument %q must be an integer", key)
		}
		return int(parsed), nil
	case int:
		return number, nil
	case int64:
		return int(number), nil
	default:
		return 0, fmt.Errorf("argument %q must be an integer", key)
	}
}

// AgentCommand is the subset of a queued command sent to an agent.
type AgentCommand struct {
	ID   string         `json:"id"`
	Type string         `json:"type"`
	Args map[string]any `json:"args,omitempty"`
}

type AgentPollRequest struct {
	DeviceID     string          `json:"device_id"`
	Name         string          `json:"name,omitempty"`
	AgentVersion string          `json:"agent_version,omitempty"`
	Telemetry    json.RawMessage `json:"telemetry,omitempty"`
}

type AgentPollResponse struct {
	Commands []AgentCommand `json:"commands"`
}

type AgentResultRequest struct {
	DeviceID  string `json:"device_id"`
	CommandID string `json:"command_id"`
	OK        bool   `json:"ok"`
	Output    string `json:"output,omitempty"`
	Error     string `json:"error,omitempty"`
}

type AgentHandshakeRequest struct {
	DeviceID       string `json:"device_id"`
	DeviceCode     string `json:"device_code"`
	DeviceName     string `json:"device_name,omitempty"`
	AgentVersion   string `json:"agent_version,omitempty"`
	AgentPublicKey string `json:"agent_public_key,omitempty"`
	Timestamp      int64  `json:"timestamp,omitempty"`
	Nonce          string `json:"nonce,omitempty"`
	Signature      string `json:"signature,omitempty"`
}

type AgentHandshakeResponse struct {
	Authorized bool      `json:"authorized"`
	LicenseID  string    `json:"license_id,omitempty"`
	DeviceCode string    `json:"device_code,omitempty"`
	Token      string    `json:"token,omitempty"`
	IssuedAt   time.Time `json:"issued_at,omitempty"`
	ExpiresAt  time.Time `json:"expires_at,omitempty"`
}
