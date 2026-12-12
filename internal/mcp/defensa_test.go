package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/indice"
)

func TestMCPDefensa(t *testing.T) {
	raiz := t.TempDir()
	mail := "jane.doe" + "@" + "example.test"
	src := "# N\n// profile: lnd-1.1 · id: n\n\n@note n-1\ntitle: Contact " + mail + "\n@@\n\n@note n-2\ntitle: Clean\n@@\n"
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
	out, _ := llamar(w, "stats", nil)
	if strings.Contains(out, "memory_defense") {
		t.Fatalf("off: stats must not change: %s", out)
	}
	w.Defensa = indice.ConfigDefensa{Modo: indice.DefensaRedact}
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	out, err = llamar(w, "stats", nil)
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		D *indice.EstadoDefensa `json:"memory_defense"`
	}
	if json.Unmarshal([]byte(out), &st) != nil || st.D == nil || st.D.Mode != "redact" || st.D.Redacted != 1 || st.D.ByKind["email"] != 1 {
		t.Fatalf("stats: %s", out)
	}
	for _, tool := range []string{"search", "context", "recall"} {
		args := map[string]any{"text": "contact", "question": "contact", "query": "contact"}
		o, err := llamar(w, tool, args)
		if err != nil {
			t.Fatal(tool, err)
		}
		if strings.Contains(o, mail) || !strings.Contains(o, "[REDACTED:email]") {
			t.Fatalf("%s output: %s", tool, o)
		}
	}
}
