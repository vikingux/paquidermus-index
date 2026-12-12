package mcp

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/indice"
)

func TestMCPIntegrityMeta(t *testing.T) {
	raiz := t.TempDir()
	src := "# N\n// profile: lnd-1.1 · id: n\n\n@note n-1\ntitle: Visible\n@@\n\n@note n-2\ntitle: Quiet\nhidden: yes\n@@\n"
	if err := os.WriteFile(filepath.Join(raiz, "n.lnd"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	if _, _, err := w.BuildIntegrity(priv, ""); err != nil {
		t.Fatal(err)
	}
	pin := base64.StdEncoding.EncodeToString(pub)
	out, err := llamar(w, "integrity_verify", map[string]any{"public_key": pin})
	var r indice.IntegrityReport
	if err != nil || json.Unmarshal([]byte(out), &r) != nil || r.Status != indice.IntegrityOK || r.Trust != indice.TrustPinned {
		t.Fatalf("verify: %v %s", err, out)
	}
	os.WriteFile(filepath.Join(raiz, "n.lnd"), []byte(strings.Replace(src, "Quiet", "Loud", 1)), 0o644)
	w.Scan(".", false)
	out, _ = llamar(w, "integrity_verify", nil)
	if !strings.Contains(out, `"modified"`) || strings.Contains(out, "n-2") || !strings.Contains(out, "(hidden)") {
		t.Fatalf("hidden change: %s", out)
	}
	if _, err := llamar(w, "integrity_verify", map[string]any{"manifest": "../x.json"}); err == nil {
		t.Fatal("manifest outside the workspace")
	}
	out, err = llamar(w, "meta", map[string]any{"paths": []any{"n.lnd"}})
	if err != nil || !strings.Contains(out, `"hidden_blocks": 1`) && !strings.Contains(out, `"hidden_blocks":1`) || strings.Contains(out, "Visible") || strings.Contains(out, "n-1") {
		t.Fatalf("meta: %v %s", err, out)
	}
}
