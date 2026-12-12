package indice

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// zipEnDisco writes a synthetic archive (name -> content) under the workspace.
func zipEnDisco(t *testing.T, raiz, ruta string, ents ...[2]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range ents {
		f, err := zw.Create(e[0])
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(e[1]))
	}
	zw.Close()
	escribir(t, raiz, ruta, buf.String())
}

func codigos(ws []Warning) string {
	var s []string
	for _, w := range ws {
		s = append(s, w.Code+":"+w.File)
	}
	return strings.Join(s, " ")
}

func TestZipIndexaVirtual(t *testing.T) {
	w := nuevo(t)
	w.Zip = true
	var nested bytes.Buffer
	zw := zip.NewWriter(&nested)
	f, _ := zw.Create("deep.lnd")
	f.Write([]byte("@nota z-deep\ntitulo: zipprofundo\n@@\n"))
	zw.Close()
	zipEnDisco(t, w.Raiz, "arch/pack.zip",
		[2]string{"docs/a.lnd", "# A\n\n@nota z-1\ntitulo: zipunico visible\n@@\n\n@nota z-2\noculto: si\ntitulo: zipoculto\n@@\n"},
		[2]string{".hidden/x.lnd", "@nota z-h\ntitulo: zipdot\n@@\n"},
		[2]string{"../evil.lnd", "@nota z-e\ntitulo: zipevil\n@@\n"},
		[2]string{"inner/nested.zip", nested.String()},
		[2]string{"readme.txt", "zipunico not an lnd"},
	)
	r, err := w.Scan(".", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Nuevos != 1 {
		t.Fatalf("one inner file expected: %s", r)
	}
	c := codigos(r.Avisos)
	for _, x := range []string{"zip-entry-rejected:arch/pack.zip!/../evil.lnd", "zip-entry-rejected:arch/pack.zip!/inner/nested.zip"} {
		if !strings.Contains(c, x) {
			t.Errorf("missing %s in %s", x, c)
		}
	}
	res, _, err := w.Consulta(Filtro{Texto: "zipunico", Max: 10})
	if err != nil || len(res) != 1 || res[0].Ruta != "arch/pack.zip!/docs/a.lnd" || res[0].ID != "z-1" {
		t.Fatalf("virtual path: %+v %v", res, err)
	}
	for _, q := range []string{"zipoculto", "zipdot", "zipevil", "zipprofundo"} {
		if res, _, _ := w.Consulta(Filtro{Texto: q, Max: 10}); len(res) != 0 {
			t.Errorf("%s must not be found: %+v", q, res)
		}
	}
	if b, err := w.LeerFuente("arch/pack.zip!/docs/a.lnd"); err != nil || !strings.Contains(string(b), "zipunico") {
		t.Fatalf("LeerFuente: %v", err)
	}
	if _, err := w.LeerFuente("arch/pack.zip!/../evil.lnd"); err == nil {
		t.Fatal("a rejected entry must not be readable")
	}
	// unchanged archive: not re-read
	if r, _ := w.Scan(".", false); r.SinCambios != 3 || r.Nuevos+r.Cambiados+r.Borrados != 0 {
		t.Fatalf("second pass: %s", r)
	}
	// archive rewritten without the file: its rows go
	zipEnDisco(t, w.Raiz, "arch/pack.zip", [2]string{"otro.lnd", "@nota z-9\ntitulo: zipnuevo\n@@\n"})
	viejo := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(w.Raiz, "arch/pack.zip"), viejo, viejo)
	if r, _ := w.Scan(".", false); r.Nuevos != 1 || r.Borrados != 1 {
		t.Fatalf("rewrite: %s", r)
	}
	if res, _, _ := w.Consulta(Filtro{Texto: "zipnuevo", Max: 10}); len(res) != 1 || res[0].Ruta != "arch/pack.zip!/otro.lnd" {
		t.Fatalf("after rewrite: %+v", res)
	}
	// a fresh scan reads archives again; removing it drops everything
	if r, _ := w.Scan(".", true); r.Nuevos != 3 {
		t.Fatalf("fresh: %s", r)
	}
	os.Remove(filepath.Join(w.Raiz, "arch/pack.zip"))
	if r, _ := w.Scan(".", false); r.Borrados != 1 {
		t.Fatalf("removed: %s", r)
	}
}

func TestZipDefensaYConfig(t *testing.T) {
	w := wsDefensa(t, "redact", "")
	w.Zip = true
	zipEnDisco(t, w.Raiz, "z.zip", [2]string{"ops.lnd", docDefensa()})
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	var n int
	w.DB.QueryRow("SELECT count(*) FROM bloque WHERE ruta = 'z.zip!/ops.lnd'").Scan(&n)
	if n == 0 {
		t.Fatal("inner file not indexed")
	}
	if strings.Contains(volcado(t, w), fxAWS) {
		t.Fatal("Memory Defense must apply to content inside archives")
	}
	// limits and the switch come from config.lnd
	configurarDefensa(t, w, "redact", "zip_max_entries: 0x\nzip_max_entry: 1KiB\n")
	if w.ZipLim.MaxEntry != 1024 || len(w.AvisosConfig) == 0 {
		t.Fatalf("config: %+v %v", w.ZipLim, w.AvisosConfig)
	}
	configurarDefensa(t, w, "redact", "zip: no\n")
	if r, _ := w.Scan(".", false); w.Zip || r.Borrados != 1 {
		t.Fatalf("zip: no must drop inner files: %s", r)
	}
}

func TestZipLimitesEnScan(t *testing.T) {
	w := nuevo(t)
	w.Zip = true
	w.ZipLim.MaxEntries = 2
	zipEnDisco(t, w.Raiz, "muchos.zip", [2]string{"a.lnd", "@nota a\n@@\n"}, [2]string{"b.lnd", "@nota b\n@@\n"}, [2]string{"c.lnd", "@nota c\n@@\n"})
	zipEnDisco(t, w.Raiz, "bomba.zip", [2]string{"cero.lnd", string(make([]byte, 4<<20))}, [2]string{"ok.lnd", "@nota zipok\n@@\n"})
	escribir(t, w.Raiz, "roto.zip", "not a zip at all")
	r, err := w.Scan(".", false)
	if err != nil {
		t.Fatal(err)
	}
	c := codigos(r.Avisos)
	for _, x := range []string{"zip-rejected:muchos.zip", "zip-entry-rejected:bomba.zip!/cero.lnd", "zip-rejected:roto.zip"} {
		if !strings.Contains(c, x) {
			t.Errorf("missing %s in %s", x, c)
		}
	}
	if r.Nuevos != 1 {
		t.Fatalf("only bomba.zip!/ok.lnd: %s", r)
	}
}
