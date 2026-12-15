package cloud

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	commandPending    = "pending"
	commandDispatched = "dispatched"
	commandDone       = "done"
	commandError      = "error"
	commandExpired    = "expired"

	maxCommandsPerDevice = 200
	pendingCommandTTL    = 10 * time.Minute
	storeSaveInterval    = 60 * time.Second
)

type Command struct {
	ID           string         `json:"id"`
	Type         string         `json:"type"`
	Args         map[string]any `json:"args,omitempty"`
	Status       string         `json:"status"`
	RequestedBy  string         `json:"requested_by,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
	DispatchedAt *time.Time     `json:"dispatched_at,omitempty"`
	CompletedAt  *time.Time     `json:"completed_at,omitempty"`
	Output       string         `json:"output,omitempty"`
	Error        string         `json:"error,omitempty"`
}

type Device struct {
	ID              string          `json:"id"`
	Name            string          `json:"name,omitempty"`
	AgentVersion    string          `json:"agent_version,omitempty"`
	DeviceCode      string          `json:"device_code,omitempty"`
	LastSeen        time.Time       `json:"last_seen"`
	LastHandshakeAt *time.Time      `json:"last_handshake_at,omitempty"`
	LastHandshakeOK bool            `json:"last_handshake_ok"`
	AgentPublicKey  string          `json:"agent_public_key,omitempty"`
	Telemetry       json.RawMessage `json:"telemetry,omitempty"`
	Commands        []*Command      `json:"commands,omitempty"`
}

type AuthorizedDevice struct {
	DeviceCode string     `json:"device_code"`
	Label      string     `json:"label,omitempty"`
	Notes      string     `json:"notes,omitempty"`
	Enabled    bool       `json:"enabled"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type storeFile struct {
	Devices  map[string]*Device           `json:"devices"`
	Licenses map[string]*AuthorizedDevice `json:"licenses,omitempty"`
}

type Store struct {
	path      string
	mu        sync.Mutex
	devices   map[string]*Device
	licenses  map[string]*AuthorizedDevice
	lastSaved time.Time
}

type StoreStats struct {
	Devices int
	Pending int
}

// NewStore opens or initializes the persistent JSON store.
func NewStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, fmt.Errorf("create cloud store dir: %w", err)
	}
	store := &Store{path: path, devices: make(map[string]*Device), licenses: make(map[string]*AuthorizedDevice)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read cloud store: %w", err)
	}
	var file storeFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse cloud store: %w", err)
	}
	if file.Devices != nil {
		store.devices = file.Devices
	}
	if file.Licenses != nil {
		store.licenses = file.Licenses
	}
	if info, statErr := os.Stat(path); statErr == nil {
		store.lastSaved = info.ModTime()
	}
	return store, nil
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(storeFile{Devices: s.devices, Licenses: s.licenses}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		// os.Rename does not replace an existing file on every platform.
		// Fall back to an in-place replacement while still under the mutex.
		_ = os.Remove(tmp)
		if writeErr := os.WriteFile(s.path, data, 0600); writeErr != nil {
			return writeErr
		}
	}
	s.lastSaved = time.Now()
	return nil
}

