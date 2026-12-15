package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"dji4sim/internal/license"
)

func TestLicenseGateStatus(t *testing.T) {
	dir := t.TempDir()
	privateKeyB64, publicKeyB64, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	publicKeyPath := filepath.Join(dir, "license-public.key")
	if err := os.WriteFile(publicKeyPath, []byte(publicKeyB64+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	privateKey, err := license.ParsePrivateKey(privateKeyB64)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	token, err := license.SignToken(privateKey, license.Claims{
		LicenseID:  "lic-test",
		DeviceCode: "860000000000000",
		DeviceID:   "dji-win-demo",
		IssuedAt:   now,
		ExpiresAt:  now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	licensePath := filepath.Join(dir, "license.json")
	if err := os.WriteFile(licensePath, []byte(`{"token":"`+token+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	gate := newLicenseGate(licensePath, publicKeyPath)
	if gate == nil {
		t.Fatal("license gate unexpectedly disabled")
	}
	authorized, claims, reason := gate.Status(now)
	if !authorized || claims.DeviceCode != "860000000000000" {
		t.Fatalf("expected authorized license, got authorized=%v reason=%q claims=%#v", authorized, reason, claims)
	}
	if licensePublicPath("/api/network/check-4g") != true || licensePublicPath("/api/sms") != false {
		t.Fatal("unexpected license public path classification")
	}
	if err := os.Remove(licensePath); err != nil {
		t.Fatal(err)
	}
	if authorized, _, _ := gate.Status(now); authorized {
		t.Fatal("missing license file was authorized")
	}
}
