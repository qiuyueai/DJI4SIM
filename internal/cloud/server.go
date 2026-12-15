package cloud

import (
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"dji4sim/internal/license"
)

const (
	maxTelemetryBody = 1 << 20
	maxCommandBody   = 64 << 10
	maxAgentOutput   = 128 << 10
	maxDeviceName    = 128
	maxAgentVersion  = 64
)

type Server struct {
	cfg               ServerConfig
	store             *Store
	sessions          *sessionManager
	limiter           *loginLimiter
	logger            *log.Logger
	handler           http.Handler
	licensePrivateKey ed25519.PrivateKey
	agentNonces       *agentNonceCache
}

type deviceSummary struct {
	ID                  string           `json:"id"`
	Name                string           `json:"name,omitempty"`
	Online              bool             `json:"online"`
	LastSeen            time.Time        `json:"last_seen"`
	AgentVersion        string           `json:"agent_version,omitempty"`
	DeviceCode          string           `json:"device_code,omitempty"`
	PhoneNumber         string           `json:"phone_number,omitempty"`
	Authorized          bool             `json:"authorized"`
	AuthorizationReason string           `json:"authorization_reason,omitempty"`
	LicenseExpiresAt    *time.Time       `json:"license_expires_at,omitempty"`
	LastHandshakeAt     *time.Time       `json:"last_handshake_at,omitempty"`
	AgentKeyBound       bool             `json:"agent_key_bound"`
	AgentKeyFingerprint string           `json:"agent_key_fingerprint,omitempty"`
	Summary             telemetrySummary `json:"summary"`
}

type deviceDetail struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name,omitempty"`
	Online              bool            `json:"online"`
	LastSeen            time.Time       `json:"last_seen"`
	AgentVersion        string          `json:"agent_version,omitempty"`
	DeviceCode          string          `json:"device_code,omitempty"`
	PhoneNumber         string          `json:"phone_number,omitempty"`
	Authorized          bool            `json:"authorized"`
	AuthorizationReason string          `json:"authorization_reason,omitempty"`
	LicenseExpiresAt    *time.Time      `json:"license_expires_at,omitempty"`
	LastHandshakeAt     *time.Time      `json:"last_handshake_at,omitempty"`
	AgentKeyBound       bool            `json:"agent_key_bound"`
	AgentKeyFingerprint string          `json:"agent_key_fingerprint,omitempty"`
	Telemetry           json.RawMessage `json:"telemetry"`
	Commands            []*Command      `json:"commands"`
}

type telemetrySummary struct {
	CollectedAt           string            `json:"collected_at,omitempty"`
	HealthOK              *bool             `json:"health_ok,omitempty"`
	Operator              string            `json:"operator,omitempty"`
	PhoneNumber           string            `json:"phone_number,omitempty"`
	SignalDBM             *int              `json:"signal_dbm,omitempty"`
	NetworkMode           string            `json:"network_mode,omitempty"`
	USBnetMode            *int              `json:"usbnet_mode,omitempty"`
	SMSCount              *int              `json:"sms_count,omitempty"`
	TrafficTotalBytes     *int64            `json:"traffic_total_bytes,omitempty"`
	DefaultRouteInterface string            `json:"default_route_interface,omitempty"`
	DefaultRouteGateway   string            `json:"default_route_gateway,omitempty"`
	LocalError            string            `json:"local_error,omitempty"`
	Errors                map[string]string `json:"errors,omitempty"`
}

type telemetryShape struct {
	CollectedAt string `json:"collected_at"`
	Health      struct {
		OK *bool `json:"ok"`
	} `json:"health"`
	Status struct {
		Operator    string `json:"operator"`
		PhoneNumber string `json:"phone_number"`
		SignalDBM   *int   `json:"signal_dbm"`
		NetworkMode string `json:"network_mode"`
		USBnetMode  *int   `json:"usbnet_mode"`
	} `json:"status"`
	Network struct {
		USBnetMode   json.RawMessage `json:"usbnet_mode"`
		DefaultRoute struct {
			Interface string `json:"interface"`
			Gateway   string `json:"gateway"`
		} `json:"default_route"`
	} `json:"network"`
	SMSStatus struct {
		Count *int `json:"count"`
	} `json:"sms_status"`
	Traffic struct {
		SessionTotalBytes *int64 `json:"session_total_bytes"`
	} `json:"traffic"`
	LocalError string            `json:"local_error"`
	Errors     map[string]string `json:"errors"`
}

