package cloud

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// loadOrCreateAgentPrivateKey loads a long-lived Ed25519 identity for this
// device. The private seed is stored locally and never sent to the server.
func loadOrCreateAgentPrivateKey(path string) (ed25519.PrivateKey, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("agent_key_file is not configured")
	}
	data, err := os.ReadFile(path)
	if err == nil {
		seed, decodeErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
		if decodeErr != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("agent key file %s is invalid", path)
		}
		return ed25519.NewKeyFromSeed(seed), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read agent key: %w", err)
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, fmt.Errorf("generate agent key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, fmt.Errorf("create agent key directory: %w", err)
	}
	temp := path + ".tmp"
	encoded := base64.StdEncoding.EncodeToString(seed) + "\n"
	if err := os.WriteFile(temp, []byte(encoded), 0600); err != nil {
		return nil, fmt.Errorf("write agent key: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return nil, fmt.Errorf("install agent key: %w", err)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func (a *Agent) ensureAgentKey() (ed25519.PrivateKey, error) {
	a.agentKeyMu.Lock()
	defer a.agentKeyMu.Unlock()
	if len(a.agentKey) == ed25519.PrivateKeySize {
		return a.agentKey, nil
	}
	key, err := loadOrCreateAgentPrivateKey(a.cfg.AgentKeyFile)
	if err != nil {
		return nil, err
	}
	a.agentKey = key
	return key, nil
}
