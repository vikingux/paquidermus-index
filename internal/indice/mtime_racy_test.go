package indice

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two rewrites with the same byte size and the same mtime (same filesystem
// tick) must not hide the second one from an incremental scan.
func TestScanIncrementalMismoTamanoMismoMtime(t *testing.T) {
	raiz := t.TempDir()
	const ruta = "r.lnd"
	v1 := "# R\n// perfil: lnd-1.1\n\n@nota r-1\ntitulo: version AAAA\n@@\n"
	v2 := "# R\n// perfil: lnd-1.1\n\n@nota r-1\ntitulo: version BBBB\n@@\n"
	if len(v1) != len(v2) {
		t.Fatal("test setup: sizes differ")
	}
	escribir(t, raiz, ruta, v1)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(raiz, ruta)
	st, _ := os.Stat(abs)
	mt := st.ModTime()

	escribir(t, raiz, ruta, v2)
	if err := os.Chtimes(abs, mt, mt); err != nil { // same tick as the first write
		t.Fatal(err)
	}
	r, err := w.Scan(".", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Cambiados != 1 {
		t.Fatalf("rewrite with same size+mtime was skipped: %s", r)
	}
	if v, err := w.Verificar(); err != nil || !v.Iguales {
		t.Fatalf("incremental != from scratch: %+v %v", v, err)
	}

	// Once the mtime is no longer racy, the file is skipped again.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(abs, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Scan(".", false); err != nil { // re-hash, store the real mtime
		t.Fatal(err)
	}
	r, _ = w.Scan(".", false)
	if r.SinCambios != 1 || r.Cambiados != 0 {
		t.Fatalf("stable file should be skipped: %s", r)
	}
}