func NewServer(cfg ServerConfig, logger *log.Logger) (*Server, error) {
	if err := ValidateServerConfig(cfg); err != nil {
		return nil, err
	}
	normalizeServerConfig(&cfg)
	if logger == nil {
		logger = log.Default()
	}
	if cfg.TLSCert != "" {
		cfg.SecureCookies = true
	}
	store, err := NewStore(filepath.Join(cfg.DataDir, "state.json"))
	if err != nil {
		return nil, err
	}
	privateKey, err := license.ParsePrivateKey(cfg.LicensePrivateKey)
	if err != nil {
		return nil, fmt.Errorf("parse license private key: %w", err)
	}
	if _, err := license.ParsePublicKey(cfg.LicensePublicKey); err != nil {
		return nil, fmt.Errorf("parse license public key: %w", err)
	}
	server := &Server{
		cfg:               cfg,
		store:             store,
		sessions:          newSessionManager(time.Duration(cfg.SessionTTLMinutes) * time.Minute),
		limiter:           newLoginLimiter(),
		logger:            logger,
		licensePrivateKey: privateKey,
		agentNonces:       newAgentNonceCache(),
	}
	server.handler = withSecurityHeaders(withRecovery(server.routes(), logger))
	return server, nil
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) Serve() error {
	httpServer := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           s.handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	s.logger.Printf("DJI4SIM Cloud %s listening on %s", Version, s.cfg.Listen)
	if !s.cfg.SecureCookies {
		s.logger.Printf("warning: secure_cookies is false; enable it when the console is served over HTTPS")
	}
	if s.cfg.TLSCert != "" && s.cfg.TLSKey != "" {
		return httpServer.ListenAndServeTLS(s.cfg.TLSCert, s.cfg.TLSKey)
	}
	return httpServer.ListenAndServe()
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("X-Permitted-Cross-Domain-Policies", "none")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; "+
				"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func withRecovery(next http.Handler, logger *log.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				if logger != nil {
					logger.Printf("panic serving %s %s: %v", r.Method, r.URL.Path, recovered)
				}
				writeError(w, http.StatusInternalServerError, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.withAdmin(s.handleLogout, true))
	mux.HandleFunc("GET /api/me", s.withAdmin(s.handleMe, false))
	mux.HandleFunc("GET /api/devices", s.withAdmin(s.handleDevices, false))
	mux.HandleFunc("GET /api/devices/{id}", s.withAdmin(s.handleDevice, false))
	mux.HandleFunc("POST /api/devices/{id}/reset-key", s.withAdmin(s.handleDeviceResetKey, true))
	mux.HandleFunc("POST /api/devices/{id}/commands", s.withAdmin(s.handleDeviceCommand, true))
	mux.HandleFunc("GET /api/licenses", s.withAdmin(s.handleLicenses, false))
	mux.HandleFunc("POST /api/licenses", s.withAdmin(s.handleLicenseUpsert, true))
	mux.HandleFunc("DELETE /api/licenses/{code}", s.withAdmin(s.handleLicenseDelete, true))
	mux.HandleFunc("POST /api/agent/poll", s.handleAgentPoll)
	mux.HandleFunc("POST /api/agent/handshake", s.handleAgentHandshake)
	mux.HandleFunc("POST /api/agent/result", s.handleAgentResult)
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(webAssets()))))
	mux.HandleFunc("GET /{$}", s.handleIndex)
	return mux
}

