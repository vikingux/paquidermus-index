package lnd

// Rutas relativas seguras (propuesta para el borrador 1.4, CAMBIOS.md del kit §12.4).
// Una ruta de enlace o de archivo es válida si, tras normalizarla, es relativa y queda
// dentro de la raíz del documento. RutaSegura es léxica (no toca el disco); RutaSeguraFS
// además sigue los enlaces simbólicos y rechaza los que salen de la raíz.

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// Motivos de rechazo (los códigos son propuesta: LND-SEC-006 y LND-SEC-007 en 1.4).
const (
	RutaOK        = ""
	RutaVacia     = "vacia"
	RutaAbsoluta  = "absoluta"  // «/x», «\x», «C:\x», «\\host\x», «~/x»
	RutaEsquema   = "esquema"   // «file://», «http:», «javascript:», cualquier «xxx:»
	RutaEscapa    = "escapa"    // tras normalizar empieza por «..»: sale de la raíz
	RutaControl   = "control"   // NUL, controles o barras invertidas
	RutaSimbolico = "simbolico" // un enlace simbólico la lleva fuera de la raíz
	RutaNoExiste  = "no_existe" // el visor muestra «archivo no cargado»
)

var reEsquema = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// RutaSegura normaliza ref (relativa al directorio del documento docDir, ambos relativos a
// la raíz) y devuelve la ruta limpia desde la raíz, o el motivo del rechazo.
func RutaSegura(docDir, ref string) (string, string) {
	r := ref
	if i := strings.IndexAny(r, "#?"); i >= 0 { // «doc.lnd#id», «img.png?v=2»: solo la ruta
		r = r[:i]
	}
	if dec, err := url.PathUnescape(r); err == nil { // «%2e%2e/» es «../»
		r = dec
	}
	if strings.TrimSpace(r) == "" {
		return "", RutaVacia
	}
	for _, c := range r {
		if c == 0 || c == '\\' || unicode.IsControl(c) {
			return "", RutaControl
		}
	}
	switch {
	case strings.HasPrefix(r, "/"), strings.HasPrefix(r, "~"):
		return "", RutaAbsoluta
	case len(r) >= 2 && r[1] == ':' && unicode.IsLetter(rune(r[0])):
		return "", RutaAbsoluta
	case reEsquema.MatchString(r):
		return "", RutaEsquema
	}
	limpia := path.Clean(path.Join(path.Clean("/"+docDir), r)) // «/» = la raíz
	if limpia == "/" {
		return ".", RutaOK
	}
	if !strings.HasPrefix(limpia, "/") || strings.HasPrefix(limpia, "/..") {
		return "", RutaEscapa
	}
	if strings.HasPrefix(path.Clean(path.Join(docDir, r)), "..") {
		return "", RutaEscapa
	}
	return strings.TrimPrefix(limpia, "/"), RutaOK
}

// RutaSeguraFS aplica RutaSegura y luego mira el disco: el destino real (con los enlaces
// simbólicos resueltos) debe seguir dentro de la raíz real.
func RutaSeguraFS(raiz, docDir, ref string) (string, string) {
	rel, motivo := RutaSegura(docDir, ref)
	if motivo != RutaOK {
		return "", motivo
	}
	raizReal, err := filepath.EvalSymlinks(raiz)
	if err != nil {
		return "", RutaNoExiste
	}
	destino := filepath.Join(raizReal, filepath.FromSlash(rel))
	real, err := filepath.EvalSymlinks(destino)
	if err != nil {
		if os.IsNotExist(err) {
			return rel, RutaNoExiste
		}
		return "", RutaSimbolico
	}
	if real != raizReal && !strings.HasPrefix(real, raizReal+string(filepath.Separator)) {
		return "", RutaSimbolico
	}
	return rel, RutaOK
}
