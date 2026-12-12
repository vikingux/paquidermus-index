//go:build vec

package indice

// Build con vectores: CGO + mattn/go-sqlite3 (FTS5 con -tags sqlite_fts5) + sqlite-vec.
// Compilar: CGO_ENABLED=1 go build -tags "vec sqlite_fts5" ./cmd/paquidermus

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	sqlite_vec "github.com/asg017/sqlite-vec-go-bindings/cgo"
	_ "github.com/mattn/go-sqlite3"
)

// Build describe el binario.
const Build = "vec (CGO, mattn/go-sqlite3 + FTS5 + sqlite-vec)"

// VecDisponible: true en el build vec.
const VecDisponible = true

func init() { sqlite_vec.Auto() }

func abrirDB(ruta string) (*sql.DB, error) { return sql.Open("sqlite3", dsnArchivo(ruta)) }

// VersionVectores devuelve la versión de sqlite-vec cargada.
func VersionVectores(db *sql.DB) string {
	var v string
	db.QueryRow("SELECT vec_version()").Scan(&v)
	return v
}

// emb(rowid ↔ vec_bloque.rowid, clave = ruta + id|#ord, hash del bloque). Si cambia el modelo o la dimensión se rehace.
func (w *Workspace) asegurarVec(modelo string, dim int, pf Prefijos) error {
	if _, err := w.DB.Exec("CREATE TABLE IF NOT EXISTS emb(rowid INTEGER PRIMARY KEY, clave TEXT UNIQUE, hash TEXT)"); err != nil {
		return err
	}
	w.DB.Exec("CREATE TABLE IF NOT EXISTS emb_conjunto(id INTEGER PRIMARY KEY CHECK(id=1), modelo TEXT, dim INT, creado INT)")
	if w.meta("emb_modelo") != modelo || w.meta("emb_dim") != strconv.Itoa(dim) {
		w.DB.Exec("DROP TABLE IF EXISTS vec_bloque")
		w.DB.Exec("DELETE FROM emb")
	}
	w.DB.Exec("INSERT INTO emb_conjunto(id,modelo,dim,creado) VALUES(1,?,?,?) ON CONFLICT(id) DO UPDATE SET modelo=excluded.modelo, dim=excluded.dim, creado=excluded.creado", modelo, dim, time.Now().Unix())
	if _, err := w.DB.Exec(fmt.Sprintf("CREATE VIRTUAL TABLE IF NOT EXISTS vec_bloque USING vec0(embedding float[%d] distance_metric=cosine)", dim)); err != nil {
		return err
	}
	w.DB.Exec("ALTER TABLE emb_conjunto ADD COLUMN pref_doc TEXT")
	w.DB.Exec("ALTER TABLE emb_conjunto ADD COLUMN pref_query TEXT")
	w.DB.Exec("UPDATE emb_conjunto SET pref_doc=?, pref_query=? WHERE id=1", pf.Doc, pf.Query)
	w.setMeta("emb_prefijos", pf.huella())
	w.setMeta("emb_modelo", modelo)
	w.setMeta("emb_dim", strconv.Itoa(dim))
	return nil
}

// claveSQL: the emb.clave of a bloque row (ruta \x00 id, or ruta \x00 #ord without id).
const claveSQL = "b.ruta || char(0) || COALESCE(NULLIF(b.id,''), '#' || b.ord)"

func (w *Workspace) tablasEmb() {
	w.DB.Exec("CREATE TABLE IF NOT EXISTS emb(rowid INTEGER PRIMARY KEY, clave TEXT UNIQUE, hash TEXT)")
	// emb_backfill: blocks pending when the vector set was (re)created; they are low priority.
	w.DB.Exec("CREATE TABLE IF NOT EXISTS emb_backfill(clave TEXT PRIMARY KEY, hash TEXT)")
}

