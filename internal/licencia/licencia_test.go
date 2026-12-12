package licencia

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func claves(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader) // test-only key, never stored
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func firmar(t *testing.T, priv ed25519.PrivateKey, exp string, feats ...string) []byte {
	t.Helper()
	b, err := Sign(priv, Claims{ID: "lic-1", Customer: "Acme", Issued: "2026-12-01", Expires: exp, Features: feats, Limits: map[string]int{"namespaces": 2}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVerifyValidExpiredTamperedForeign(t *testing.T) {
	pub, priv := claves(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ok := firmar(t, priv, "2026-12-10", "server")
	c, err := Verify(ok, pub, now)
	if err != nil || c.Customer != "Acme" || c.Limit("namespaces") != 2 || !c.Has("server") {
		t.Fatalf("valid license refused: %v %+v", err, c)
	}
	if _, err := Verify(ok, pub, now.Add(24*time.Hour)); err == nil || !strings.Contains(err.Error(), "expired on 2026-12-10") {
		t.Fatalf("expired license accepted: %v", err)
	}
	tampered := []byte(strings.Replace(string(ok), "Acme", "Acmf", 1))
	if _, err := Verify(tampered, pub, now); err == nil || !strings.Contains(err.Error(), "invalid signature") {
		t.Fatalf("tampered license accepted: %v", err)
	}
	other, _ := claves(t)
	if _, err := Verify(ok, other, now); err == nil {
		t.Fatal("license signed by another key accepted")
	}
	if _, err := Verify([]byte("{}"), pub, now); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestCheckWithSources(t *testing.T) {
	pub, priv := claves(t)
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	root := t.TempDir()
	t.Setenv("PAQUIDERMUS_LICENSE", "")
	t.Setenv("PAQUIDERMUS_LICENSE_FILE", "")

	if _, _, err := CheckWith(pub, "", root, now); err == nil || !strings.Contains(err.Error(), "no license found") {
		t.Fatalf("missing license: %v", err)
	}
	os.WriteFile(filepath.Join(root, "license.json"), firmar(t, priv, "2027-01-01", "embed"), 0o600)
	if _, _, err := CheckWith(pub, "", root, now); err == nil || !strings.Contains(err.Error(), "server") {
		t.Fatalf("license without server feature: %v", err)
	}
	os.WriteFile(filepath.Join(root, "license.json"), firmar(t, priv, "2027-01-01", "server"), 0o600)
	if c, lic, err := CheckWith(pub, "", root, now); err != nil || !lic || c.ID != "lic-1" {
		t.Fatalf("root license.json: %v", err)
	}
	t.Setenv("PAQUIDERMUS_LICENSE", string(firmar(t, priv, "2026-01-01", "server")))
	if _, _, err := CheckWith(pub, "", root, now); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("env license must win and be expired: %v", err)
	}
}

func TestDevBuildHasNoKey(t *testing.T) {
	if publicKeyB64 != "" {
		t.Skip("licensed build")
	}
	if _, lic, err := Check("", t.TempDir(), time.Now()); lic || err != nil {
		t.Fatalf("dev build: licensed=%v err=%v", lic, err)
	}
}
