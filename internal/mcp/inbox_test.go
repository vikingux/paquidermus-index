package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/digest"
	"paquidermus/internal/indice"
)

func TestMCPInboxReadOnly(t *testing.T) {
	raiz := t.TempDir()
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	in := filepath.Join(raiz, digest.InboxDir)
	os.MkdirAll(filepath.Join(in, "agent-a"), 0o755)
	os.WriteFile(filepath.Join(in, "ok.txt"), []byte("tapir manifest"), 0o644)
	os.WriteFile(filepath.Join(in, "roto.docx"), []byte("junk"), 0o644)
	if _, err := digest.Run(raiz, digest.Options{}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(in, "agent-a", "nuevo.eml"), []byte("Subject: x\n\nbody"), 0o644)
	os.WriteFile(filepath.Join(in, "borrador.tmp"), []byte("skip"), 0o644)
	ledger, _ := os.ReadFile(filepath.Join(raiz, digest.StateFile))

	out, err := llamar(w, "inbox", nil)
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Files                    []digest.StatusFile
		Total, Processed, Failed int
		Waiting                  int
		ReadOnly                 bool `json:"read_only"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if r.Total != 3 || r.Processed != 1 || r.Failed != 1 || r.Waiting != 1 || !r.ReadOnly {
		t.Fatalf("status: %s", out)
	}
	if !strings.Contains(out, `"path": "agent-a/nuevo.eml"`) || !strings.Contains(out, `"mode": "email"`) || strings.Contains(out, "borrador.tmp") {
		t.Fatalf("listing: %s", out)
	}
	// nothing was digested or written
	if _, err := os.Stat(filepath.Join(raiz, digest.DigestDir, "agent-a")); err == nil {
		t.Fatal("the tool digested something")
	}
	if b, _ := os.ReadFile(filepath.Join(raiz, digest.StateFile)); string(b) != string(ledger) {
		t.Fatal("the ledger changed")
	}
	out, _ = llamar(w, "inbox", map[string]any{"state": "failed"})
	if !strings.Contains(out, "roto.docx") || strings.Contains(out, "ok.txt") || !strings.Contains(out, `"attempts": 1`) {
		t.Fatalf("filter: %s", out)
	}
	out, _ = llamar(w, "inbox", map[string]any{"agent": "agent-a", "max": float64(5)})
	if !strings.Contains(out, `"total": 1`) || strings.Contains(out, "ok.txt") {
		t.Fatalf("agent: %s", out)
	}
	if _, err := llamar(w, "inbox", map[string]any{"agent": "../x"}); err == nil {
		t.Fatal("agent outside the inbox accepted")
	}
}
