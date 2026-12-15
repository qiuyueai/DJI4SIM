package license

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestSignAndVerifyToken(t *testing.T) {
	privateKeyB64, publicKeyB64, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := ParsePrivateKey(privateKeyB64)
	if err != nil {
		t.Fatal(err)
	}
	publicKey, err := ParsePublicKey(publicKeyB64)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	claims := Claims{
		LicenseID:  "license-1",
		DeviceCode: "860000000000000",
		DeviceID:   "dji-win-demo",
		IssuedAt:   now,
		ExpiresAt:  now.Add(5 * time.Minute),
		Features:   []string{"full"},
	}
	token, err := SignToken(privateKey, claims)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := VerifyToken(publicKey, token, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	if verified.DeviceCode != claims.DeviceCode || verified.LicenseID != claims.LicenseID {
		t.Fatalf("unexpected claims: %#v", verified)
	}
	if _, err := VerifyToken(publicKey, token, now.Add(6*time.Minute)); err == nil {
		t.Fatal("expired token verified")
	}
	parts := strings.Split(token, ".")
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	signature[0] ^= 0xFF
	tampered := parts[0] + "." + base64.RawURLEncoding.EncodeToString(signature)
	if _, err := VerifyToken(publicKey, tampered, now); err == nil {
		t.Fatal("tampered token verified")
	}
}