// Heartbeat updates a device's liveness and optionally its telemetry.
func (s *Store) Heartbeat(id, name, version string, telemetry json.RawMessage, now time.Time) error {
	if len(telemetry) > 0 && !json.Valid(telemetry) {
		return errors.New("telemetry is not valid JSON")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[id]
	registered := false
	if !ok {
		device = &Device{ID: id}
		s.devices[id] = device
		registered = true
	}
	if name != "" {
		device.Name = name
	}
	if version != "" {
		device.AgentVersion = version
	}
	device.LastSeen = now.UTC()
	if len(telemetry) > 0 {
		device.Telemetry = append(json.RawMessage(nil), telemetry...)
	}
	if registered || now.Sub(s.lastSaved) >= storeSaveInterval {
		return s.saveLocked()
	}
	return nil
}

func (s *Store) pruneCommandsLocked(device *Device, now time.Time) {
	for _, command := range device.Commands {
		if command.Status == commandPending && now.Sub(command.CreatedAt) > pendingCommandTTL {
			command.Status = commandExpired
			command.Error = "command was not delivered before it expired"
			command.CompletedAt = &now
		} else if command.Status == commandDispatched && command.DispatchedAt != nil && now.Sub(*command.DispatchedAt) > pendingCommandTTL {
			command.Status = commandExpired
			command.Error = "command result was not reported before it expired"
			command.CompletedAt = &now
		}
	}
	if len(device.Commands) <= maxCommandsPerDevice {
		return
	}
	kept := make([]*Command, 0, len(device.Commands))
	completed := len(device.Commands) - maxCommandsPerDevice
	for _, command := range device.Commands {
		if completed > 0 && command.Status != commandPending && command.Status != commandDispatched {
			completed--
			continue
		}
		kept = append(kept, command)
	}
	device.Commands = kept
}

// QueueCommand stores a pending command for a device.
func (s *Store) QueueCommand(deviceID, kind string, args map[string]any, requestedBy string, now time.Time) (*Command, error) {
	if err := ValidateCommand(kind, args); err != nil {
		return nil, err
	}
	if args == nil {
		args = map[string]any{}
	}
	id, err := randomHex(8)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[deviceID]
	if !ok {
		return nil, os.ErrNotExist
	}
	command := &Command{
		ID:          id,
		Type:        kind,
		Args:        args,
		Status:      commandPending,
		RequestedBy: requestedBy,
		CreatedAt:   now.UTC(),
	}
	device.Commands = append(device.Commands, command)
	s.pruneCommandsLocked(device, now)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return cloneCommand(command), nil
}

// TakeCommands returns pending commands and marks them dispatched.
func (s *Store) TakeCommands(deviceID string, now time.Time) ([]AgentCommand, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[deviceID]
	if !ok {
		return nil, os.ErrNotExist
	}
	changed := false
	before := len(device.Commands)
	s.pruneCommandsLocked(device, now)
	if len(device.Commands) != before {
		changed = true
	}
	commands := make([]AgentCommand, 0)
	for _, command := range device.Commands {
		if command.Status != commandPending {
			continue
		}
		command.Status = commandDispatched
		command.DispatchedAt = &now
		commands = append(commands, AgentCommand{
			ID:   command.ID,
			Type: command.Type,
			Args: cloneArgs(command.Args),
		})
		changed = true
	}
	if changed {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return commands, nil
}

// CompleteCommand records a command result. Duplicate reports are accepted
// by returning the existing completed command.
func (s *Store) CompleteCommand(deviceID, commandID string, ok bool, output, message string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	device, exists := s.devices[deviceID]
	if !exists {
		return os.ErrNotExist
	}
	var target *Command
	for _, command := range device.Commands {
		if command.ID == commandID {
			target = command
			break
		}
	}
	if target == nil {
		return os.ErrNotExist
	}
	if target.Status == commandDone || target.Status == commandError {
		return nil
	}
	if !ok {
		target.Status = commandError
		target.Error = message
	} else {
		target.Status = commandDone
		target.Error = ""
	}
	target.Output = output
	target.CompletedAt = &now
	if err := s.saveLocked(); err != nil {
		return err
	}
	return nil
}

func cloneArgs(args map[string]any) map[string]any {
	if args == nil {
		return nil
	}
	cp := make(map[string]any, len(args))
	for key, value := range args {
		cp[key] = value
	}
	return cp
}

func cloneCommand(command *Command) *Command {
	if command == nil {
		return nil
	}
	cp := *command
	cp.Args = cloneArgs(command.Args)
	return &cp
}

type DeviceSnapshot struct {
	ID              string
	Name            string
	AgentVersion    string
	DeviceCode      string
	LastSeen        time.Time
	LastHandshakeAt *time.Time
	LastHandshakeOK bool
	AgentPublicKey  string
	Telemetry       json.RawMessage
	Commands        []*Command
}

// Snapshot returns a copy of a device.
func (s *Store) Snapshot(deviceID string) (DeviceSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[deviceID]
	if !ok {
		return DeviceSnapshot{}, false
	}
	snap := DeviceSnapshot{
		ID:              device.ID,
		Name:            device.Name,
		AgentVersion:    device.AgentVersion,
		DeviceCode:      device.DeviceCode,
		LastSeen:        device.LastSeen,
		LastHandshakeAt: cloneTime(device.LastHandshakeAt),
		LastHandshakeOK: device.LastHandshakeOK,
		AgentPublicKey:  device.AgentPublicKey,
		Telemetry:       append(json.RawMessage(nil), device.Telemetry...),
		Commands:        make([]*Command, 0, len(device.Commands)),
	}
	for _, command := range device.Commands {
		snap.Commands = append(snap.Commands, cloneCommand(command))
	}
	return snap, true
}

// Snapshots returns all devices sorted by name and ID.
func (s *Store) Snapshots() []DeviceSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	snaps := make([]DeviceSnapshot, 0, len(s.devices))
	for _, device := range s.devices {
		snap := DeviceSnapshot{
			ID:              device.ID,
			Name:            device.Name,
			AgentVersion:    device.AgentVersion,
			DeviceCode:      device.DeviceCode,
			LastSeen:        device.LastSeen,
			LastHandshakeAt: cloneTime(device.LastHandshakeAt),
			LastHandshakeOK: device.LastHandshakeOK,
			AgentPublicKey:  device.AgentPublicKey,
			Telemetry:       append(json.RawMessage(nil), device.Telemetry...),
		}
		snaps = append(snaps, snap)
	}
	sort.Slice(snaps, func(i, j int) bool {
		if snaps[i].Name == snaps[j].Name {
			return snaps[i].ID < snaps[j].ID
		}
		return snaps[i].Name < snaps[j].Name
	})
	return snaps
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copyValue := *value
	return &copyValue
}

func cloneLicense(value *AuthorizedDevice) AuthorizedDevice {
	copyValue := *value
	copyValue.ExpiresAt = cloneTime(value.ExpiresAt)
	return copyValue
}

// RecordHandshake records which hardware device code this cloud device
// presented. Authorization itself is checked against the current license
// registry so revocations take effect without waiting for the next handshake.
func (s *Store) RecordHandshake(deviceID, deviceCode string, authorized bool, now time.Time) error {
	code := NormalizeDeviceCode(deviceCode)
	if err := ValidateDeviceCode(code); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[deviceID]
	if !ok {
		return os.ErrNotExist
	}
	changed := device.DeviceCode != code || device.LastHandshakeOK != authorized
	device.DeviceCode = code
	device.LastHandshakeOK = authorized
	timestamp := now.UTC()
	device.LastHandshakeAt = &timestamp
	if changed || now.Sub(s.lastSaved) >= storeSaveInterval {
		return s.saveLocked()
	}
	return nil
}

func (s *Store) AgentPublicKey(deviceID string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[deviceID]
	if !ok || device.AgentPublicKey == "" {
		return "", false
	}
	return device.AgentPublicKey, true
}

func (s *Store) BindAgentPublicKey(deviceID, publicKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[deviceID]
	if !ok {
		return os.ErrNotExist
	}
	if device.AgentPublicKey != "" {
		if device.AgentPublicKey != publicKey {
			return errors.New("agent public key mismatch")
		}
		return nil
	}
	device.AgentPublicKey = publicKey
	return s.saveLocked()
}

func (s *Store) ResetAgentPublicKey(deviceID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[deviceID]
	if !ok {
		return false, os.ErrNotExist
	}
	if device.AgentPublicKey == "" {
		return false, nil
	}
	device.AgentPublicKey = ""
	return true, s.saveLocked()
}

func evaluateLicense(value *AuthorizedDevice, now time.Time) (bool, string) {
	if value == nil {
		return false, "device is not licensed"
	}
	if !value.Enabled {
		return false, "license is disabled"
	}
	if value.ExpiresAt != nil && !value.ExpiresAt.After(now) {
		return false, "license has expired"
	}
	return true, ""
}

// LicenseStatus returns the current authorization state for a hardware code.
func (s *Store) LicenseStatus(deviceCode string, now time.Time) (AuthorizedDevice, string, bool) {
	code := NormalizeDeviceCode(deviceCode)
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.licenses[code]
	if !ok {
		return AuthorizedDevice{}, "device is not licensed", false
	}
	copyValue := cloneLicense(value)
	authorized, reason := evaluateLicense(value, now)
	return copyValue, reason, authorized
}

// ListLicenses returns a sorted copy of all license records.
func (s *Store) ListLicenses() []AuthorizedDevice {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]AuthorizedDevice, 0, len(s.licenses))
	for _, value := range s.licenses {
		items = append(items, cloneLicense(value))
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].DeviceCode < items[j].DeviceCode
	})
	return items
}