func (s *Server) withAdmin(next func(http.ResponseWriter, *http.Request, adminSession), requireCSRF bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		session, ok := s.sessions.get(cookie.Value, time.Now())
		if !ok {
			writeError(w, http.StatusUnauthorized, "session expired")
			return
		}
		if requireCSRF {
			provided := r.Header.Get("X-CSRF-Token")
			if subtle.ConstantTimeCompare([]byte(provided), []byte(session.CSRF)) != 1 {
				writeError(w, http.StatusForbidden, "invalid CSRF token")
				return
			}
		}
		next(w, r, session)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	stats := s.store.Stats()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"service":   "dji4sim-cloud",
		"version":   Version,
		"time":      time.Now().UTC(),
		"devices":   stats.Devices,
		"commands":  stats.Pending,
		"developer": "云桥信息技术工作室",
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := requestIP(r)
	now := time.Now()
	if !s.limiter.allow(ip, now) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts; try again later")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body, 16<<10) {
		return
	}
	username := strings.TrimSpace(body.Username)
	validUser := subtle.ConstantTimeCompare([]byte(username), []byte(s.cfg.AdminUser)) == 1
	validPassword := verifyAdminPassword(s.cfg, body.Password)
	if !validUser || !validPassword {
		s.limiter.fail(ip, now)
		time.Sleep(300 * time.Millisecond)
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	s.limiter.reset(ip)
	session, err := s.sessions.create(s.cfg.AdminUser, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    session.ID,
		Path:     "/",
		Expires:  session.Expires,
		MaxAge:   s.cfg.SessionTTLMinutes * 60,
		HttpOnly: true,
		Secure:   s.cfg.SecureCookies,
		SameSite: http.SameSiteStrictMode,
	})
	s.logger.Printf("admin login from %s", ip)
	writeJSON(w, http.StatusOK, map[string]any{
		"username": session.Username,
		"csrf":     session.CSRF,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, _ *http.Request, session adminSession) {
	s.sessions.delete(session.ID)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cfg.SecureCookies,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request, session adminSession) {
	writeJSON(w, http.StatusOK, map[string]any{
		"username": session.Username,
		"csrf":     session.CSRF,
	})
}

func (s *Server) isOnline(lastSeen, now time.Time) bool {
	if lastSeen.IsZero() {
		return false
	}
	return now.Sub(lastSeen) <= time.Duration(s.cfg.OfflineAfterSeconds)*time.Second
}

func (s *Server) handleDevices(w http.ResponseWriter, _ *http.Request, _ adminSession) {
	now := time.Now()
	snapshots := s.store.Snapshots()
	devices := make([]deviceSummary, 0, len(snapshots))
	for _, snap := range snapshots {
		authorized, reason, licenseRecord := s.authorizationFor(snap, now)
		summaryPayload := summarizeTelemetry(snap.Telemetry)
		summary := deviceSummary{
			ID:                  snap.ID,
			Name:                snap.Name,
			Online:              s.isOnline(snap.LastSeen, now),
			LastSeen:            snap.LastSeen,
			AgentVersion:        snap.AgentVersion,
			DeviceCode:          snap.DeviceCode,
			AgentKeyBound:       snap.AgentPublicKey != "",
			AgentKeyFingerprint: agentKeyFingerprint(snap.AgentPublicKey),
			PhoneNumber:         summaryPayload.PhoneNumber,
			Authorized:          authorized,
			AuthorizationReason: reason,
			LastHandshakeAt:     snap.LastHandshakeAt,
			Summary:             summaryPayload,
		}
		if authorized && licenseRecord.ExpiresAt != nil {
			summary.LicenseExpiresAt = cloneTime(licenseRecord.ExpiresAt)
		}
		devices = append(devices, summary)
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
}

func (s *Server) handleDevice(w http.ResponseWriter, r *http.Request, _ adminSession) {
	id := r.PathValue("id")
	snap, ok := s.store.Snapshot(id)
	if !ok {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	commands := make([]*Command, 0, len(snap.Commands))
	for _, command := range snap.Commands {
		commands = append(commands, command)
	}
	sort.SliceStable(commands, func(i, j int) bool {
		return commands[i].CreatedAt.After(commands[j].CreatedAt)
	})
	telemetry := snap.Telemetry
	if len(telemetry) == 0 {
		telemetry = json.RawMessage("{}")
	}
	now := time.Now()
	authorized, reason, licenseRecord := s.authorizationFor(snap, now)
	licenseExpiresAt := cloneTime(licenseRecord.ExpiresAt)
	writeJSON(w, http.StatusOK, map[string]any{
		"device": deviceDetail{
			ID:                  snap.ID,
			Name:                snap.Name,
			Online:              s.isOnline(snap.LastSeen, now),
			LastSeen:            snap.LastSeen,
			AgentVersion:        snap.AgentVersion,
			DeviceCode:          snap.DeviceCode,
			AgentKeyBound:       snap.AgentPublicKey != "",
			AgentKeyFingerprint: agentKeyFingerprint(snap.AgentPublicKey),
			PhoneNumber:         summarizeTelemetry(telemetry).PhoneNumber,
			Authorized:          authorized,
			AuthorizationReason: reason,
			LicenseExpiresAt:    licenseExpiresAt,
			LastHandshakeAt:     snap.LastHandshakeAt,
			Telemetry:           telemetry,
			Commands:            commands,
		},
	})
}

func (s *Server) handleDeviceResetKey(w http.ResponseWriter, r *http.Request, session adminSession) {
	id := r.PathValue("id")
	changed, err := s.store.ResetAgentPublicKey(id)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		s.logger.Printf("reset agent key for %s: %v", id, err)
		writeError(w, http.StatusInternalServerError, "could not reset agent signing key")
		return
	}
	s.logger.Printf("agent signing key reset for %s by %s (changed=%v)", id, session.Username, changed)
	writeJSON(w, http.StatusOK, map[string]bool{"reset": true, "changed": changed})
}

func (s *Server) handleDeviceCommand(w http.ResponseWriter, r *http.Request, session adminSession) {
	id := r.PathValue("id")
	var body struct {
		Type string         `json:"type"`
		Args map[string]any `json:"args"`
	}
	if !decodeJSON(w, r, &body, maxCommandBody) {
		return
	}
	if err := ValidateCommand(body.Type, body.Args); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	snap, ok := s.store.Snapshot(id)
	if !ok {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if !s.isOnline(snap.LastSeen, time.Now()) {
		writeError(w, http.StatusConflict, "device is offline")
		return
	}
	authorized, reason, _ := s.authorizationFor(snap, time.Now())
	if !authorized {
		writeError(w, http.StatusForbidden, "device is not authorized: "+reason)
		return
	}
	command, err := s.store.QueueCommand(id, body.Type, body.Args, session.Username, time.Now())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		s.logger.Printf("queue command %s for %s: %v", body.Type, id, err)
		writeError(w, http.StatusInternalServerError, "could not queue command")
		return
	}
	s.logger.Printf("queued command %s (%s) for %s by %s", command.Type, command.ID, id, session.Username)
	writeJSON(w, http.StatusOK, map[string]any{"command": command})
}

func (s *Server) authorizationFor(snap DeviceSnapshot, now time.Time) (bool, string, AuthorizedDevice) {
	if snap.DeviceCode == "" {
		return false, "device has not presented a device code", AuthorizedDevice{}
	}
	if !snap.LastHandshakeOK {
		record, reason, _ := s.store.LicenseStatus(snap.DeviceCode, now)
		if reason != "" {
			return false, reason, record
		}
		return false, "device has not completed a successful handshake", record
	}
	returnValue, reason, authorized := s.store.LicenseStatus(snap.DeviceCode, now)
	return authorized, reason, returnValue
}

type licenseView struct {
	AuthorizedDevice
	Active bool   `json:"active"`
	Reason string `json:"reason,omitempty"`
}

func (s *Server) handleLicenses(w http.ResponseWriter, _ *http.Request, _ adminSession) {
	now := time.Now()
	records := s.store.ListLicenses()
	items := make([]licenseView, 0, len(records))
	for _, record := range records {
		active, reason := evaluateLicense(&record, now)
		items = append(items, licenseView{AuthorizedDevice: record, Active: active, Reason: reason})
	}
	writeJSON(w, http.StatusOK, map[string]any{"licenses": items})
}

func (s *Server) handleLicenseUpsert(w http.ResponseWriter, r *http.Request, session adminSession) {
	var body struct {
		DeviceCode string     `json:"device_code"`
		Label      string     `json:"label"`
		Notes      string     `json:"notes"`
		Enabled    *bool      `json:"enabled"`
		ExpiresAt  *time.Time `json:"expires_at"`
	}
	if !decodeJSON(w, r, &body, 16<<10) {
		return
	}
	code := NormalizeDeviceCode(body.DeviceCode)
	if err := ValidateDeviceCode(code); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if utf8.RuneCountInString(body.Label) > 128 || utf8.RuneCountInString(body.Notes) > 1000 {
		writeError(w, http.StatusBadRequest, "label or notes are too long")
		return
	}
	now := time.Now()
	if body.ExpiresAt != nil && !body.ExpiresAt.After(now) {
		writeError(w, http.StatusBadRequest, "expires_at must be in the future")
		return
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	record, err := s.store.UpsertLicense(AuthorizedDevice{
		DeviceCode: code,
		Label:      strings.TrimSpace(body.Label),
		Notes:      strings.TrimSpace(body.Notes),
		Enabled:    enabled,
		ExpiresAt:  body.ExpiresAt,
	}, now)
	if err != nil {
		s.logger.Printf("upsert license %s: %v", code, err)
		writeError(w, http.StatusInternalServerError, "could not save license")
		return
	}
	active, reason := evaluateLicense(&record, now)
	s.logger.Printf("license %s saved by %s (enabled=%v active=%v)", code, session.Username, enabled, active)
	writeJSON(w, http.StatusOK, map[string]any{
		"license": licenseView{AuthorizedDevice: record, Active: active, Reason: reason},
	})
}

func (s *Server) handleLicenseDelete(w http.ResponseWriter, r *http.Request, session adminSession) {
	code := NormalizeDeviceCode(r.PathValue("code"))
	if err := ValidateDeviceCode(code); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	deleted, err := s.store.DeleteLicense(code)
	if err != nil {
		s.logger.Printf("delete license %s: %v", code, err)
		writeError(w, http.StatusInternalServerError, "could not delete license")
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "license not found")
		return
	}
	s.logger.Printf("license %s deleted by %s", code, session.Username)
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) agentAuthorized(r *http.Request) bool {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(header, "Bearer ") {
		return false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if token == "" || len(token) != len(s.cfg.AgentToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.AgentToken)) == 1
}

func (s *Server) handleAgentPoll(w http.ResponseWriter, r *http.Request) {
	if !s.agentAuthorized(r) {
		writeError(w, http.StatusUnauthorized, "invalid agent token")
		return
	}
	var body AgentPollRequest
	rawBody, ok := readAgentJSON(w, r, &body, maxTelemetryBody)
	if !ok {
		return
	}
	if err := ValidateDeviceID(body.DeviceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if utf8.RuneCountInString(body.Name) > maxDeviceName || utf8.RuneCountInString(body.AgentVersion) > maxAgentVersion {
		writeError(w, http.StatusBadRequest, "device name or agent version is too long")
		return
	}
	now := time.Now()
	if err := s.verifyAgentRequest(r, rawBody, body.DeviceID, now); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid agent signature")
		return
	}
	if err := s.store.Heartbeat(body.DeviceID, body.Name, body.AgentVersion, body.Telemetry, now); err != nil {
		if strings.Contains(err.Error(), "valid JSON") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Printf("heartbeat %s: %v", body.DeviceID, err)
	}
	snap, ok := s.store.Snapshot(body.DeviceID)
	if !ok {
		writeError(w, http.StatusNotFound, "device not registered")
		return
	}
	commands := make([]AgentCommand, 0)
	authorized, _, _ := s.authorizationFor(snap, now)
	if authorized {
		taken, takeErr := s.store.TakeCommands(body.DeviceID, now)
		if takeErr != nil {
			if errors.Is(takeErr, os.ErrNotExist) {
				writeError(w, http.StatusNotFound, "device not registered")
				return
			}
			s.logger.Printf("take commands %s: %v", body.DeviceID, takeErr)
			writeError(w, http.StatusInternalServerError, "could not read commands")
			return
		}
		commands = taken
	}
	writeJSON(w, http.StatusOK, AgentPollResponse{Commands: commands})
}

func (s *Server) handleAgentHandshake(w http.ResponseWriter, r *http.Request) {
	if !s.agentAuthorized(r) {
		writeError(w, http.StatusUnauthorized, "invalid agent token")
		return
	}
	var body AgentHandshakeRequest
	if _, ok := readAgentJSON(w, r, &body, 16<<10); !ok {
		return
	}
	if err := ValidateDeviceID(body.DeviceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := ValidateDeviceCode(body.DeviceCode); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if utf8.RuneCountInString(body.DeviceName) > maxDeviceName || utf8.RuneCountInString(body.AgentVersion) > maxAgentVersion {
		writeError(w, http.StatusBadRequest, "device name or agent version is too long")
		return
	}
	now := time.Now()
	signed, err := s.verifyAgentHandshake(&body, now)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid agent handshake signature")
		return
	}
	if err := s.store.Heartbeat(body.DeviceID, body.DeviceName, body.AgentVersion, nil, now); err != nil {
		s.logger.Printf("handshake heartbeat %s: %v", body.DeviceID, err)
	}
	licenseRecord, reason, authorized := s.store.LicenseStatus(body.DeviceCode, now)
	if err := s.store.RecordHandshake(body.DeviceID, body.DeviceCode, authorized, now); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "device not registered")
			return
		}
		if strings.Contains(err.Error(), "device code") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Printf("record handshake %s: %v", body.DeviceID, err)
		writeError(w, http.StatusInternalServerError, "could not record handshake")
		return
	}
	if !authorized {
		writeError(w, http.StatusForbidden, reason)
		return
	}
	leaseExpiresAt := now.Add(time.Duration(s.cfg.LicenseLeaseSeconds) * time.Second)
	if licenseRecord.ExpiresAt != nil && licenseRecord.ExpiresAt.Before(leaseExpiresAt) {
		leaseExpiresAt = *licenseRecord.ExpiresAt
	}
	if !leaseExpiresAt.After(now) {
		writeError(w, http.StatusForbidden, "license has expired")
		return
	}
	if signed {
		if err := s.store.BindAgentPublicKey(body.DeviceID, body.AgentPublicKey); err != nil {
			s.logger.Printf("bind agent key for %s: %v", body.DeviceID, err)
			writeError(w, http.StatusUnauthorized, "could not bind agent signing key")
			return
		}
	}
	claims := license.Claims{
		LicenseID:  "lic-" + licenseRecord.DeviceCode,
		DeviceCode: licenseRecord.DeviceCode,
		DeviceID:   body.DeviceID,
		IssuedAt:   now,
		ExpiresAt:  leaseExpiresAt,
		Features:   []string{"full"},
	}
	token, err := license.SignToken(s.licensePrivateKey, claims)
	if err != nil {
		s.logger.Printf("sign license for %s: %v", body.DeviceID, err)
		writeError(w, http.StatusInternalServerError, "could not sign license")
		return
	}
	writeJSON(w, http.StatusOK, AgentHandshakeResponse{
		Authorized: true,
		LicenseID:  claims.LicenseID,
		DeviceCode: claims.DeviceCode,
		Token:      token,
		IssuedAt:   claims.IssuedAt,
		ExpiresAt:  claims.ExpiresAt,
	})
}

