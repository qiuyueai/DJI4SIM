package cloud

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	agentHandshakeSignatureVersion = "dji4sim-agent-handshake-v1"
	agentRequestSignatureVersion   = "dji4sim-agent-request-v1"
	agentTimestampHeader           = "X-DJI4SIM-Agent-Timestamp"
	agentNonceHeader               = "X-DJI4SIM-Agent-Nonce"
	agentSignatureHeader           = "X-DJI4SIM-Agent-Signature"
	agentSignatureSkew             = 5 * time.Minute
	agentNonceTTL                  = 10 * time.Minute
	agentNonceMaxEntries           = 50000
)

var agentNoncePattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

func agentHandshakeSigningMessage(deviceID, deviceCode, publicKey string, timestamp int64, nonce string) []byte {
	return []byte(strings.Join([]string{
		agentHandshakeSignatureVersion,
		deviceID,
		NormalizeDeviceCode(deviceCode),
		publicKey,
		strconv.FormatInt(timestamp, 10),
		nonce,
	}, "\n"))
}

func agentRequestSigningMessage(method, path string, timestamp int64, nonce string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(strings.Join([]string{
		agentRequestSignatureVersion,
		strings.ToUpper(method),
		path,
		strconv.FormatInt(timestamp, 10),
		nonce,
		hex.EncodeToString(sum[:]),
	}, "\n"))
}

func parseAgentPublicKey(value string) (ed25519.PublicKey, error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil || len(decoded) != ed25519.PublicKeySize {
		return nil, errors.New("agent_public_key must be base64 encoded Ed25519 public key")
	}
	return ed25519.PublicKey(decoded), nil
}

func verifyAgentSignature(publicKey ed25519.PublicKey, signature, message string) bool {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil || len(decoded) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(publicKey, []byte(message), decoded)
}

func agentKeyFingerprint(publicKey string) string {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKey))
	if err != nil || len(decoded) == 0 {
		return ""
	}
	sum := sha256.Sum256(decoded)
	return hex.EncodeToString(sum[:8])
}

func validAgentNonce(nonce string) bool {
	return agentNoncePattern.MatchString(nonce)
}

func validAgentTimestamp(timestamp int64, now time.Time) bool {
	delta := now.Sub(time.Unix(timestamp, 0))
	return delta >= -agentSignatureSkew && delta <= agentSignatureSkew
}

// agentNonceCache prevents an authenticated request from being replayed while
// its timestamp is still inside the accepted clock skew window.
type agentNonceCache struct {
	mu      sync.Mutex
	entries map[string]time.Time
}

func newAgentNonceCache() *agentNonceCache {
	return &agentNonceCache{entries: make(map[string]time.Time)}
}

func (c *agentNonceCache) consume(deviceID, nonce string, now time.Time) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, expiry := range c.entries {
		if !now.Before(expiry) {
			delete(c.entries, key)
		}
	}
	key := deviceID + "\x00" + nonce
	if _, seen := c.entries[key]; seen {
		return false
	}
	if len(c.entries) >= agentNonceMaxEntries {
		return false
	}
	c.entries[key] = now.Add(agentNonceTTL)
	return true
}

func signAgentRequest(request *http.Request, privateKey ed25519.PrivateKey, body []byte, endpointPath string) error {
	if len(privateKey) != ed25519.PrivateKeySize {
		return errors.New("agent signing key is not initialized")
	}
	timestamp := time.Now().Unix()
	nonce, err := randomHex(16)
	if err != nil {
		return fmt.Errorf("generate request nonce: %w", err)
	}
	message := agentRequestSigningMessage(request.Method, endpointPath, timestamp, nonce, body)
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(privateKey, message))
	request.Header.Set(agentTimestampHeader, strconv.FormatInt(timestamp, 10))
	request.Header.Set(agentNonceHeader, nonce)
	request.Header.Set(agentSignatureHeader, signature)
	return nil
}

func readAgentRequestSignature(r *http.Request) (int64, string, string, error) {
	timestampText := strings.TrimSpace(r.Header.Get(agentTimestampHeader))
	nonce := strings.TrimSpace(r.Header.Get(agentNonceHeader))
	signature := strings.TrimSpace(r.Header.Get(agentSignatureHeader))
	if timestampText == "" || nonce == "" || signature == "" {
		return 0, "", "", errors.New("missing agent signature headers")
	}
	timestamp, err := strconv.ParseInt(timestampText, 10, 64)
	if err != nil {
		return 0, "", "", errors.New("invalid agent timestamp")
	}
	if !validAgentNonce(nonce) {
		return 0, "", "", errors.New("invalid agent nonce")
	}
	return timestamp, nonce, signature, nil
}
