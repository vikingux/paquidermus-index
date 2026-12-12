package indice

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"paquidermus/internal/lnd"
)

// Resumen de un scan.
type Resumen struct {
	Archivos   int `json:"files"`
	SinCambios int `json:"unchanged"`
	Cambiados  int `json:"changed"`
	Nuevos     int `json:"new"`
	Borrados   int `json:"deleted"`
	Bloques    int `json:"blocks_reindexed"`
	// Memory Defense (defensa.go): blocks with findings redacted / left out of the index in this scan.
	Redactados int       `json:"redacted_blocks,omitempty"`
	Bloqueados int       `json:"blocked_blocks,omitempty"`
	Eventos    []Evento  `json:"events"`
	Avisos     []Warning `json:"warnings,omitempty"`
}

// Evento de cambio de un bloque o archivo. Cambio holds one of the Change* values.
type Evento struct {
	N      int64  `json:"n"`
	Ruta   string `json:"path"`
	ID     string `json:"id"`
	Cambio string `json:"change"`
	TS     int64  `json:"ts"`
}

// Change kinds as exposed (JSON, CLI, MCP). The evento table keeps the values it always
// stored (archivo_alta, alta, cambio, baja, archivo_baja); cambioPublico maps them when an
// Evento is built, so an existing index needs no rebuild.
const (
	ChangeFileAdded   = "file_added"
	ChangeAdded       = "added"
	ChangeChanged     = "changed"
	ChangeDeleted     = "deleted"
	ChangeFileDeleted = "file_deleted"
	ChangeTombstone   = "tombstone" // an @tumba block (1.4 draft §15.4); never stored
)

var cambiosPublicos = map[string]string{"archivo_alta": ChangeFileAdded, "alta": ChangeAdded, "cambio": ChangeChanged,
	"baja": ChangeDeleted, "archivo_baja": ChangeFileDeleted}

func cambioPublico(s string) string {
	if v, ok := cambiosPublicos[s]; ok {
		return v
	}
	return s
}

func (r Resumen) String() string {
	s := fmt.Sprintf("%d files · %d unchanged · %d new · %d changed · %d deleted · %d blocks reindexed · %d events",
		r.Archivos, r.SinCambios, r.Nuevos, r.Cambiados, r.Borrados, r.Bloques, len(r.Eventos))
	if r.Redactados+r.Bloqueados > 0 {
		s += fmt.Sprintf(" · memory defense: %d blocks redacted, %d blocked", r.Redactados, r.Bloqueados)
	}
	return s
}

// racyVentana is how recent a file's mtime must be, relative to the moment it
// is indexed, for the (size, mtime) pair to be unreliable as a change check.
// Two rewrites of the same byte size inside one filesystem timestamp tick
// (a few ms on ext4, up to 2 s on FAT) look identical. Same idea as git's
// "racily clean" entries.
const racyVentana = 2 * time.Second

// mtimeGuardado returns the mtime to store for a file just read. A racy mtime
// is stored as 0 so the next incremental scan never matches it, re-hashes the
// file and (if the content is unchanged and no longer racy) stores the real one.
func mtimeGuardado(st fs.FileInfo, ahora time.Time) int64 {
	if ahora.Sub(st.ModTime()) < racyVentana {
		return 0
	}
	return st.ModTime().UnixNano()
}

type infoArchivo struct {
	tamano, mtime int64
	sha           string
}

// Listar devuelve las rutas relativas .lnd bajo sub (relativo a la raíz), ordenadas.
func (w *Workspace) Listar(sub string) ([]string, error) {
	out, _, err := w.listar(sub)
	return out, err
}

// listar: the .lnd files and, when zip indexing is on, the .zip archives under sub.
func (w *Workspace) listar(sub string) ([]string, []string, error) {
	base := filepath.Join(w.Raiz, filepath.FromSlash(sub))
	var out, zips []string
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel := w.Rel(p)
		if p != base && w.ignorado(rel, d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if w.esLND(d.Name()) {
				out = append(out, rel)
			} else if w.Zip && strings.EqualFold(filepath.Ext(d.Name()), ".zip") {
				zips = append(zips, rel)
			}
		}
		return nil
	})
	sort.Strings(out)
	sort.Strings(zips)
	return out, zips, err
}

