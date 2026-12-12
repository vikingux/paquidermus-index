package indice

// Validación de bloques contra los tipos de los packs (borrador lnd-1.4 §6): el índice guarda
// en «diag» los avisos de esquema.Validar (LND-ESQ-020 clave no declarada, LND-ESQ-021 valor
// fuera del conjunto cerrado). Se recalculan al re-derivar, así que activar o cambiar un pack
// no obliga a re-parsear. Nunca bloquean: el bloque se indexa igual.

import (
	"fmt"
	"os"
	"paquidermus/internal/atomicfs"
	"path/filepath"

	"paquidermus/esquema"
)

// SchemaDiag: un aviso de validación de un bloque indexado.
type SchemaDiag struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Code    string `json:"code"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

// SchemaDiags devuelve los avisos de validación, por archivo y línea.
func (w *Workspace) SchemaDiags() ([]SchemaDiag, error) {
	rows, err := w.DB.Query(`SELECT b.ruta, b.linea, coalesce(b.id,''), b.tipo, d.codigo, d.campo, d.mensaje
		FROM diag d JOIN bloque b ON b.n = d.n ORDER BY b.ruta, b.linea, d.codigo, d.campo`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SchemaDiag{}
	for rows.Next() {
		var x SchemaDiag
		if err := rows.Scan(&x.File, &x.Line, &x.ID, &x.Type, &x.Code, &x.Field, &x.Message); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (w *Workspace) avisosEsquema() []Warning {
	ds, err := w.SchemaDiags()
	if err != nil {
		return nil
	}
	var out []Warning
	for _, d := range ds {
		out = append(out, Warning{File: d.File, ID: d.ID, Code: d.Code, Message: fmt.Sprintf("line %d: %s", d.Line, d.Message)})
	}
	return out
}

// InstalarPack copia un pack del binario (por id o alias) a .paquidermus/packs/ID.lnd.
// Idempotente: mismo contenido ⇒ no reescribe. No toca pack.lock: eso es «schema lock».
func InstalarPack(raiz, nombre string) (esquema.PackIncluido, bool, error) {
	p, ok := esquema.PackIncluidoPor(nombre)
	if !ok {
		return p, false, fmt.Errorf("no built-in pack %q (see `paquidermus schema packs`)", nombre)
	}
	dir := filepath.Join(raiz, Dir, PacksDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return p, false, err
	}
	ruta := filepath.Join(dir, p.ID+".lnd")
	if b, err := os.ReadFile(ruta); err == nil && string(b) == p.Source {
		return p, false, nil
	}
	return p, true, atomicfs.WriteFile(ruta, []byte(p.Source), 0o644)
}
