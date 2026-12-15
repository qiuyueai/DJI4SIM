package cloud

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"dji4sim/internal/license"
)

const (
	defaultAdminUser          = "admin"
	defaultSessionTTLMinutes  = 720
	defaultOfflineAfterSecond = 20
	defaultPasswordIterations = 210000
	defaultLicenseLeaseSecond = 300
)

type ServerConfig struct {
	Listen                  string `json:"listen"`
	DataDir                 string `json:"data_dir"`
	AdminUser               string `json:"admin_user"`
	AdminPasswordSalt       string `json:"admin_password_salt"`
	AdminPasswordHash       string `json:"admin_password_hash"`
	AdminPasswordIterations int    `json:"admin_password_iterations"`
	AgentToken              string `json:"agent_token"`
	LicensePrivateKey       string `json:"license_private_key,omitempty"`
	LicensePublicKey        string `json:"license_public_key,omitempty"`
	LicenseLeaseSeconds     int    `json:"license_lease_seconds,omitempty"`
	SessionTTLMinutes       int    `json:"session_ttl_minutes"`
	OfflineAfterSeconds     int    `json:"offline_after_seconds"`
	SecureCookies           bool   `json:"secure_cookies"`
	AllowLegacyAgent        bool   `json:"allow_legacy_agent"`
	TLSCert                 string `json:"tls_cert,omitempty"`
	TLSKey                  string `json:"tls_key,omitempty"`
	LogFile                 string `json:"log_file,omitempty"`
}

type AgentConfig struct {
	ServerURL                string `json:"server_url"`
	AgentToken               string `json:"agent_token"`
	DeviceID                 string `json:"device_id"`
	DeviceName               string `json:"device_name"`
	LocalBaseURL             string `json:"local_base_url"`
	PollIntervalSeconds      int    `json:"poll_interval_seconds"`
	TelemetryIntervalSeconds int    `json:"telemetry_interval_seconds"`
	RequestTimeoutSeconds    int    `json:"request_timeout_seconds"`
	LicenseFile              string `json:"license_file,omitempty"`
	AgentKeyFile             string `json:"agent_key_file,omitempty"`
	LicenseRecheckSeconds    int    `json:"license_recheck_seconds"`
	LogFile                  string `json:"log_file,omitempty"`
}

