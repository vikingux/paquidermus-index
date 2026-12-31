package indice

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Resultado de una consulta.
type Resultado struct {
	Ruta     string  `json:"path"`
	Linea    int     `json:"line"`
	ID       string  `json:"id,omitempty"`
	Tipo     string  `json:"type"`
	Familia  string  `json:"family"`
	Titulo   string  `json:"title,omitempty"`
	Extracto string  `json:"excerpt,omitempty"`
	Puntaje  float64 `json:"score,omitempty"`
	Texto    string  `json:"text,omitempty"`
	Anchor   string  `json:"anchor,omitempty"`
	// AnchorStatus «stale»: el ancla sale del hash viejo (índice sin reindexar) y no verifica.
	AnchorStatus string `json:"anchor_status,omitempty"`
	// Author: last commit of the block (only when the index stores git authorship).
	Author *BlockAuthor `json:"author,omitempty"`
	n      int64
}

// Filtro de consulta.
type Filtro struct {
	Texto         string
	Tipo          []string
	Familia       string
	Archivo       string            // prefijo o glob
	ID            string            // glob
	Facetas       map[string]string // clave=valor (claves y valores se canonizan con el esquema)
	Max           int
	ConTexto      bool
	Crudo         bool // Texto es sintaxis FTS5 tal cual
	IncludeHidden bool // include blocks marked hidden / oculto
}

// Consulta: FTS5 (bm25) + filtros. Si no hay texto, solo filtros.
// Con varias palabras usa AND; si no hay resultados, reintenta con OR (y lo indica).
func (w *Workspace) Consulta(f Filtro) ([]Resultado, string, error) {
	if f.Max <= 0 {
		f.Max = 20
	}
	modo := ""
	q := strings.TrimSpace(f.Texto)
	if q == "" {
		res, err := w.consulta(f, "")
		return res, "filtros", err
	}
	match := q
	if !f.Crudo {
		match = ftsQuery(q, " AND ")
	}
	if match == "" {
		return nil, "", nil
	}
	res, err := w.consulta(f, match)
	modo = "AND"
	if err == nil && len(res) == 0 && !f.Crudo && strings.Contains(match, " AND ") {
		res, err = w.consulta(f, ftsQuery(q, " OR "))
		modo = "OR"
	}
	return res, modo, err
}