type statRes struct {
	fi  os.FileInfo
	err error
}

// statTodos: os.Stat of every file, in parallel (a refresh with no changes is mostly these
// syscalls at 20k files); results in the order of files.
func (w *Workspace) statTodos(files []string) []statRes {
	out := make([]statRes, len(files))
	n := min(runtime.GOMAXPROCS(0), 8)
	if len(files) < 256 {
		n = 1
	}
	var wg sync.WaitGroup
	for k := 0; k < n; k++ {
		wg.Add(1)
		go func(k int) {
			defer wg.Done()
			for i := k; i < len(files); i += n {
				out[i].fi, out[i].err = os.Stat(filepath.Join(w.Raiz, filepath.FromSlash(files[i])))
			}
		}(k)
	}
	wg.Wait()
	return out
}

// Scan indexa en incremental (salta por tamaño+mtime; si cambió, compara sha256).
// sub limita el recorrido a una subcarpeta; fresh borra todo antes.
func (w *Workspace) Scan(sub string, fresh bool) (Resumen, error) {
	var r Resumen
	if sub == "" {
		sub = "."
	}
	sub = filepath.ToSlash(filepath.Clean(sub))
	files, zips, err := w.listar(sub)
	if err != nil {
		return r, err
	}
	// A change of Memory Defense mode, kinds or rules re-reads every file once, even if unchanged.
	huella := w.Defensa.huella()
	meta := w.meta("defensa")
	if meta == "" {
		meta = DefensaOff
	}
	forzar := meta != huella
	tx, err := w.DB.Begin()
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	if fresh {
		for _, q := range []string{"DELETE FROM archivo", "DELETE FROM bloque", "DELETE FROM faceta", "DELETE FROM rel", "DELETE FROM diag", "DELETE FROM bloque_fts", "DELETE FROM defensa"} {
			if _, err := tx.Exec(q); err != nil {
				return r, err
			}
		}
		tx.Exec("DELETE FROM autor")
		tx.Exec("DELETE FROM meta WHERE k='blame_head'")
	}
	prev := map[string]infoArchivo{}
	rows, err := tx.Query("SELECT ruta, tamano, mtime, sha256 FROM archivo")
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var ruta string
		var ia infoArchivo
		rows.Scan(&ruta, &ia.tamano, &ia.mtime, &ia.sha)
		prev[ruta] = ia
	}
	rows.Close()
	ts := w.Ahora().Unix()
	ev := func(ruta, id, cambio string) {
		res, err := tx.Exec("INSERT INTO evento(ruta,id,cambio,ts) VALUES(?,?,?,?)", ruta, id, cambio, ts)
		if err == nil {
			n, _ := res.LastInsertId()
			r.Eventos = append(r.Eventos, Evento{n, ruta, id, cambioPublico(cambio), ts})
		}
	}
	ahoraFS := time.Now() // wall clock: compared with file mtimes, not w.Ahora (injectable)
	vistos := map[string]bool{}
	var reindexados []string
	// indexar: one file's bytes (from disk or from inside a .zip) into the index.
	indexar := func(ruta string, b []byte, st os.FileInfo) error {
		p, existe := prev[ruta]
		h := sha(string(b))
		if !forzar && existe && p.sha == h {
			tx.Exec("UPDATE archivo SET tamano=?, mtime=? WHERE ruta=?", st.Size(), mtimeGuardado(st, ahoraFS), ruta)
			r.SinCambios++
			return nil
		}
		viejos := map[string]string{}
		if existe {
			viejos = hashesBloques(tx, ruta)
			if err := borrarArchivo(tx, ruta); err != nil {
				return err
			}
			r.Cambiados++
		} else {
			r.Nuevos++
		}
		nuevos, nb, items, err := w.insertarArchivo(tx, ruta, string(b), st.Size(), mtimeGuardado(st, ahoraFS), h)
		if err != nil {
			return fmt.Errorf("%s: %w", ruta, err)
		}
		for _, it := range items {
			if it.Action == AccionBloqueado {
				r.Bloqueados++
				// kinds and counts only: the finding itself is never logged
				r.Avisos = append(r.Avisos, Warning{File: ruta, ID: it.ID, Code: "memory-defense-blocked", Message: fmt.Sprintf("block at line %d not indexed (%s)", it.Line, it.tipos())})
			} else {
				r.Redactados++
			}
		}
		r.Bloques += nb
		reindexados = append(reindexados, ruta)
		if !existe {
			ev(ruta, "", "archivo_alta")
		}
		for _, k := range ordenadas(nuevos) {
			if old, ok := viejos[k]; !ok {
				if existe {
					ev(ruta, k, "alta")
				}
			} else if old != nuevos[k] {
				ev(ruta, k, "cambio")
			}
		}
		for _, k := range ordenadas(viejos) {
			if _, ok := nuevos[k]; !ok {
				ev(ruta, k, "baja")
			}
		}
		return nil
	}
	stats := w.statTodos(files)
	for i, ruta := range files {
		vistos[ruta] = true
		r.Archivos++
		st, err := stats[i].fi, stats[i].err
		if err != nil {
			r.Avisos = append(r.Avisos, Warning{File: ruta, Code: "unreadable", Message: err.Error()})
			continue
		}
		p, existe := prev[ruta]
		if !forzar && existe && p.mtime != 0 && p.tamano == st.Size() && p.mtime == st.ModTime().UnixNano() {
			r.SinCambios++
			continue
		}
		b, err := os.ReadFile(filepath.Join(w.Raiz, filepath.FromSlash(ruta)))
		if err != nil {
			r.Avisos = append(r.Avisos, Warning{File: ruta, Code: "unreadable", Message: err.Error()})
			continue
		}
		if err := indexar(ruta, b, st); err != nil {
			return r, err
		}
	}
	for _, z := range zips {
		if err := w.scanZip(tx, z, forzar || fresh, prev, vistos, &r, indexar, ahoraFS); err != nil {
			return r, err
		}
	}
	if err := olvidarZips(tx, sub, zips); err != nil {
		return r, err
	}
	for _, ruta := range ordenadas(prev) {
		dentro := sub == "." || ruta == sub || strings.HasPrefix(ruta, sub+"/")
		if dentro && !vistos[ruta] {
			if err := borrarArchivo(tx, ruta); err != nil {
				return r, err
			}
			r.Borrados++
			ev(ruta, "", "archivo_baja")
		}
	}
	if fresh || r.Nuevos+r.Cambiados+r.Borrados > 0 {
		bumpGen(tx)
	}
	if err := tx.Commit(); err != nil {
		return r, err
	}
	if sub == "." {
		w.setMeta("defensa", huella)
		if forzar && w.Defensa.activo() {
			// the index may hold the raw text from before: drop it from FTS segments, free pages and WAL
			if err := w.compactar(); err != nil {
				r.Avisos = append(r.Avisos, Warning{Code: "memory-defense-compact", Message: "could not compact index.db after enabling Memory Defense; run «paquidermus scan --fresh» on a new index.db: " + err.Error()})
			}
		}
	}
	if w.GitBlame {
		r.Avisos = append(r.Avisos, w.blame(reindexados)...)
	}
	return r, nil
}

