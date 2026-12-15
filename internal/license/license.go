// Package license contains the small signed-token format shared by the
// DJI4SIM control process and the cloud authorization service.
package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Claims struct {
	LicenseID  string    `json:"license_id"`
	DeviceCode string    `json:"device_code"`
	DeviceID   string    `json:"device_id"`
	IssuedAt   time.Time `json:"issued_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Features   []string  `json:"features,omitempty"`
}

// StoredLicense is the on-device license state written by the cloud agent.
// The token is the signed authority; the other fields are display metadata.
type StoredLicense struct {
	Token      string    `json:"token"`
	DeviceCode string    `json:"device_code,omitempty"`
	LicenseID  string    `json:"license_id,omitempty"`
	IssuedAt   time.Time `json:"issued_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

func GenerateKeyPair() (privateKeyB64, publicKeyB64 string, err error) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(privateKey), base64.StdEncoding.EncodeToString(publicKey), nil
}

func ParsePrivateKey(value string) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return nil, fmt.Errorf("decode private key: %w", err)
	}
	if len(raw) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("private key has %d bytes, want %d", len(raw), ed25519.PrivateKeySize)
	}
	return ed25519.PrivateKey(raw), nil
}

func ParsePublicKey(value string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key has %d bytes, want %d", len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

func SignToken(privateKey ed25519.PrivateKey, claims Claims) (string, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		return "", errors.New("invalid signing key")
	}
	if claims.DeviceCode == "" || claims.DeviceID == "" || claims.LicenseID == "" {
		return "", errors.New("license claims are incomplete")
	}
	if !claims.ExpiresAt.After(claims.IssuedAt) {
		return "", errors.New("license expiry must be after issue time")
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signature := ed25519.Sign(privateKey, payload)
	return base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(signature), nil
}

func VerifyToken(publicKey ed25519.PublicKey, token string, now time.Time) (Claims, error) {
	if len(publicKey) != ed25519.PublicKeySize {
		return Claims{}, errors.New("invalid verification key")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return Claims{}, errors.New("invalid license token format")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, errors.New("invalid license payload encoding")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, errors.New("invalid license signature encoding")
	}
	if !ed25519.Verify(publicKey, payload, signature) {
		return Claims{}, errors.New("license signature verification failed")
	}
	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Claims{}, errors.New("invalid license payload")
	}
	if claims.LicenseID == "" || claims.DeviceCode == "" || claims.DeviceID == "" {
		return Claims{}, errors.New("license payload is incomplete")
	}
	if claims.ExpiresAt.IsZero() || !claims.ExpiresAt.After(now) {
		return Claims{}, errors.New("license has expired")
	}
	return claims, nil
}