func ftsQuery(q, op string) string {
	// La consulta se normaliza ANTES de partir en términos: una marca
	// combinante suelta (NFD) no es IsLetter y partiría la palabra en dos
	// («corazo» + «n»), que es peor que no encontrarla.
	q = sinTildes(q)
	var terms []string
	for _, t := range strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' && r != '-' }) {
		t = strings.Trim(t, "-")
		if t == "" {
			continue
		}
		s := `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
		if len([]rune(t)) >= 3 {
			s += "*"
		}
		terms = append(terms, s)
	}
	return strings.Join(terms, op)
}

func (w *Workspace) consulta(f Filtro, match string) ([]Resultado, error) {
	return w.consultaExtra2(f, match, "")
}

func (w *Workspace) consultaExtra(f Filtro, extra string) ([]Resultado, error) {
	return w.consultaExtra2(f, "", extra)
}

func (w *Workspace) consultaExtra2(f Filtro, match, extra string) ([]Resultado, error) {
	var where []string
	if extra != "" {
		where = append(where, extra)
	}
	var args []any
	sel := "SELECT b.ruta, b.linea, b.id, b.tipo, b.familia, b.titulo, '' , 0.0, b.texto, b.n FROM bloque b"
	orden := " ORDER BY b.ruta, b.ord"
	if match != "" {
		sel = "SELECT b.ruta, b.linea, b.id, b.tipo, b.familia, b.titulo, snippet(bloque_fts, 3, '«', '»', '…', 14), bm25(bloque_fts, 10.0, 2.0, 5.0, 1.0), b.texto, b.n FROM bloque_fts JOIN bloque b ON b.n = bloque_fts.rowid"
		where = append(where, "bloque_fts MATCH ?")
		args = append(args, match)
		orden = " ORDER BY 8, b.ruta, b.ord"
	}
	if len(f.Tipo) > 0 {
		ph := make([]string, len(f.Tipo))
		for i, t := range f.Tipo {
			ph[i] = "?"
			args = append(args, w.Esq.TipoCanon(t))
		}
		where = append(where, "b.tipo IN ("+strings.Join(ph, ",")+")")
	}
	if f.Familia != "" {
		where = append(where, "b.familia = ?")
		args = append(args, f.Familia)
	}
	if f.Archivo != "" {
		if strings.ContainsAny(f.Archivo, "*?[") {
			where = append(where, "b.ruta GLOB ?")
			args = append(args, f.Archivo)
		} else {
			where = append(where, "(b.ruta = ? OR b.ruta LIKE ? ESCAPE '\\')")
			args = append(args, f.Archivo, escLike(strings.TrimSuffix(f.Archivo, "/"))+"/%")
		}
	}
	if f.ID != "" {
		where = append(where, "b.id GLOB ?")
		args = append(args, f.ID)
	}
	for _, k := range ordenadas(f.Facetas) {
		c := w.Esq.CampoCanon(k)
		where = append(where, "EXISTS (SELECT 1 FROM faceta x WHERE x.n = b.n AND x.clave = ? AND x.valor = ?)")
		args = append(args, c, w.Esq.ValorCanon(c, f.Facetas[k]))
	}
	if match == "" {
		where = append(where, "b.tipo <> 'md'")
	}
	if s := visSQL(f.IncludeHidden, "b"); s != "" {
		where = append(where, s)
	}
	qs := sel
	if len(where) > 0 {
		qs += " WHERE " + strings.Join(where, " AND ")
	}
	leer := func(rows *sql.Rows) ([]Resultado, error) { return leerResultados(rows, f.ConTexto) }
	if match != "" {
		if out, ok, err := w.consultaParalela(qs, orden, fmt.Sprintf(" LIMIT %d", f.Max), args, leer); ok || err != nil {
			if len(out) > f.Max {
				out = out[:f.Max]
			}
			return out, err
		}
	}
	qs += orden + fmt.Sprintf(" LIMIT %d", f.Max)
	rows, err := w.DB.Query(qs, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return leer(rows)
}

func leerResultados(rows *sql.Rows, conTexto bool) ([]Resultado, error) {
	var out []Resultado
	for rows.Next() {
		var r Resultado
		var id sql.NullString
		if err := rows.Scan(&r.Ruta, &r.Linea, &id, &r.Tipo, &r.Familia, &r.Titulo, &r.Extracto, &r.Puntaje, &r.Texto, &r.n); err != nil {
			return nil, err
		}
		r.ID = id.String
		r.Extracto = strings.Join(strings.Fields(r.Extracto), " ")
		if !conTexto {
			r.Texto = ""
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func escLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// Get returns the blocks with that id, hiding those marked hidden.
// Accepts «doc#id» or «ruta.lnd#id». A hidden id looks like a missing one.
func (w *Workspace) Get(id string) ([]Resultado, error) {
	return w.GetOpts(id, ReadOpts{})
}

// GetOpts is Get with shared read options (IncludeHidden reveals hidden blocks).
func (w *Workspace) GetOpts(id string, o ReadOpts) ([]Resultado, error) {
	doc := ""
	if i := strings.LastIndex(id, "#"); i > 0 {
		doc, id = id[:i], id[i+1:]
	}
	q := "SELECT b.n, b.ruta, b.linea, b.id, b.tipo, b.familia, b.titulo, b.texto FROM bloque b JOIN archivo a ON a.ruta = b.ruta WHERE b.id = ?" + andVis(o.IncludeHidden, "b")
	args := []any{id}
	if doc != "" {
		q += " AND (a.doc_id = ? OR a.ruta = ? OR a.ruta LIKE ? ESCAPE '\\' OR a.ruta LIKE ? ESCAPE '\\')"
		args = append(args, doc, doc, "%/"+escLike(doc), "%"+escLike(doc)+".lnd")
	}
	q += " ORDER BY b.ruta, b.ord"
	rows, err := w.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Resultado
	for rows.Next() {
		var r Resultado
		rows.Scan(&r.n, &r.Ruta, &r.Linea, &r.ID, &r.Tipo, &r.Familia, &r.Titulo, &r.Texto)
		out = append(out, r)
	}
	rows.Close()
	for i := range out {
		out[i].Author = w.autorDe(out[i].n)
	}
	w.anclar(out)
	return out, nil
}

// Enlace es una relación vista desde un bloque.
type Enlace struct {
	Sentido      string `json:"direction"` // DirOut | DirIn
	Tipo         string `json:"type"`
	Campo        string `json:"field,omitempty"`
	Otro         string `json:"other"`
	Ruta         string `json:"path"`
	Linea        int    `json:"line"`
	Existe       bool   `json:"exists"`
	Anchor       string `json:"anchor,omitempty"`        // current anchor of the other block, if it exists
	AnchorStatus string `json:"anchor_status,omitempty"` // «stale»: hash de ancla viejo, falta «scan --fresh»
}

// Directions of an Enlace: out = from this block to Otro, in = from Otro to this block.
const (
	DirOut = "out"
	DirIn  = "in"
)

// Rels returns the outgoing and incoming relations of block id.
// A hidden id looks like a missing one; links to hidden blocks look missing.
func (w *Workspace) Rels(id string) ([]Enlace, error) {
	return w.RelsOpts(id, ReadOpts{})
}

// RelsOpts is Rels with shared read options.
func (w *Workspace) RelsOpts(id string, o ReadOpts) ([]Enlace, error) {
	// A hidden subject looks missing: do not reveal incoming links from visible blocks.
	if sub, err := w.GetOpts(id, o); err != nil {
		return nil, err
	} else if len(sub) == 0 {
		return nil, nil
	}
	var out []Enlace
	destExiste := `EXISTS(SELECT 1 FROM bloque d WHERE (d.id = r.destino OR (instr(r.destino,'#')>0 AND d.id = substr(r.destino, instr(r.destino,'#')+1)))` + andVis(o.IncludeHidden, "d") + `)`
	rows, err := w.DB.Query(`SELECT r.tipo, r.campo, r.destino, b.ruta, b.linea, `+destExiste+`
		FROM rel r JOIN bloque b ON b.n = r.n WHERE b.id = ?`+andVis(o.IncludeHidden, "b")+` ORDER BY b.ruta, b.ord, r.tipo, r.destino`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e Enlace
		rows.Scan(&e.Tipo, &e.Campo, &e.Otro, &e.Ruta, &e.Linea, &e.Existe)
		e.Sentido = DirOut
		out = append(out, e)
	}
	rows.Close()
	rows, err = w.DB.Query(`SELECT r.tipo, r.campo, coalesce(b.id,''), b.ruta, b.linea FROM rel r JOIN bloque b ON b.n = r.n
		WHERE (r.destino = ? OR r.destino LIKE ? ESCAPE '\')`+andVis(o.IncludeHidden, "b")+` ORDER BY b.ruta, b.ord, r.tipo`, id, "%#"+escLike(id))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e Enlace
		rows.Scan(&e.Tipo, &e.Campo, &e.Otro, &e.Ruta, &e.Linea)
		e.Sentido, e.Existe = DirIn, true
		out = append(out, e)
	}
	rows.Close()
	// anchors after the cursors are closed (single connection)
	for i := range out {
		e := &out[i]
		if e.Sentido == DirIn {
			e.Anchor, e.AnchorStatus = w.anchorAt(e.Ruta, e.Linea)
			continue
		}
		if !e.Existe {
			continue
		}
		rs, _ := w.GetOpts(e.Otro, o)
		if j := strings.LastIndex(e.Otro, "#"); len(rs) == 0 && j > 0 {
			rs, _ = w.GetOpts(e.Otro[j+1:], o)
		}
		if len(rs) > 0 {
			e.Anchor = rs[0].Anchor
		}
	}
	return out, nil
}

