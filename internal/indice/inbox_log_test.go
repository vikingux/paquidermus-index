package indice

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogInboxFailures(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "ok.lnd", "# Ok\n\n@nota n-1\ntitulo: Uno\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	errs := []string{
		"a/roto.eml: not a readable message: malformed MIME header line: x",
		"b.pdf: open " + filepath.Join(raiz, "inbox", "b.pdf") + ": permission denied",
	}
	w.LogInboxFailures(errs)
	log := func() string {
		b, err := os.ReadFile(filepath.Join(raiz, Dir, "log.lnd"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	sin := log()
	for _, want := range []string{"codigo: inbox-failed", "archivo: inbox/a/roto.eml", "archivo: inbox/b.pdf", "open inbox/b.pdf: permission denied"} {
		if !strings.Contains(sin, want) {
			t.Errorf("missing %q:\n%s", want, sin)
		}
	}
	if strings.Contains(sin, raiz) {
		t.Fatalf("host path in log:\n%s", sin)
	}
	// identical failures (the 10-minute retry) are written once
	w.LogInboxFailures(errs)
	if strings.Count(log(), "codigo: inbox-failed") != 2 {
		t.Fatalf("not deduped:\n%s", log())
	}
	// Memory Defense on: the secret in the message is redacted before it reaches log.lnd
	w.Defensa = ConfigDefensa{Modo: DefensaBlock}
	w.LogInboxFailures([]string{"d.txt: rejected, contact ops@example.invalid"})
	con := log()
	if strings.Contains(con, "ops@example.invalid") || !strings.Contains(con, "[REDACTED:") {
		t.Fatalf("not redacted:\n%s", con)
	}
	v := os.Getenv("LND_CHECK")
	if _, err := os.Stat(v); err == nil {
		if o, err := exec.Command("python3", v, "--estricto", filepath.Join(raiz, Dir, "log.lnd")).CombinedOutput(); err != nil || !strings.Contains(string(o), " 0 errores") {
			t.Fatalf("--estricto: %v\n%s", err, o)
		}
	}
}