// PlanEmbed lists the blocks without a current vector (short: run it under the index lock).
// It deletes vectors of removed blocks; vectors of changed blocks are ignored by search (hash check)
// until replaced. regenerate drops the set and bumps the generation so in-flight work is discarded.
func (w *Workspace) PlanEmbed(model string, regenerate bool) (EmbedPlan, error) {
	if m := w.meta("emb_modelo"); m != "" && m != model && !regenerate {
		return EmbedPlan{}, fmt.Errorf("stored vectors are from %s (dim %s) but config asks for %s: run «paquidermus embed --regenerate»", m, w.meta("emb_dim"), model)
	}
	pf := w.Prefijos(model)
	if m := w.meta("emb_modelo"); m != "" && w.prefijosGuardados() != pf.huella() && !regenerate {
		return EmbedPlan{}, fmt.Errorf("stored vectors were embedded with other prefixes than the current ones (%s): run «paquidermus embed --regenerate»", pf)
	}
	w.tablasEmb()
	if regenerate {
		w.setMeta("emb_prefijos", "")
		w.DB.Exec("DROP TABLE IF EXISTS vec_bloque")
		w.DB.Exec("DELETE FROM emb")
		w.DB.Exec("DELETE FROM emb_backfill")
		w.setMeta("emb_modelo", "")
		w.setMeta("emb_dim", "")
		g, _ := strconv.Atoi(w.meta("emb_gen"))
		w.setMeta("emb_gen", strconv.Itoa(g+1))
	}
	fresh := w.meta("emb_dim") == ""
	p := EmbedPlan{Model: model, Gen: w.meta("emb_gen"), Pref: pf}
	rows, err := w.DB.Query(`SELECT ` + claveSQL + `, COALESCE(b.id,''), b.tipo, COALESCE(b.titulo,''), COALESCE(b.texto,''), b.hash, COALESCE(e.hash,''), COALESCE(f.hash,''), f.clave IS NOT NULL
		FROM bloque b LEFT JOIN emb e ON e.clave = ` + claveSQL + ` LEFT JOIN emb_backfill f ON f.clave = ` + claveSQL + `
		WHERE b.tipo <> 'md' ORDER BY b.ruta, b.ord`)
	if err != nil {
		return p, err
	}
	actual := map[string]bool{}
	var low []EmbedJob
	nBackfill := 0
	for rows.Next() {
		var c, id, tipo, tit, txt, h, eh, fh string
		var enBackfill bool
		if err := rows.Scan(&c, &id, &tipo, &tit, &txt, &h, &eh, &fh, &enBackfill); err != nil {
			rows.Close()
			return p, err
		}
		actual[c] = true
		p.Total++
		if enBackfill {
			nBackfill++
		}
		if !fresh && eh == h {
			p.Covered++
			continue
		}
		j := EmbedJob{Clave: c, Hash: h, Texto: textoEmb(pf.Doc, w.Emb.MaxChars, tipo, id, tit, txt), High: !(enBackfill && fh == h)}
		if j.High {
			p.Jobs = append(p.Jobs, j)
		} else {
			low = append(low, j)
		}
	}
	rows.Close()
	// a new (or regenerated) set: everything pending now is backfill
	if fresh && nBackfill == 0 && len(p.Jobs) > 0 {
		tx, err := w.DB.Begin()
		if err != nil {
			return p, err
		}
		for _, j := range p.Jobs {
			tx.Exec("INSERT OR REPLACE INTO emb_backfill(clave, hash) VALUES(?,?)", j.Clave, j.Hash)
			j.High = false
			low = append(low, j)
		}
		if err := tx.Commit(); err != nil {
			return p, err
		}
		p.Jobs = nil
	}
	p.Jobs = append(p.Jobs, low...)
	// removed blocks: drop their vectors and backfill marks
	var borrar []int64
	var bfBorrar []string
	if rs, err := w.DB.Query("SELECT rowid, clave FROM emb"); err == nil {
		for rs.Next() {
			var rid int64
			var c string
			rs.Scan(&rid, &c)
			if !actual[c] {
				borrar = append(borrar, rid)
			}
		}
		rs.Close()
	}
	if rs, err := w.DB.Query("SELECT clave FROM emb_backfill"); err == nil {
		for rs.Next() {
			var c string
			rs.Scan(&c)
			if !actual[c] {
				bfBorrar = append(bfBorrar, c)
			}
		}
		rs.Close()
	}
	if len(borrar)+len(bfBorrar) > 0 {
		tx, err := w.DB.Begin()
		if err != nil {
			return p, err
		}
		for _, rid := range borrar {
			if !fresh {
				tx.Exec("DELETE FROM vec_bloque WHERE rowid=?", rid)
			}
			tx.Exec("DELETE FROM emb WHERE rowid=?", rid)
		}
		for _, c := range bfBorrar {
			tx.Exec("DELETE FROM emb_backfill WHERE clave=?", c)
		}
		if err := tx.Commit(); err != nil {
			return p, err
		}
	}
	p.Removed = len(borrar)
	return p, nil
}