// Cambios returns events with n > desde, hiding those of currently hidden blocks.
func (w *Workspace) Cambios(desde int64, max int) ([]Evento, error) {
	return w.CambiosOpts(desde, max, ReadOpts{})
}

// CambiosOpts is Cambios with shared read options.
func (w *Workspace) CambiosOpts(desde int64, max int, o ReadOpts) ([]Evento, error) {
	if max <= 0 {
		max = 100
	}
	q := "SELECT n, ruta, coalesce(id,''), cambio, ts FROM evento e WHERE n > ?"
	if !o.IncludeHidden {
		// File-level events (empty id) stay. Events of a live hidden block are omitted.
		// A deleted hidden block no longer has a row, so its «deleted» event may still appear.
		q += " AND (e.id = '' OR NOT EXISTS (SELECT 1 FROM bloque b WHERE b.ruta = e.ruta AND b.oculto = 1 AND (b.id = e.id OR (e.id LIKE '#%' AND b.ord = CAST(substr(e.id, 2) AS INT)))))"
	}
	q += " ORDER BY n LIMIT ?"
	rows, err := w.DB.Query(q, desde, max)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Evento
	for rows.Next() {
		var e Evento
		rows.Scan(&e.N, &e.Ruta, &e.ID, &e.Cambio, &e.TS)
		e.Cambio = cambioPublico(e.Cambio)
		out = append(out, e)
	}
	return out, nil
}

