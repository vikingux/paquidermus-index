package indice

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// integrity build/verify cover the .lnd entries of archives when «zip: yes» (opt-in).
func TestIntegrityZip(t *testing.T) {
	w, priv, pub := wsInteg(t)
	zipEnDisco(t, w.Raiz, "arch/pack.zip", [2]string{"in/a.lnd", "@note z-1\ntitle: One\n@@\n\n@note z-2\ntitle: Two\n@@\n"}, [2]string{"../fuera.lnd", "@note z-9\n@@\n"})
	// off by default: archives are not in the manifest
	m, _, err := w.BuildIntegrity(priv, "")
	if err != nil || len(m.Files) != 2 {
		t.Fatalf("zip off: %d files, %v", len(m.Files), err)
	}
	w.Zip = true
	mustScan(w)
	m, _, err = w.BuildIntegrity(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	var e *IntegrityEntry
	for i := range m.Files {
		if m.Files[i].Path == "arch/pack.zip!/in/a.lnd" {
			e = &m.Files[i]
		}
		if strings.Contains(m.Files[i].Path, "fuera") {
			t.Fatal("a refused entry must not be in the manifest")
		}
	}
	if len(m.Files) != 3 || e == nil || len(e.Blocks) != 2 || e.Blocks[0].Key != "z-1" {
		t.Fatalf("manifest: %+v", m.Files)
	}
	if r := verificar(t, w, pub, false); r.Status != IntegrityOK {
		t.Fatalf("clean: %s", cambios(r))
	}
	zipEnDisco(t, w.Raiz, "arch/pack.zip", [2]string{"in/a.lnd", "@note z-1\ntitle: One changed\n@@\n\n@note z-2\ntitle: Two\n@@\n"})
	if r := verificar(t, w, pub, false); r.Status != IntegrityModified || cambios(r) != "modified arch/pack.zip!/in/a.lnd#, modified arch/pack.zip!/in/a.lnd#z-1" {
		t.Fatalf("modified: %s", cambios(r))
	}
	os.WriteFile(filepath.Join(w.Raiz, "arch/pack.zip"), []byte("not a zip anymore"), 0o644)
	if r := verificar(t, w, pub, false); cambios(r) != "removed arch/pack.zip!/in/a.lnd#" {
		t.Fatalf("broken archive: %s", cambios(r))
	}
}
