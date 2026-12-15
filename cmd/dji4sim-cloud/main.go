package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"

	"dji4sim/internal/cloud"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "init":
		err = runInit(os.Args[2:])
	case "serve":
		err = runServe(os.Args[2:])
	case "passwd":
		err = runPasswd(os.Args[2:])
	case "agent-config":
		err = runAgentConfig(os.Args[2:])
	case "version":
		fmt.Println(cloud.Version)
	case "public-key":
		err = runPublicKey(os.Args[2:])
	default:
		printUsage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `Usage:
  dji4sim-cloud init -config <server.json> [-listen 127.0.0.1:8080] [-data-dir <dir>]
  dji4sim-cloud serve -config <server.json>
  dji4sim-cloud passwd -config <server.json> [-password <new-password>]
  dji4sim-cloud agent-config -config <server.json> -out <agent.json> -server-url <url> -device-id <id>
  dji4sim-cloud public-key -config <server.json> [-out <public-key-file>]
  dji4sim-cloud version`)
}

type bootstrapCredentials struct {
	AdminUser     string `json:"admin_user"`
	AdminPassword string `json:"admin_password"`
	AgentToken    string `json:"agent_token"`
	Listen        string `json:"listen"`
	ConsoleURL    string `json:"console_url"`
}

func runInit(args []string) error {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	configPath := flags.String("config", "", "server config file")
	listen := flags.String("listen", "127.0.0.1:8080", "HTTP listen address")
	dataDir := flags.String("data-dir", "", "data directory (defaults next to config)")
	adminUser := flags.String("admin-user", "admin", "administrator username")
	logFile := flags.String("log-file", "", "log file path")
	tlsCert := flags.String("tls-cert", "", "TLS certificate file")
	tlsKey := flags.String("tls-key", "", "TLS private key file")
	secureCookies := flags.Bool("secure-cookies", true, "mark session cookies Secure (use behind HTTPS; disable only for local HTTP testing)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *configPath == "" {
		return errors.New("-config is required")
	}
	configAbs, err := filepath.Abs(*configPath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(configAbs); err == nil {
		return fmt.Errorf("config already exists: %s", configAbs)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, _, err := net.SplitHostPort(*listen); err != nil {
		return fmt.Errorf("invalid -listen address: %w", err)
	}
	if *dataDir == "" {
		*dataDir = filepath.Join(filepath.Dir(configAbs), "data")
	}
	config, password, err := cloud.GenerateServerConfig(*listen, *dataDir, *adminUser, *logFile)
	if err != nil {
		return err
	}
	config.TLSCert = *tlsCert
	config.TLSKey = *tlsKey
	config.SecureCookies = *secureCookies
	if config.TLSCert != "" {
		config.SecureCookies = true
	}
	if err := cloud.ValidateServerConfig(config); err != nil {
		return err
	}
	if err := cloud.SaveServerConfig(configAbs, config); err != nil {
		return err
	}
	bootstrap := bootstrapCredentials{
		AdminUser:     config.AdminUser,
		AdminPassword: password,
		AgentToken:    config.AgentToken,
		Listen:        config.Listen,
		ConsoleURL:    consoleURL(config.Listen, config.TLSCert != ""),
	}
	bootstrapPath := filepath.Join(config.DataDir, "bootstrap.json")
	if err := writeJSONFile(bootstrapPath, bootstrap, 0600); err != nil {
		return err
	}
	publicKeyPath := filepath.Join(config.DataDir, "license-public.key")
	if err := os.WriteFile(publicKeyPath, []byte(config.LicensePublicKey+"\n"), 0644); err != nil {
		return err
	}
	fmt.Println("DJI4SIM Cloud initialized")
	fmt.Println("config:   ", configAbs)
	fmt.Println("data dir: ", config.DataDir)
	fmt.Println("listen:   ", config.Listen)
	fmt.Println("admin:    ", config.AdminUser)
	fmt.Println("password: ", password)
	fmt.Println("bootstrap:", bootstrapPath)
	fmt.Println("license key:", publicKeyPath)
	fmt.Println("Keep bootstrap.json restricted and delete it after storing the password.")
	return nil
}

func runServe(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	configPath := flags.String("config", "", "server config file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *configPath == "" {
		return errors.New("-config is required")
	}
	config, err := cloud.LoadServerConfig(*configPath)
	if err != nil {
		return err
	}
	generatedKeys, err := cloud.EnsureLicenseKeys(&config)
	if err != nil {
		return err
	}
	if generatedKeys {
		if err := cloud.SaveServerConfig(*configPath, config); err != nil {
			return err
		}
		log.Printf("generated license signing keys; saved updated server config")
	}
	logFile, err := cloud.SetupLogger(config.LogFile, "[cloud] ")
	if err != nil {
		return err
	}
	if logFile != nil {
		defer logFile.Close()
	}
	server, err := cloud.NewServer(config, log.Default())
	if err != nil {
		return err
	}
	log.Printf("config=%s data=%s tls=%v secure_cookies=%v",
		*configPath, config.DataDir, config.TLSCert != "", config.SecureCookies)
	return server.Serve()
}

func runPasswd(args []string) error {
	flags := flag.NewFlagSet("passwd", flag.ContinueOnError)
	configPath := flags.String("config", "", "server config file")
	password := flags.String("password", "", "new administrator password")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *configPath == "" {
		return errors.New("-config is required")
	}
	config, err := cloud.LoadServerConfig(*configPath)
	if err != nil {
		return err
	}
	generated := false
	if *password == "" {
		*password, err = cloud.GeneratePassword()
		if err != nil {
			return err
		}
		generated = true
	}
	if err := cloud.SetAdminPassword(&config, *password); err != nil {
		return err
	}
	if err := cloud.SaveServerConfig(*configPath, config); err != nil {
		return err
	}
	if generated {
		fmt.Println("new administrator password:", *password)
	}
	fmt.Println("config updated:", *configPath)
	fmt.Println("Restart the cloud server to apply the new password and invalidate existing sessions.")
	return nil
}

func runAgentConfig(args []string) error {
	flags := flag.NewFlagSet("agent-config", flag.ContinueOnError)
	configPath := flags.String("config", "", "cloud server config file")
	outPath := flags.String("out", "", "agent config output path")
	serverURL := flags.String("server-url", "", "URL the agent should use to reach the cloud server")
	deviceID := flags.String("device-id", "", "unique device id")
	deviceName := flags.String("device-name", "", "display name of the device")
	localBaseURL := flags.String("local-base-url", "http://127.0.0.1:7575", "local DJI4SIM base URL")
	pollSeconds := flags.Int("poll-seconds", 5, "cloud command poll interval")
	telemetrySeconds := flags.Int("telemetry-seconds", 30, "telemetry upload interval")
	licenseFile := flags.String("license-file", "", "optional license state file; empty uses the device OS default")
	agentKeyFile := flags.String("agent-key-file", "", "optional agent signing key file; empty derives it next to license-file")
	licenseRecheckSeconds := flags.Int("license-recheck-seconds", 30, "license handshake recheck interval")
	logFile := flags.String("log-file", "", "agent log file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *configPath == "" || *outPath == "" || *serverURL == "" || *deviceID == "" {
		return errors.New("-config, -out, -server-url and -device-id are required")
	}
	if err := cloud.ValidateDeviceID(*deviceID); err != nil {
		return err
	}
	if *deviceName == "" {
		*deviceName = *deviceID
	}
	serverConfig, err := cloud.LoadServerConfig(*configPath)
	if err != nil {
		return err
	}
	outAbs, err := filepath.Abs(*outPath)
	if err != nil {
		return err
	}
	if *logFile == "" {
		*logFile = filepath.Join(filepath.Dir(outAbs), "agent.log")
	}
	agentConfig := cloud.AgentConfig{
		ServerURL:                *serverURL,
		AgentToken:               serverConfig.AgentToken,
		DeviceID:                 *deviceID,
		DeviceName:               *deviceName,
		LocalBaseURL:             *localBaseURL,
		PollIntervalSeconds:      *pollSeconds,
		TelemetryIntervalSeconds: *telemetrySeconds,
		LicenseFile:              *licenseFile,
		AgentKeyFile:             *agentKeyFile,
		LicenseRecheckSeconds:    *licenseRecheckSeconds,
		LogFile:                  *logFile,
	}
	if err := cloud.SaveAgentConfig(outAbs, agentConfig); err != nil {
		return err
	}
	fmt.Println("agent config:", outAbs)
	fmt.Println("device id:   ", *deviceID)
	fmt.Println("server URL:  ", *serverURL)
	return nil
}

func runPublicKey(args []string) error {
	flags := flag.NewFlagSet("public-key", flag.ContinueOnError)
	configPath := flags.String("config", "", "server config file")
	outPath := flags.String("out", "", "optional public key output file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *configPath == "" {
		return errors.New("-config is required")
	}
	config, err := cloud.LoadServerConfig(*configPath)
	if err != nil {
		return err
	}
	generatedKeys, err := cloud.EnsureLicenseKeys(&config)
	if err != nil {
		return err
	}
	if generatedKeys {
		if err := cloud.SaveServerConfig(*configPath, config); err != nil {
			return err
		}
	}
	if *outPath != "" {
		if err := os.WriteFile(*outPath, []byte(config.LicensePublicKey+"\n"), 0644); err != nil {
			return err
		}
		fmt.Println("public key written:", *outPath)
	}
	fmt.Println(config.LicensePublicKey)
	return nil
}

func consoleURL(listen string, tls bool) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	scheme := "http"
	if tls {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(strings.TrimSpace(host), port)
}

func writeJSONFile(path string, value any, mode os.FileMode) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, mode)
}
