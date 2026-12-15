package cloud

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func readAgentJSON(w http.ResponseWriter, r *http.Request, target any, limit int64) ([]byte, bool) {
	reader := http.MaxBytesReader(w, r.Body, limit)
	raw, err := io.ReadAll(reader)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
		} else {
			writeError(w, http.StatusBadRequest, "could not read request body")
		}
		return nil, false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		writeError(w, http.StatusBadRequest, "request body is required")
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return nil, false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "request body must contain one JSON value")
		return nil, false
	}
	return raw, true
}

func (s *Server) verifyAgentHandshake(body *AgentHandshakeRequest, now time.Time) (bool, error) {
	signed := body.AgentPublicKey != "" || body.Signature != "" || body.Timestamp != 0 || body.Nonce != ""
	if !signed {
		if !s.cfg.AllowLegacyAgent {
			return false, errors.New("signed agent handshake required")
		}
		if _, bound := s.store.AgentPublicKey(body.DeviceID); bound {
			return false, errors.New("this device has a bound signing key")
		}
		return false, nil
	}
	publicKey, err := parseAgentPublicKey(body.AgentPublicKey)
	if err != nil {
		return false, err
	}
	if !validAgentTimestamp(body.Timestamp, now) {
		return false, errors.New("agent handshake timestamp is outside the allowed window")
	}
	if !validAgentNonce(body.Nonce) {
		return false, errors.New("invalid agent handshake nonce")
	}
	message := agentHandshakeSigningMessage(body.DeviceID, body.DeviceCode, body.AgentPublicKey, body.Timestamp, body.Nonce)
	if !verifyAgentSignature(publicKey, body.Signature, string(message)) {
		return false, errors.New("invalid agent handshake signature")
	}
	if bound, ok := s.store.AgentPublicKey(body.DeviceID); ok && bound != body.AgentPublicKey {
		return false, errors.New("agent public key mismatch")
	}
	if !s.agentNonces.consume(body.DeviceID, body.Nonce, now) {
		return false, errors.New("replayed agent handshake")
	}
	return true, nil
}

func (s *Server) verifyAgentRequest(r *http.Request, rawBody []byte, deviceID string, now time.Time) error {
	timestampText := strings.TrimSpace(r.Header.Get(agentTimestampHeader))
	nonce := strings.TrimSpace(r.Header.Get(agentNonceHeader))
	signature := strings.TrimSpace(r.Header.Get(agentSignatureHeader))
	hasSignatureFields := timestampText != "" || nonce != "" || signature != ""
	if !hasSignatureFields {
		if s.cfg.AllowLegacyAgent {
			if _, bound := s.store.AgentPublicKey(deviceID); !bound {
				return nil
			}
			return errors.New("this device has a bound signing key")
		}
		return errors.New("signed agent request required")
	}
	timestamp, nonce, signature, err := readAgentRequestSignature(r)
	if err != nil {
		return err
	}
	if !validAgentTimestamp(timestamp, now) {
		return errors.New("agent request timestamp is outside the allowed window")
	}
	publicKeyText, ok := s.store.AgentPublicKey(deviceID)
	if !ok {
		return errors.New("device signing key is not registered")
	}
	publicKey, err := parseAgentPublicKey(publicKeyText)
	if err != nil {
		return fmt.Errorf("stored device signing key is invalid: %w", err)
	}
	message := agentRequestSigningMessage(r.Method, r.URL.Path, timestamp, nonce, rawBody)
	if !verifyAgentSignature(publicKey, signature, string(message)) {
		return errors.New("invalid agent request signature")
	}
	if !s.agentNonces.consume(deviceID, nonce, now) {
		return errors.New("replayed agent request")
	}
	return nil
}