func (s *Server) handleAgentResult(w http.ResponseWriter, r *http.Request) {
	if !s.agentAuthorized(r) {
		writeError(w, http.StatusUnauthorized, "invalid agent token")
		return
	}
	var body AgentResultRequest
	rawBody, ok := readAgentJSON(w, r, &body, maxAgentOutput+maxTelemetryBody)
	if !ok {
		return
	}
	if err := ValidateDeviceID(body.DeviceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.CommandID == "" {
		writeError(w, http.StatusBadRequest, "command_id is required")
		return
	}
	if len(body.Output) > maxAgentOutput {
		body.Output = body.Output[:maxAgentOutput] + "\n[output truncated by server]"
	}
	if len(body.Error) > maxAgentOutput {
		body.Error = body.Error[:maxAgentOutput]
	}
	now := time.Now()
	if err := s.verifyAgentRequest(r, rawBody, body.DeviceID, now); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid agent signature")
		return
	}
	if err := s.store.CompleteCommand(body.DeviceID, body.CommandID, body.OK, body.Output, body.Error, now); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "device or command not found")
			return
		}
		s.logger.Printf("complete command %s for %s: %v", body.CommandID, body.DeviceID, err)
		writeError(w, http.StatusInternalServerError, "could not store command result")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func summarizeTelemetry(raw json.RawMessage) telemetrySummary {
	summary := telemetrySummary{}
	if len(raw) == 0 {
		return summary
	}
	var shape telemetryShape
	if err := json.Unmarshal(raw, &shape); err != nil {
		return summary
	}
	summary.CollectedAt = shape.CollectedAt
	summary.HealthOK = shape.Health.OK
	summary.Operator = shape.Status.Operator
	summary.PhoneNumber = shape.Status.PhoneNumber
	summary.SignalDBM = shape.Status.SignalDBM
	summary.NetworkMode = shape.Status.NetworkMode
	summary.USBnetMode = shape.Status.USBnetMode
	summary.SMSCount = shape.SMSStatus.Count
	summary.TrafficTotalBytes = shape.Traffic.SessionTotalBytes
	summary.DefaultRouteInterface = shape.Network.DefaultRoute.Interface
	summary.DefaultRouteGateway = shape.Network.DefaultRoute.Gateway
	summary.LocalError = shape.LocalError
	summary.Errors = shape.Errors
	if summary.USBnetMode == nil && len(shape.Network.USBnetMode) > 0 {
		var text string
		if err := json.Unmarshal(shape.Network.USBnetMode, &text); err == nil {
			var value int
			if _, err := fmt.Sscanf(text, "%d", &value); err == nil {
				summary.USBnetMode = &value
			}
		}
	}
	return summary
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	reader := http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(reader)
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "request body is required")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "request body must contain one JSON value")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write JSON response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
