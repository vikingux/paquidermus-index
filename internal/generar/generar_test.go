package generar

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/indice"
)

func ws(t *testing.T) *indice.Workspace {
	raiz := t.TempDir()
	os.MkdirAll(filepath.Join(raiz, "a"), 0o755)
	os.WriteFile(filepath.Join(raiz, "a", "x.lnd"), []byte("# Título | con barra\n\n// perfil: lnd-1.1\n\n@tarea t-1\ntitulo: Uno\nestado: hecho\n@@\n\n@raro r-1\n@@\n"), 0o644)
	os.WriteFile(filepath.Join(raiz, "y.lnd"), []byte("# Y\n\n@nota n-1\n\nTexto.\n@@\n"), 0o644)
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	w.Scan(".", false)
	return w
}

func TestIndiceDeterministaYValido(t *testing.T) {
	w := ws(t)
	a, _ := Indice(w)
	b, _ := Indice(w)
	if a != b {
		t.Fatal("INDICE no determinista")
	}
	p := filepath.Join(w.Raiz, "INDEX.lnd")
	Escribir(p, a)
	if ok, _ := Escribir(p, a); ok {
		t.Fatal("Escribir debería ser idempotente")
	}
	// INDEX.lnd se ignora al indexar
	r, _ := w.Scan(".", false)
	if r.Nuevos != 0 {
		t.Fatal("INDEX.lnd no debe indexarse")
	}
	chk := os.Getenv("LND_CHECK")
	if _, err := os.Stat(chk); err == nil {
		out, err := exec.Command("python3", chk, "--estricto", p).CombinedOutput()
		if err != nil {
			t.Fatalf("INDEX.lnd no pasa --estricto:\n%s", out)
		}
	}
}

func TestAgentsPresupuesto(t *testing.T) {
	w := ws(t)
	a, _ := Agents(w, 2000)
	if !strings.Contains(a, "paquidermus query") || tokens(a) > 2000 {
		t.Fatalf("AGENTS.md: %d tokens", tokens(a))
	}
	l, _ := LlmsTxt(w, 500)
	if !strings.HasPrefix(l, "# ") || tokens(l) > 500 {
		t.Fatalf("llms.txt: %d tokens", tokens(l))
	}
	a2, _ := Agents(w, 2000)
	if a != a2 {
		t.Fatal("AGENTS.md no determinista")
	}
}