func ordenadas[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// clave de evento: id del bloque o «#ord» si no tiene.
func claveBloque(id string, ord int) string {
	if id != "" {
		return id
	}
	return fmt.Sprintf("#%d", ord)
}

func hashesBloques(tx *sql.Tx, ruta string) map[string]string {
	m := map[string]string{}
	rows, err := tx.Query("SELECT id, ord, hash, tipo_crudo FROM bloque WHERE ruta=?", ruta)
	if err != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var id, h, tc string
		var ord int
		rows.Scan(&id, &ord, &h, &tc)
		if tc == "md" {
			continue // los tramos sueltos no generan eventos
		}
		m[claveBloque(id, ord)] = h
	}
	return m
}

func borrarArchivo(tx *sql.Tx, ruta string) error {
	for _, q := range []string{
		"DELETE FROM bloque_fts WHERE rowid IN (SELECT n FROM bloque WHERE ruta=?)",
		"DELETE FROM faceta WHERE n IN (SELECT n FROM bloque WHERE ruta=?)",
		"DELETE FROM rel WHERE n IN (SELECT n FROM bloque WHERE ruta=?)",
		"DELETE FROM diag WHERE n IN (SELECT n FROM bloque WHERE ruta=?)",
		"DELETE FROM autor WHERE n IN (SELECT n FROM bloque WHERE ruta=?)",
		"DELETE FROM defensa WHERE ruta=?",
		"DELETE FROM bloque WHERE ruta=?",
		"DELETE FROM archivo WHERE ruta=?",
	} {
		if _, err := tx.Exec(q, ruta); err != nil {
			return err
		}
	}
	return nil
}