// bloqueHash: current hash of the block behind an emb clave ("" when gone).
func bloqueHash(tx *sql.Tx, clave string) string {
	ruta, k, _ := strings.Cut(clave, "\x00")
	var h string
	if strings.HasPrefix(k, "#") {
		ord, _ := strconv.Atoi(k[1:])
		tx.QueryRow("SELECT hash FROM bloque WHERE ruta=? AND ord=? AND COALESCE(id,'')=''", ruta, ord).Scan(&h)
	} else {
		tx.QueryRow("SELECT hash FROM bloque WHERE ruta=? AND id=? LIMIT 1", ruta, k).Scan(&h)
	}
	return h
}

// StoreEmbeddings writes one batch in one short transaction. Jobs whose block changed or vanished since
// the plan are skipped (the next plan picks them up); a regenerate since the plan → ErrStalePlan.
func (w *Workspace) StoreEmbeddings(p EmbedPlan, jobs []EmbedJob, vs [][]float32) (int, error) {
	if w.meta("emb_gen") != p.Gen {
		return 0, ErrStalePlan
	}
	if m := w.meta("emb_modelo"); m != "" && m != p.Model {
		return 0, ErrStalePlan
	}
	if len(vs) != len(jobs) || len(vs) == 0 {
		return 0, fmt.Errorf("embeddings: %d vectors for %d blocks", len(vs), len(jobs))
	}
	dim := len(vs[0])
	if w.meta("emb_dim") == "" {
		if err := w.asegurarVec(p.Model, dim, p.Pref); err != nil {
			return 0, err
		}
	} else if d, _ := strconv.Atoi(w.meta("emb_dim")); d != dim {
		return 0, fmt.Errorf("vector has dimension %d, expected %d (another model answered?)", dim, d)
	}
	tx, err := w.DB.Begin()
	if err != nil {
		return 0, err
	}
	n := 0
	for j, job := range jobs {
		if len(vs[j]) != dim {
			tx.Rollback()
			return 0, fmt.Errorf("vector has dimension %d, expected %d", len(vs[j]), dim)
		}
		if bloqueHash(tx, job.Clave) != job.Hash {
			continue
		}
		blob, _ := sqlite_vec.SerializeFloat32(vs[j])
		var rid int64
		if err := tx.QueryRow("SELECT rowid FROM emb WHERE clave=?", job.Clave).Scan(&rid); err == nil {
			tx.Exec("DELETE FROM vec_bloque WHERE rowid=?", rid)
			tx.Exec("UPDATE emb SET hash=? WHERE rowid=?", job.Hash, rid)
		} else {
			res, err := tx.Exec("INSERT INTO emb(clave, hash) VALUES(?,?)", job.Clave, job.Hash)
			if err != nil {
				tx.Rollback()
				return 0, err
			}
			rid, _ = res.LastInsertId()
		}
		if _, err := tx.Exec("INSERT INTO vec_bloque(rowid, embedding) VALUES(?,?)", rid, blob); err != nil {
			tx.Rollback()
			return 0, err
		}
		tx.Exec("DELETE FROM emb_backfill WHERE clave=?", job.Clave)
		n++
	}
	return n, tx.Commit()
}

// Coverage: blocks whose stored vector matches the current block (0 when the set is from another model).
func (w *Workspace) Coverage() Coverage {
	c := Coverage{Model: w.meta("emb_modelo")}
	w.DB.QueryRow("SELECT count(*) FROM bloque WHERE tipo <> 'md'").Scan(&c.Total)
	if w.meta("emb_dim") == "" {
		return c
	}
	w.DB.QueryRow(`SELECT count(*) FROM bloque b JOIN emb e ON e.clave = ` + claveSQL + ` AND e.hash = b.hash WHERE b.tipo <> 'md'`).Scan(&c.Embedded)
	return c
}

