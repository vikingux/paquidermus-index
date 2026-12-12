package indice

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefreshWarningsAndLog(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "ok.lnd", "# Ok\n\n@tarea t-1\ntitulo: Uno\n@@\n")
	escribir(t, raiz, "dup.lnd", "# Dup\n\n@tarea t-2\ntitulo: A\n@@\n\n@tarea t-2\ntitulo: B\n@@\n")
	escribir(t, raiz, "roto.lnd", "# Roto\n\n@nota n-1\ncuerpo::\nsin cierre\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	ws := w.Refresh()
	codes := map[string]bool{}
	for _, x := range ws {
		codes[x.Code] = true
	}
	if !codes["duplicate-id"] || !codes["LND-SYN-002"] {
		t.Fatalf("warnings: %+v", ws)
	}
	// still answers
	if res, _, err := w.Consulta(Filtro{Texto: "Uno"}); err != nil || len(res) != 1 {
		t.Fatalf("query must still work: %v %d", err, len(res))
	}
	lp := filepath.Join(raiz, Dir, "log.lnd")
	log1, err := os.ReadFile(lp)
	if err != nil || strings.Count(string(log1), "@evento ") != len(ws) {
		t.Fatalf("log: %v\n%s", err, log1)
	}
	// dedupe: same warnings again → log unchanged
	w.Refresh()
	log2, _ := os.ReadFile(lp)
	if string(log1) != string(log2) {
		t.Fatal("identical warnings must not be re-logged")
	}
	// unreadable file
	escribir(t, raiz, "bloqueado.lnd", "# X\n")
	os.Chmod(filepath.Join(raiz, "bloqueado.lnd"), 0)
	defer os.Chmod(filepath.Join(raiz, "bloqueado.lnd"), 0o644)
	if os.Getuid() != 0 {
		found := false
		for _, x := range w.Refresh() {
			found = found || x.Code == "unreadable"
		}
		if !found {
			t.Fatal("unreadable file not reported")
		}
	}
	// cap
	LogMax = 2
	defer func() { LogMax = 500 }()
	w.LogWarnings([]Warning{{File: "z.lnd", Code: "x", Message: "nuevo"}})
	log3, _ := os.ReadFile(lp)
	if n := strings.Count(string(log3), "@evento "); n != 2 {
		t.Fatalf("cap: %d entries", n)
	}
	// log.lnd is valid lnd-1.1 --estricto
	v := os.Getenv("LND_CHECK")
	if _, err := os.Stat(v); err == nil {
		if out, err := exec.Command("python3", v, "--estricto", lp).CombinedOutput(); err != nil || !strings.Contains(string(out), " 0 errores") {
			t.Fatalf("log.lnd --estricto: %v\n%s\n%s", err, out, log3)
		}
	}
	// clean workspace → no warnings
	os.Remove(filepath.Join(raiz, "dup.lnd"))
	os.Remove(filepath.Join(raiz, "roto.lnd"))
	os.Chmod(filepath.Join(raiz, "bloqueado.lnd"), 0o644)
	if ws := w.Refresh(); len(ws) != 0 {
		t.Fatalf("expected no warnings: %+v", ws)
	}
}