func randomHex(byteCount int) (string, error) {
	buf := make([]byte, byteCount)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// GeneratePassword returns a random bootstrap administrator password.
func GeneratePassword() (string, error) {
	return randomHex(16)
}

// SetAdminPassword hashes a new administrator password in cfg.
func SetAdminPassword(cfg *ServerConfig, password string) error {
	if len(password) < 12 {
		return errors.New("admin password must be at least 12 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	iterations := defaultPasswordIterations
	hash, err := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	if err != nil {
		return err
	}
	cfg.AdminPasswordSalt = base64.StdEncoding.EncodeToString(salt)
	cfg.AdminPasswordHash = base64.StdEncoding.EncodeToString(hash)
	cfg.AdminPasswordIterations = iterations
	return nil
}

func verifyAdminPassword(cfg ServerConfig, password string) bool {
	salt, err := base64.StdEncoding.DecodeString(cfg.AdminPasswordSalt)
	if err != nil {
		return false
	}
	expected, err := base64.StdEncoding.DecodeString(cfg.AdminPasswordHash)
	if err != nil {
		return false
	}
	iterations := cfg.AdminPasswordIterations
	if iterations <= 0 {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func normalizeServerConfig(cfg *ServerConfig) {
	if cfg.AdminUser == "" {
		cfg.AdminUser = defaultAdminUser
	}
	if cfg.SessionTTLMinutes <= 0 {
		cfg.SessionTTLMinutes = defaultSessionTTLMinutes
	}
	if cfg.OfflineAfterSeconds <= 0 {
		cfg.OfflineAfterSeconds = defaultOfflineAfterSecond
	}
	if cfg.AdminPasswordIterations <= 0 {
		cfg.AdminPasswordIterations = defaultPasswordIterations
	}
	if cfg.LicenseLeaseSeconds <= 0 {
		cfg.LicenseLeaseSeconds = defaultLicenseLeaseSecond
	}
}

// GenerateServerConfig creates a config with a generated administrator
// password and agent token. The plaintext password is also returned so the
// caller can print it exactly once.
func GenerateServerConfig(listen, dataDir, adminUser, logFile string) (ServerConfig, string, error) {
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	if dataDir == "" {
		return ServerConfig{}, "", errors.New("data_dir is required")
	}
	absData, err := filepath.Abs(dataDir)
	if err != nil {
		return ServerConfig{}, "", err
	}
	if adminUser == "" {
		adminUser = defaultAdminUser
	}
	password, err := GeneratePassword()
	if err != nil {
		return ServerConfig{}, "", err
	}
	agentToken, err := randomHex(32)
	if err != nil {
		return ServerConfig{}, "", err
	}
	privateKey, publicKey, err := license.GenerateKeyPair()
	if err != nil {
		return ServerConfig{}, "", err
	}
	cfg := ServerConfig{
		Listen:              listen,
		DataDir:             absData,
		AdminUser:           adminUser,
		AgentToken:          agentToken,
		LicensePrivateKey:   privateKey,
		LicensePublicKey:    publicKey,
		LicenseLeaseSeconds: defaultLicenseLeaseSecond,
		SessionTTLMinutes:   defaultSessionTTLMinutes,
		OfflineAfterSeconds: defaultOfflineAfterSecond,
		SecureCookies:       true,
		LogFile:             logFile,
	}
	if cfg.LogFile == "" {
		cfg.LogFile = filepath.Join(absData, "cloud.log")
	}
	if err := SetAdminPassword(&cfg, password); err != nil {
		return ServerConfig{}, "", err
	}
	normalizeServerConfig(&cfg)
	return cfg, password, nil
}

func LoadServerConfig(path string) (ServerConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ServerConfig{}, fmt.Errorf("read server config: %w", err)
	}
	var cfg ServerConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ServerConfig{}, fmt.Errorf("parse server config: %w", err)
	}
	normalizeServerConfig(&cfg)
	return cfg, nil
}

func ValidateServerConfig(cfg ServerConfig) error {
	if cfg.Listen == "" {
		return errors.New("listen address is required")
	}
	if cfg.DataDir == "" {
		return errors.New("data_dir is required")
	}
	if cfg.AdminUser == "" || cfg.AdminPasswordHash == "" || cfg.AdminPasswordSalt == "" {
		return errors.New("admin credentials are not configured")
	}
	if cfg.AgentToken == "" {
		return errors.New("agent_token is required")
	}
	if cfg.LicensePrivateKey == "" || cfg.LicensePublicKey == "" {
		return errors.New("license signing keys are not configured")
	}
	if (cfg.TLSCert == "") != (cfg.TLSKey == "") {
		return errors.New("tls_cert and tls_key must be set together")
	}
	return nil
}

// EnsureLicenseKeys initializes signing keys for configs created before
// authorization support was added. It reports whether a key pair was created.
func EnsureLicenseKeys(cfg *ServerConfig) (bool, error) {
	if cfg.LicensePrivateKey != "" && cfg.LicensePublicKey != "" {
		if _, err := license.ParsePrivateKey(cfg.LicensePrivateKey); err != nil {
			return false, err
		}
		if _, err := license.ParsePublicKey(cfg.LicensePublicKey); err != nil {
			return false, err
		}
		return false, nil
	}
	privateKey, publicKey, err := license.GenerateKeyPair()
	if err != nil {
		return false, err
	}
	cfg.LicensePrivateKey = privateKey
	cfg.LicensePublicKey = publicKey
	return true, nil
}

func SaveServerConfig(path string, cfg ServerConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func normalizeAgentConfig(cfg *AgentConfig) {
	if cfg.LocalBaseURL == "" {
		cfg.LocalBaseURL = "http://127.0.0.1:7575"
	}
	if cfg.PollIntervalSeconds <= 0 {
		cfg.PollIntervalSeconds = 5
	}
	if cfg.TelemetryIntervalSeconds <= 0 {
		cfg.TelemetryIntervalSeconds = 30
	}
	if cfg.RequestTimeoutSeconds <= 0 {
		cfg.RequestTimeoutSeconds = 30
	}
	if cfg.LicenseFile == "" {
		if programData := os.Getenv("ProgramData"); programData != "" {
			cfg.LicenseFile = filepath.Join(programData, "DJI4SIM", "cloud", "license.json")
		} else {
			cfg.LicenseFile = filepath.Join("/var/lib/dji4sim", "license.json")
		}
	}
	if cfg.AgentKeyFile == "" {
		cfg.AgentKeyFile = filepath.Join(filepath.Dir(cfg.LicenseFile), "agent.key")
	}
	if cfg.LicenseRecheckSeconds <= 0 {
		cfg.LicenseRecheckSeconds = 30
	}
}

func LoadAgentConfig(path string) (AgentConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return AgentConfig{}, fmt.Errorf("read agent config: %w", err)
	}
	var cfg AgentConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return AgentConfig{}, fmt.Errorf("parse agent config: %w", err)
	}
	normalizeAgentConfig(&cfg)
	if cfg.ServerURL == "" {
		return AgentConfig{}, errors.New("agent config is missing server_url")
	}
	if cfg.AgentToken == "" {
		return AgentConfig{}, errors.New("agent config is missing agent_token")
	}
	if err := ValidateDeviceID(cfg.DeviceID); err != nil {
		return AgentConfig{}, err
	}
	return cfg, nil
}

func SaveAgentConfig(path string, cfg AgentConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func GenerateAgentToken() (string, error) {
	return randomHex(32)
}
