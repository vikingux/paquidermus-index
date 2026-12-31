// Trinquete de deuda heredada (.lnd-baseline), en Go.
//
// El corpus anterior a la v1.2 trae avisos en modo estricto. Si el CI los
// tratase como errores, nadie podría mergear y la salida fácil sería inventar
// fuentes para pasar el lint. El baseline congela esa deuda por archivo y por
// hash: el trinquete solo muerde a lo que se toca o se crea.
//
// Formato (JSON, una entrada por archivo):
//
//	{"version": 1, "corte": "2026-12-31",
//	 "archivos": {"ruta/relativa.lnd": {"sha256": "…", "estricto": 52}}}
package lnd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// NombreBaseline es el fichero que congela la deuda heredada.
const NombreBaseline = ".lnd-baseline"

// EntradaBaseline es un archivo congelado: su huella y cuántos avisos tenía.
type EntradaBaseline struct {
	SHA256   string `json:"sha256"`
	Estricto int    `json:"estricto"`
}

// Baseline es el contenido de .lnd-baseline.
type Baseline struct {
	Version  int                        `json:"version"`
	Corte    string                     `json:"corte"`
	Archivos map[string]EntradaBaseline `json:"archivos"`
}

// LeerBaseline carga el .lnd-baseline de una raíz. Si no existe devuelve un
// baseline vacío (sin trinquete: todo cuenta, fail-closed).
func LeerBaseline(raiz string) (Baseline, error) {
	vacio := Baseline{Version: 1, Archivos: map[string]EntradaBaseline{}}
	raw, err := os.ReadFile(filepath.Join(raiz, NombreBaseline))
	if os.IsNotExist(err) {
		return vacio, nil
	}
	if err != nil {
		return vacio, err
	}
	b := vacio
	if err := json.Unmarshal(raw, &b); err != nil {
		return vacio, fmt.Errorf("%s: %w", NombreBaseline, err)
	}
	if b.Archivos == nil {
		b.Archivos = map[string]EntradaBaseline{}
	}
	return b, nil
}

// Congelado dice si un archivo está en el baseline **y su sha256 no cambió**.
// Si se tocó, deja de estar congelado y cuenta entero: así el trinquete muerde
// también al que edita un documento legacy y le añade deuda.
func (b Baseline) Congelado(ruta string, raiz string) bool {
	p, err := filepath.Abs(ruta)
	if err != nil {
		return false
	}
	r, err := filepath.Abs(raiz)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(r, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	meta, ok := b.Archivos[filepath.ToSlash(rel)]
	if !ok {
		return false
	}
	huella, err := Sha256Archivo(p)
	if err != nil {
		return false
	}
	return strings.EqualFold(meta.SHA256, huella)
}

// Sha256Archivo es la huella hex de un archivo.
func Sha256Archivo(ruta string) (string, error) {
	raw, err := os.ReadFile(ruta)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// ArchivosLND devuelve los .lnd de una raíz, saltando .git y .paquidermus.
func ArchivosLND(raiz string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(raiz, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			n := d.Name()
			if n == ".git" || n == ".paquidermus" || n == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(p), ".lnd") {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// GenerarBaseline recorre la raíz, cuenta los avisos en modo estricto de cada
// .lnd con deuda y escribe el .lnd-baseline.
func GenerarBaseline(raiz, corte string) (Baseline, error) {
	raizAbs, err := filepath.Abs(raiz)
	if err != nil {
		return Baseline{}, err
	}
	fs, err := ArchivosLND(raizAbs)
	if err != nil {
		return Baseline{}, err
	}
	b := Baseline{Version: 1, Corte: corte, Archivos: map[string]EntradaBaseline{}}
	for _, f := range fs {
		src, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		r := Validate(string(src), ValidateOpts{Strict: true})
		if r.Errores == 0 {
			continue
		}
		huella, err := Sha256Archivo(f)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(raizAbs, f)
		if err != nil {
			continue
		}
		b.Archivos[filepath.ToSlash(rel)] = EntradaBaseline{SHA256: huella, Estricto: r.Errores}
	}
	cuerpo, err := json.MarshalIndent(b, "", " ")
	if err != nil {
		return b, err
	}
	cuerpo = append(cuerpo, '\n')
	if err := os.WriteFile(filepath.Join(raizAbs, NombreBaseline), cuerpo, 0o644); err != nil {
		return b, err
	}
	return b, nil
}

// VerificarBaseline devuelve las entradas del baseline cuyo archivo cambió
// (deuda heredada tocada). Un archivo borrado no es regresión: la deuda baja.
func (b Baseline) VerificarBaseline(raiz string) ([]string, error) {
	raizAbs, err := filepath.Abs(raiz)
	if err != nil {
		return nil, err
	}
	var tocados []string
	for rel, meta := range b.Archivos {
		p := filepath.Join(raizAbs, filepath.FromSlash(rel))
		if _, err := os.Stat(p); os.IsNotExist(err) {
			continue
		}
		huella, err := Sha256Archivo(p)
		if err != nil {
			continue
		}
		if !strings.EqualFold(huella, meta.SHA256) {
			tocados = append(tocados, rel)
		}
	}
	sort.Strings(tocados)
	return tocados, nil
}
