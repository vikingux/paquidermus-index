package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/indice"
)

func TestMCPSummaries(t *testing.T) {
	raiz := t.TempDir()
	src := "# Plan\n// profile: lnd-1.1 · id: p\n\n@task p-1\ntitle: Book vessel\ndescription: Reserve space. Confirm later.\n@@\n\n@note p-2\ntitle: Quiet vessel\nhidden: yes\n@@\n"
	os.WriteFile(filepath.Join(raiz, "p.lnd"), []byte(src), 0o644)
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	out, err := llamar(w, "context", map[string]any{"question": "vessel", "summaries": true, "max_tokens": float64(300), "keyword": true})
	if err != nil || !strings.Contains(out, `"summaries": true`) || !strings.Contains(out, "Reserve space.") || strings.Contains(out, "Confirm later") || strings.Contains(out, "Quiet") {
		t.Fatalf("context summaries: %v %s", err, out)
	}
	out, err = llamar(w, "context", map[string]any{"question": "vessel", "summaries": true, "keyword": true, "format": "lnd"})
	if err != nil || !strings.Contains(out, "resumenes: si\n") || !strings.Contains(out, "@nota f-1\n") || strings.Contains(out, `"summaries"`) {
		t.Fatalf("context lnd: %v %s", err, out)
	}
	out, err = llamar(w, "summary", map[string]any{"blocks": true})
	if err != nil || !strings.Contains(out, "1 block: task 1") || strings.Contains(out, "Quiet") {
		t.Fatalf("summary: %v %s", err, out)
	}
}