func (w *Workspace) insertarArchivo(tx *sql.Tx, ruta, src string, tamano, mtime int64, h string) (map[string]string, int, []ItemDefensa, error) {
	src, items := w.defender(ruta, src) // Memory Defense: before anything is parsed, stored or derived
	for _, it := range items {
		if _, err := tx.Exec("INSERT INTO defensa(ruta,linea,id,accion,tipos) VALUES(?,?,?,?,?)", ruta, it.Line, it.ID, it.Action, it.tipos()); err != nil {
			return nil, 0, nil, err
		}
	}
	d := lnd.Parse(src)
	diags, _ := json.Marshal(d.Diags)
	if d.Diags == nil {
		diags = []byte("[]")
	}
	if _, err := tx.Exec("INSERT INTO archivo(ruta,doc_id,titulo,tamano,mtime,sha256,perfil,bloques,diags,ambito) VALUES(?,?,?,?,?,?,?,?,?,?)",
		ruta, d.DocID(), d.Titulo(), tamano, mtime, h, d.Perfil(), len(d.Bloques), string(diags), d.Ambito()); err != nil {
		return nil, 0, nil, err
	}
	hs := map[string]string{}
	stmt, err := tx.Prepare("INSERT INTO bloque(ruta,ord,id,tipo_crudo,tipo,familia,titulo,props,cuerpo,texto,linea,linea_fin,hash,ancla,oculto) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)")
	if err != nil {
		return nil, 0, nil, err
	}
	defer stmt.Close()
	for i := range d.Bloques {
		b := &d.Bloques[i]
		props := b.Props
		if props == nil {
			props = []lnd.Prop{}
		}
		pj, _ := json.Marshal(props)
		cuerpo := strings.Join(b.Cuerpo, "\n")
		texto := d.Texto(b)
		bh := sha(texto)     // contenido: eventos y embeddings
		an := d.HashAncla(b) // ancla (1.3 §15, definición de los fixtures L3; igual que v13 y el kit)
		der := derivar(w.Esq, b.Tipo, props, cuerpo)
		res, err := stmt.Exec(ruta, i, b.ID, b.Tipo, der.Tipo, der.Familia, der.Titulo, string(pj), cuerpo, texto, b.Linea, b.LineaFin, bh, an, boolInt(esOculto(props)))
		if err != nil {
			return nil, 0, nil, err
		}
		n, _ := res.LastInsertId()
		if err := insertarDerivado(tx, n, b.ID, der); err != nil {
			return nil, 0, nil, err
		}
		if b.Tipo != "md" {
			hs[claveBloque(b.ID, i)] = bh
		}
	}
	return hs, len(d.Bloques), items, nil
}
