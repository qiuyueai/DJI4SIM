package main

import (
	"crypto/ed25519"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"dji4sim/internal/license"
)

var currentLicenseGate *licenseGate

// licenseGate verifies the short-lived signed license written by the cloud
// agent. A nil gate means license enforcement is disabled (demo/development).
type licenseGate struct {
	mu            sync.Mutex
	licenseFile   string
	publicKeyFile string
	publicKey     ed25519.PublicKey
}

func defaultLicensePaths() (string, string) {
	if value := strings.TrimSpace(os.Getenv("DJI4SIM_LICENSE_FILE")); value != "" {
		keyFile := strings.TrimSpace(os.Getenv("DJI4SIM_LICENSE_PUBLIC_KEY_FILE"))
		return value, keyFile
	}
	if runtime.GOOS != "windows" {
		return "", ""
	}
	programData := strings.TrimSpace(os.Getenv("ProgramData"))
	if programData == "" {
		programData = `C:\ProgramData`
	}
	base := filepath.Join(programData, "DJI4SIM", "cloud")
	return filepath.Join(base, "license.json"), filepath.Join(base, "license-public.key")
}

func newLicenseGate(licenseFile, publicKeyFile string) *licenseGate {
	if strings.TrimSpace(licenseFile) == "" || strings.TrimSpace(publicKeyFile) == "" {
		return nil
	}
	gate := &licenseGate{
		licenseFile:   licenseFile,
		publicKeyFile: publicKeyFile,
	}
	if _, err := gate.loadPublicKey(); err != nil {
		log.Printf("license public key unavailable (%s): %v", publicKeyFile, err)
	}
	return gate
}

func (g *licenseGate) loadPublicKey() (ed25519.PublicKey, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.publicKey != nil {
		return g.publicKey, nil
	}
	data, err := os.ReadFile(g.publicKeyFile)
	if err != nil {
		return nil, err
	}
	key, err := license.ParsePublicKey(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, err
	}
	g.publicKey = key
	return key, nil
}

func (g *licenseGate) Status(now time.Time) (bool, license.Claims, string) {
	if g == nil {
		return true, license.Claims{}, ""
	}
	publicKey, err := g.loadPublicKey()
	if err != nil {
		return false, license.Claims{}, "license public key is unavailable"
	}
	data, err := os.ReadFile(g.licenseFile)
	if err != nil {
		return false, license.Claims{}, "license file is missing"
	}
	var stored license.StoredLicense
	if err := json.Unmarshal(data, &stored); err != nil {
		return false, license.Claims{}, "license file is invalid"
	}
	if strings.TrimSpace(stored.Token) == "" {
		return false, license.Claims{}, "license token is missing"
	}
	claims, err := license.VerifyToken(publicKey, stored.Token, now)
	if err != nil {
		return false, license.Claims{}, err.Error()
	}
	if stored.DeviceCode != "" && !strings.EqualFold(strings.TrimSpace(stored.DeviceCode), claims.DeviceCode) {
		return false, license.Claims{}, "license is for a different device code"
	}
	return true, claims, ""
}

func (g *licenseGate) Middleware(next http.Handler) http.Handler {
	if g == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || licensePublicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if authorized, _, _ := g.Status(time.Now()); !authorized {
			writeError(w, http.StatusForbidden, "device is not licensed; only internet functions are available")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func licensePublicPath(path string) bool {
	switch path {
	case "/api/health",
		"/api/status",
		"/api/network",
		"/api/network/traffic",
		"/api/network/check-4g",
		"/api/network/check-proxy",
		"/api/license":
		return true
	default:
		return false
	}
}

func (a *app) licenseStatus(w http.ResponseWriter, _ *http.Request) {
	now := time.Now()
	status := map[string]any{
		"authorized": false,
	}
	if a.demo {
		status["authorized"] = true
		status["reason"] = "demo mode"
		writeJSON(w, http.StatusOK, status)
		return
	}
	if currentLicenseGate == nil {
		status["authorized"] = true
		status["reason"] = "license enforcement disabled"
		writeJSON(w, http.StatusOK, status)
		return
	}
	authorized, claims, reason := currentLicenseGate.Status(now)
	status["authorized"] = authorized
	if authorized {
		status["device_code"] = claims.DeviceCode
		status["license_id"] = claims.LicenseID
		status["issued_at"] = claims.IssuedAt
		status["expires_at"] = claims.ExpiresAt
		status["features"] = claims.Features
	} else if reason != "" {
		status["reason"] = reason
	}
	writeJSON(w, http.StatusOK, status)
}
