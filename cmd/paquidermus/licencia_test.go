package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paquidermus/internal/licencia"
)

func TestLicenciaServe(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader) // test-only key
	t.Setenv("PAQUIDERMUS_LICENSE", "")
	t.Setenv("PAQUIDERMUS_LICENSE_FILE", "")
	root := t.TempDir()
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	if _, err := licenciaServe(pub, "", root, -1, now); err == nil {
		t.Fatal("missing license must block start")
	}
	b, _ := licencia.Sign(priv, licencia.Claims{ID: "l1", Customer: "Acme", Expires: "2027-01-01", Features: []string{"server"}, Limits: map[string]int{"namespaces": 2}})
	os.WriteFile(filepath.Join(root, "license.json"), b, 0o600)
	if _, err := licenciaServe(pub, "", root, 2, now); err != nil {
		t.Fatal(err)
	}
	if _, err := licenciaServe(pub, "", root, 3, now); err == nil || !strings.Contains(err.Error(), "allows 2") {
		t.Fatalf("namespace limit: %v", err)
	}
	if _, err := licenciaServe(pub, "", root, 1, now.AddDate(1, 0, 0)); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired: %v", err)
	}
}
