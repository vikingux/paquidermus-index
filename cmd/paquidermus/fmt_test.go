package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/indice"
)

func TestFmtCanonical(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.lnd")
	src := "# Plan\n// perfil: lnd-1.1\n@tarea t-1\ntitulo: Uno\ndescripcion::\nestado: no es clave\n::\n@@\n@cita c-1\ntexto: x\n@@\n"
	want := "# Plan\n// profile: lnd-1.1\n@task t-1\ntitle: Uno\ndescripcion::\nestado: no es clave\n::\n@@\n@cita c-1\ntext: x\n@@\n"
	os.WriteFile(p, []byte(src), 0o600)
	run := func(files []string, canon, check, write bool) (int, string, string) {
		var o, e bytes.Buffer
		c := fmtCanonical(files, canon, check, write, &o, &e)
		return c, o.String(), e.String()
	}
	if c, _, _ := run([]string{p}, false, false, false); c != 2 {
		t.Fatalf("without --canonical: %d", c)
	}
	if c, _, _ := run([]string{p}, true, true, true); c != 2 {
		t.Fatalf("--check with --write: %d", c)
	}
	c, out, errs := run([]string{p}, true, false, false)
	if c != 0 || out != want || !strings.Contains(errs, "LND-FMT-001") {
		t.Fatalf("stdout mode: %d %q %q", c, out, errs)
	}
	if b, _ := os.ReadFile(p); string(b) != src {
		t.Fatal("stdout mode must not touch the file")
	}
	if c, out, _ := run([]string{p}, true, true, false); c != 1 || strings.TrimSpace(out) != p {
		t.Fatalf("--check before: %d %q", c, out)
	}
	if c, _, _ := run([]string{p}, true, false, true); c != 0 {
		t.Fatalf("--write: %d", c)
	}
	b, _ := os.ReadFile(p)
	st, _ := os.Stat(p)
	if string(b) != want || st.Mode().Perm() != 0o600 {
		t.Fatalf("written: %q %v", b, st.Mode())
	}
	if c, out, _ := run([]string{p}, true, true, false); c != 0 || out != "" {
		t.Fatalf("--check after (idempotent): %d %q", c, out)
	}
	os.WriteFile(p, []byte("# x\r@tarea t\r@@\r"), 0o600)
	if c, _, errs := run([]string{p}, true, false, true); c != 1 || !strings.Contains(errs, "carriage") {
		t.Fatalf("bare CR: %d %q", c, errs)
	}
}

// With the logistics pack installed, fmt --canonical also writes pack names in English
// (@embarque → @shipment, destino: → destination:); outside a workspace it leaves them.
func TestFmtCanonicalPacks(t *testing.T) {
	src := "# Envíos\n\n@embarque shp-1\ntitulo: Uno\ndestino: Puerto B\nnaviera: Línea A\n@@\n\n@hito h-1\nembarque: shp-1\nevento: zarpe\nubicacion: Puerto A\n@@\n\n@tarea t-1\ntitulo: Otra\n@@\n"
	want := "# Envíos\n\n@shipment shp-1\ntitle: Uno\ndestination: Puerto B\ncarrier: Línea A\n@@\n\n@milestone h-1\nshipment: shp-1\nevent: zarpe\nlocation: Puerto A\n@@\n\n@task t-1\ntitle: Otra\n@@\n"
	run := func(p string, check, write bool) (int, string) {
		var o, e bytes.Buffer
		c := fmtCanonical([]string{p}, true, check, write, &o, &e)
		return c, o.String()
	}
	// no workspace: the lexicon only
	bare := filepath.Join(t.TempDir(), "a.lnd")
	os.WriteFile(bare, []byte(src), 0o644)
	if _, out := run(bare, false, false); !strings.Contains(out, "@embarque shp-1") || !strings.Contains(out, "destino: Puerto B") || !strings.Contains(out, "@milestone h-1") {
		t.Fatalf("without pack:\n%s", out)
	}
	raiz := t.TempDir()
	if w, err := indice.Init(raiz); err != nil {
		t.Fatal(err)
	} else {
		w.Cerrar()
	}
	if _, _, err := indice.InstalarPack(raiz, "logistica"); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(raiz, "sub"), 0o755)
	p := filepath.Join(raiz, "sub", "a.lnd")
	os.WriteFile(p, []byte(src), 0o644)
	if c, out := run(p, false, false); c != 0 || out != want {
		t.Fatalf("with pack: %d\n%s", c, out)
	}
	if c, _ := run(p, false, true); c != 0 {
		t.Fatalf("--write: %d", c)
	}
	if c, out := run(p, true, false); c != 0 || out != "" {
		t.Fatalf("idempotent: %d %q", c, out)
	}
}