// Estadisticas del índice.
type Estadisticas struct {
	// AnclasViejas: bloques con el hash de ancla viejo; sus anclas salen «stale» hasta «scan --fresh».
	AnclasViejas int `json:"stale_anchors,omitempty"`
	Archivos     int `json:"files"`
	Bloques      int `json:"blocks"`
	ConID        int `json:"blocks_with_id"`
	Relaciones   int `json:"relations"`
	Facetas      int `json:"facets"`
	Eventos      int `json:"events"`
	Rotas        int `json:"dangling"`
	// SchemaDiags: avisos de validación contra los tipos de los packs (LND-ESQ-020/021).
	SchemaDiags    int      `json:"schema_diags,omitempty"`
	PorTipo        []Conteo `json:"by_type"`
	PorFamilia     []Conteo `json:"by_family"`
	Desconocidos   []Conteo `json:"unknown_types"`
	BytesDB        int64    `json:"db_bytes"`
	EsquemaVersion string   `json:"schema_version"`
	EsquemaHash    string   `json:"schema_hash"`
	Build          string   `json:"build"`
	Vectores       string   `json:"vectors"`
	// Defensa: Memory Defense mode and ledger totals; only when it is on or the ledger is not empty.
	Defensa *EstadoDefensa `json:"memory_defense,omitempty"`
}

// Conteo nombre → n.
type Conteo struct {
	Nombre string `json:"name"`
	N      int    `json:"n"`
}

func (w *Workspace) contar(q string, a ...any) int {
	var n int
	w.DB.QueryRow(q, a...).Scan(&n)
	return n
}

func (w *Workspace) conteos(q string) []Conteo {
	rows, err := w.DB.Query(q)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Conteo
	for rows.Next() {
		var c Conteo
		rows.Scan(&c.Nombre, &c.N)
		out = append(out, c)
	}
	return out
}

// Stats calcula estadísticas.
func (w *Workspace) Stats() Estadisticas {
	s := Estadisticas{
		Archivos:   w.contar("SELECT count(*) FROM archivo"),
		Bloques:    w.contar("SELECT count(*) FROM bloque WHERE tipo <> 'md'"),
		ConID:      w.contar("SELECT count(*) FROM bloque WHERE id <> ''"),
		Relaciones: w.contar("SELECT count(*) FROM rel"),
		Facetas:    w.contar("SELECT count(*) FROM faceta"),
		Eventos:    w.contar("SELECT count(*) FROM evento"),
		Rotas: w.contar(`SELECT count(*) FROM rel r WHERE r.tipo <> 'menciona' AND NOT EXISTS (SELECT 1 FROM bloque d WHERE d.id = r.destino
			OR (instr(r.destino,'#')>0 AND d.id = substr(r.destino, instr(r.destino,'#')+1)))
			AND NOT EXISTS (SELECT 1 FROM archivo a WHERE a.doc_id = r.destino)`),
		PorTipo:        w.conteos("SELECT tipo, count(*) FROM bloque WHERE tipo <> 'md' GROUP BY tipo ORDER BY 2 DESC, 1"),
		PorFamilia:     w.conteos("SELECT familia, count(*) FROM bloque WHERE tipo <> 'md' GROUP BY familia ORDER BY 2 DESC, 1"),
		EsquemaVersion: w.meta("esquema_version"),
		EsquemaHash:    w.meta("esquema_hash"),
		Build:          Build,
		Vectores:       VersionVectores(w.DB),
		AnclasViejas:   w.AnclasViejas(),
		SchemaDiags:    w.contar("SELECT count(*) FROM diag"),
	}
	if d := w.DefensaEstado(false); d.Mode != DefensaOff || d.Redacted+d.Blocked > 0 {
		s.Defensa = &d
	}
	for _, c := range s.PorTipo {
		if !w.Esq.Conocido(c.Nombre) {
			s.Desconocidos = append(s.Desconocidos, c)
		}
	}
	for _, suf := range []string{"", "-wal"} {
		if st, err := os.Stat(filepath.Join(w.Raiz, Dir, "index.db"+suf)); err == nil {
			s.BytesDB += st.Size()
		}
	}
	return s
}