// UpsertLicense creates or updates a device-code authorization entry.
func (s *Store) UpsertLicense(value AuthorizedDevice, now time.Time) (AuthorizedDevice, error) {
	value.DeviceCode = NormalizeDeviceCode(value.DeviceCode)
	if err := ValidateDeviceCode(value.DeviceCode); err != nil {
		return AuthorizedDevice{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.licenses[value.DeviceCode]
	if ok {
		value.CreatedAt = existing.CreatedAt
	} else {
		value.CreatedAt = now.UTC()
	}
	value.UpdatedAt = now.UTC()
	value.ExpiresAt = cloneTime(value.ExpiresAt)
	s.licenses[value.DeviceCode] = &value
	if err := s.saveLocked(); err != nil {
		return AuthorizedDevice{}, err
	}
	return cloneLicense(&value), nil
}

// DeleteLicense removes a device-code authorization entry.
func (s *Store) DeleteLicense(deviceCode string) (bool, error) {
	code := NormalizeDeviceCode(deviceCode)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.licenses[code]; !ok {
		return false, nil
	}
	delete(s.licenses, code)
	if err := s.saveLocked(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) Stats() StoreStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := StoreStats{Devices: len(s.devices)}
	for _, device := range s.devices {
		for _, command := range device.Commands {
			if command.Status == commandPending || command.Status == commandDispatched {
				stats.Pending++
			}
		}
	}
	return stats
}

// Save flushes the store to disk.
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}