// ProbeSample: one stored vector and the text it was made from (to verify a fallback provider).
func (w *Workspace) ProbeSample(model string) (string, []float32, error) {
	if w.meta("emb_dim") == "" || w.meta("emb_modelo") != model {
		return "", nil, ErrNoReference
	}
	pf := w.Prefijos(model)
	var rid int64
	var id, tipo, tit, txt string
	err := w.DB.QueryRow(`SELECT e.rowid, COALESCE(b.id,''), b.tipo, COALESCE(b.titulo,''), COALESCE(b.texto,'') FROM bloque b
		JOIN emb e ON e.clave = `+claveSQL+` AND e.hash = b.hash WHERE b.tipo <> 'md' ORDER BY b.n LIMIT 1`).Scan(&rid, &id, &tipo, &tit, &txt)
	if err != nil {
		return "", nil, ErrNoReference
	}
	var blob []byte
	if err := w.DB.QueryRow("SELECT embedding FROM vec_bloque WHERE rowid=?", rid).Scan(&blob); err != nil {
		return "", nil, ErrNoReference
	}
	v := make([]float32, len(blob)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:]))
	}
	return textoEmb(pf.Doc, w.Emb.MaxChars, tipo, id, tit, txt), v, nil
}

// Embeber: incremental embed for the CLI and stdio MCP. Plans, then embeds batch by batch and stores each
// batch in its own short transaction: readers (another process, or «serve») never wait for the endpoint.
// High-priority blocks (new or changed) go first, backfill after.
func (w *Workspace) Embeber(ctx context.Context, e Embebedor, regenerar bool) (ResumenEmb, error) {
	t0 := time.Now()
	r := ResumenEmb{Modelo: e.Nombre()}
	p, err := w.PlanEmbed(e.Nombre(), regenerar)
	if err != nil {
		return r, err
	}
	r.Total, r.Iguales, r.Borrados = p.Total, p.Covered, p.Removed
	lote := w.Emb.Batch()
	tIni := time.Now()
	for i := 0; i < len(p.Jobs); i += lote {
		parte := p.Jobs[i:min(i+lote, len(p.Jobs))]
		txts := make([]string, len(parte))
		for j, x := range parte {
			txts[j] = x.Texto
		}
		vs, err := embedBatch(ctx, e, txts, parte[0].High)
		if err != nil {
			return r, err
		}
		n, err := w.StoreEmbeddings(p, parte, vs)
		if err != nil {
			return r, err
		}
		r.Nuevos += n
		if w.Progreso != nil {
			hechos := i + len(parte)
			seg := time.Since(tIni).Seconds()
			fmt.Fprintf(w.Progreso, "embed %d/%d · %.2f blocks/s\n", hechos, len(p.Jobs), float64(hechos)/max(seg, 0.001))
		}
	}
	r.Dim, _ = strconv.Atoi(w.meta("emb_dim"))
	r.Duracion = time.Since(t0)
	return r, nil
}

// ModeloVectores: modelo y dimensión del conjunto guardado.
func (w *Workspace) ModeloVectores() (string, string) { return w.meta("emb_modelo"), w.meta("emb_dim") }

// knn devuelve bloque.n de los k vecinos más cercanos.
func (w *Workspace) knn(v []float32, k int) ([]int64, error) {
	if w.meta("emb_dim") == "" {
		return nil, fmt.Errorf("no embeddings: run «paquidermus embed»")
	}
	if d, _ := strconv.Atoi(w.meta("emb_dim")); d != len(v) {
		return nil, fmt.Errorf("query has dim %d and stored vectors %d: run «paquidermus embed --regenerate»", len(v), d)
	}
	blob, _ := sqlite_vec.SerializeFloat32(v)
	rows, err := w.DB.Query(`SELECT b.n FROM (SELECT rowid, distance FROM vec_bloque WHERE embedding MATCH ? AND k = ?) v
		JOIN emb e ON e.rowid = v.rowid
		JOIN bloque b ON b.ruta || char(0) || COALESCE(NULLIF(b.id,''), '#' || b.ord) = e.clave AND b.hash = e.hash
		ORDER BY v.distance`, blob, k)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var n int64
		rows.Scan(&n)
		out = append(out, n)
	}
	return out, rows.Err()
}
