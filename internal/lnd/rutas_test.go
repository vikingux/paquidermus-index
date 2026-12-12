package lnd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRutaSegura(t *testing.T) {
	casos := []struct{ dir, ref, want, motivo string }{
		{"docs", "img/a.png", "docs/img/a.png", RutaOK},
		{"docs", "./img//a.png", "docs/img/a.png", RutaOK},
		{"docs", "../assets/b.png", "assets/b.png", RutaOK}, // «..» que no sale de la raíz
		{"docs", "otro.lnd#n-1", "docs/otro.lnd", RutaOK},
		{"", "a/../b.lnd", "b.lnd", RutaOK},
		{"docs", "../../fuera.md", "", RutaEscapa},
		{"", "../x", "", RutaEscapa},
		{"docs", "%2e%2e/%2e%2e/etc/passwd", "", RutaEscapa},
		{"docs", "/etc/passwd", "", RutaAbsoluta},
		{"docs", "~/notas.lnd", "", RutaAbsoluta},
		{"docs", "C:/Windows/x", "", RutaAbsoluta},
		{"docs", `..\..\x`, "", RutaControl},
		{"docs", `\\host\share`, "", RutaControl},
		{"docs", "file:///etc/passwd", "", RutaEsquema},
		{"docs", "https://ejemplo.invalid/a", "", RutaEsquema},
		{"docs", "javascript:alert(1)", "", RutaEsquema},
		{"docs", "a\x00b", "", RutaControl},
		{"docs", "", "", RutaVacia},
	}
	for _, c := range casos {
		got, m := RutaSegura(c.dir, c.ref)
		if got != c.want || m != c.motivo {
			t.Errorf("RutaSegura(%q, %q) = %q, %q; quiero %q, %q", c.dir, c.ref, got, m, c.want, c.motivo)
		}
	}
}

func TestRutaSeguraFSEnlaceSimbolico(t *testing.T) {
	base := t.TempDir()
	raiz := filepath.Join(base, "raiz")
	fuera := filepath.Join(base, "fuera")
	os.MkdirAll(filepath.Join(raiz, "docs"), 0o755)
	os.MkdirAll(fuera, 0o755)
	os.WriteFile(filepath.Join(raiz, "docs", "a.png"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(fuera, "secreto.txt"), []byte("x"), 0o644)
	if err := os.Symlink(fuera, filepath.Join(raiz, "docs", "salida")); err != nil {
		t.Skip("sin enlaces simbólicos:", err)
	}
	os.Symlink(filepath.Join(raiz, "docs", "a.png"), filepath.Join(raiz, "docs", "dentro.png"))
	for ref, want := range map[string]string{
		"a.png": RutaOK, "dentro.png": RutaOK, "salida/secreto.txt": RutaSimbolico, "falta.png": RutaNoExiste, "../../x": RutaEscapa,
	} {
		if _, m := RutaSeguraFS(raiz, "docs", ref); m != want {
			t.Errorf("RutaSeguraFS(%q) = %q, quiero %q", ref, m, want)
		}
	}
}