// Hash del contenido derivado (sin mtime, sin eventos, sin rowids): base de «verificar».
func (w *Workspace) Hash() (string, error) {
	h := sha256.New()
	dump := func(q string) error {
		rows, err := w.DB.Query(q)
		if err != nil {
			return err
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		vals := make([]sql.NullString, len(cols))
		ptr := make([]any, len(cols))
		for i := range vals {
			ptr[i] = &vals[i]
		}
		for rows.Next() {
			rows.Scan(ptr...)
			for _, v := range vals {
				h.Write([]byte(v.String))
				h.Write([]byte{0x1f})
			}
			h.Write([]byte{0x1e})
		}
		h.Write([]byte{0x1d})
		return rows.Err()
	}
	for _, q := range []string{
		"SELECT ruta, doc_id, titulo, tamano, sha256, perfil, bloques, diags FROM archivo ORDER BY ruta",
		"SELECT ruta, ord, id, tipo_crudo, tipo, familia, titulo, props, cuerpo, texto, linea, linea_fin, hash, coalesce(ancla,''), coalesce(oculto,0) FROM bloque ORDER BY ruta, ord",
		"SELECT b.ruta, b.ord, f.clave, f.valor FROM faceta f JOIN bloque b ON b.n = f.n ORDER BY 1, 2, 3, 4",
		"SELECT b.ruta, b.ord, r.campo, r.tipo, r.destino FROM rel r JOIN bloque b ON b.n = r.n ORDER BY 1, 2, 3, 4, 5",
		"SELECT b.ruta, b.ord, f.id, f.tipo, f.titulo, f.texto FROM bloque_fts f JOIN bloque b ON b.n = f.rowid ORDER BY 1, 2",
		"SELECT v FROM meta WHERE k = 'esquema_hash'",
	} {
		if err := dump(q); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Verificacion compara el índice incremental con uno construido desde cero.
type Verificacion struct {
	Incremental string        `json:"incremental"`
	DesdeCero   string        `json:"from_scratch"`
	Iguales     bool          `json:"equal"`
	Duracion    time.Duration `json:"duration_ns"`
}

// Verificar: actualiza en incremental, reconstruye desde cero en un archivo temporal y compara hashes.
func (w *Workspace) Verificar() (Verificacion, error) {
	t0 := time.Now()
	var v Verificacion
	if _, err := w.Scan(".", false); err != nil {
		return v, err
	}
	hi, err := w.Hash()
	if err != nil {
		return v, err
	}
	tmp, err := os.MkdirTemp("", "paquidermus-verificar-")
	if err != nil {
		return v, err
	}
	defer os.RemoveAll(tmp)
	w2, err := abrirEn(w.Raiz, filepath.Join(tmp, "index.db"))
	if err != nil {
		return v, err
	}
	defer w2.Cerrar()
	if _, err := w2.Scan(".", true); err != nil {
		return v, err
	}
	hc, err := w2.Hash()
	if err != nil {
		return v, err
	}
	v = Verificacion{hi, hc, hi == hc, time.Since(t0)}
	return v, nil
}

// Archivos lista archivos indexados (para INDICE, AGENTS.md y llms.txt).
type Archivo struct {
	Ruta, DocID, Titulo string
	Bloques             int
	Tipos               []Conteo
}

// ListarArchivos devuelve los archivos con su conteo de tipos (sin md).
func (w *Workspace) ListarArchivos() ([]Archivo, error) {
	rows, err := w.DB.Query("SELECT ruta, coalesce(doc_id,''), coalesce(titulo,'') FROM archivo ORDER BY ruta")
	if err != nil {
		return nil, err
	}
	var out []Archivo
	for rows.Next() {
		var a Archivo
		rows.Scan(&a.Ruta, &a.DocID, &a.Titulo)
		out = append(out, a)
	}
	rows.Close()
	tr, err := w.DB.Query("SELECT ruta, tipo, count(*) FROM bloque WHERE tipo <> 'md' GROUP BY ruta, tipo")
	if err != nil {
		return nil, err
	}
	m := map[string][]Conteo{}
	for tr.Next() {
		var r, t string
		var n int
		tr.Scan(&r, &t, &n)
		m[r] = append(m[r], Conteo{t, n})
	}
	tr.Close()
	for i := range out {
		ts := m[out[i].Ruta]
		sort.Slice(ts, func(a, b int) bool {
			if ts[a].N != ts[b].N {
				return ts[a].N > ts[b].N
			}
			return ts[a].Nombre < ts[b].Nombre
		})
		out[i].Tipos = ts
		for _, t := range ts {
			out[i].Bloques += t.N
		}
	}
	return out, nil
}

// sinTildes: deja el término de búsqueda como lo indexa unicode61
// (minúsculas, sin marcas combinantes ni diacríticos).
func sinTildes(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 0x300 && r <= 0x36f { // marca combinante suelta (NFD)
			continue
		}
		if x, ok := sinTilde[r]; ok {
			r = x
		}
		b.WriteRune(r)
	}
	return b.String()
}
