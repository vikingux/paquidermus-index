package indice

// Inconsistency warnings from the automatic refresh scan: reported, logged to .paquidermus/log.lnd, never auto-fixed, never blocking.

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"paquidermus/internal/atomicfs"
	"path/filepath"
	"strings"
	"time"
)

// Warning about an inconsistency found while refreshing.
type Warning struct {
	File    string `json:"file"`
	ID      string `json:"id,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// LogMax caps log.lnd entries (oldest dropped).
var LogMax = 500

const ddlAvisos = `CREATE TABLE IF NOT EXISTS aviso(clave TEXT PRIMARY KEY, archivo TEXT, id TEXT, codigo TEXT, mensaje TEXT, primera INT, ultima INT, veces INT)`

// bumpGen: the index content changed (rows of archivo, bloque or diag). Readers that derive
// something from the whole index key their cache on it (see Inconsistencies).
func bumpGen(tx interface {
	Exec(string, ...any) (sql.Result, error)
}) {
	tx.Exec("INSERT INTO meta(k,v) VALUES('gen','1') ON CONFLICT(k) DO UPDATE SET v = CAST(v AS INTEGER) + 1")
}

// Inconsistencies: parse errors, duplicate ids in a file, index rows that don't match the file
// record, schema diagnostics. They depend only on the index content, so the result is cached in
// meta and recomputed only when the index generation (bumped by every scan that changes rows,
// by Rederivar and by migrations) or the schema hash changes: a refresh with no changes no
// longer walks the whole index (C5: this was most of the time of each CLI call at 20k files).
func (w *Workspace) Inconsistencies() []Warning {
	clave := w.meta("gen") + "|" + w.Esq.Hash
	var c struct {
		K string    `json:"k"`
		W []Warning `json:"w"`
	}
	if json.Unmarshal([]byte(w.meta("avisos_cache")), &c) == nil && c.K == clave {
		return c.W
	}
	out := w.inconsistencias()
	c.K, c.W = clave, out
	if b, err := json.Marshal(c); err == nil {
		w.setMeta("avisos_cache", string(b))
	}
	return out
}

func (w *Workspace) inconsistencias() []Warning {
	var out []Warning
	rows, err := w.DB.Query("SELECT ruta, diags FROM archivo WHERE diags <> '[]' ORDER BY ruta")
	if err == nil {
		for rows.Next() {
			var ruta, dj string
			rows.Scan(&ruta, &dj)
			var ds []struct {
				Linea  int    `json:"linea"`
				Nivel  string `json:"nivel"`
				Codigo string `json:"codigo"`
				Msg    string `json:"mensaje"`
			}
			json.Unmarshal([]byte(dj), &ds)
			for _, d := range ds {
				if d.Nivel == "error" {
					out = append(out, Warning{File: ruta, Code: d.Codigo, Message: fmt.Sprintf("line %d: %s", d.Linea, d.Msg)})
				}
			}
		}
		rows.Close()
	}
	rows, err = w.DB.Query("SELECT ruta, id, COUNT(*) FROM bloque WHERE id IS NOT NULL AND id <> '' GROUP BY ruta, id HAVING COUNT(*) > 1 ORDER BY ruta, id")
	if err == nil {
		for rows.Next() {
			var ruta, id string
			var n int
			rows.Scan(&ruta, &id, &n)
			out = append(out, Warning{File: ruta, ID: id, Code: "duplicate-id", Message: fmt.Sprintf("id %q appears %d times in the file", id, n)})
		}
		rows.Close()
	}
	rows, err = w.DB.Query("SELECT a.ruta, a.bloques, (SELECT COUNT(*) FROM bloque b WHERE b.ruta = a.ruta) FROM archivo a WHERE a.bloques <> (SELECT COUNT(*) FROM bloque b WHERE b.ruta = a.ruta) ORDER BY a.ruta")
	if err == nil {
		for rows.Next() {
			var ruta string
			var a, b int
			rows.Scan(&ruta, &a, &b)
			out = append(out, Warning{File: ruta, Code: "index-mismatch", Message: fmt.Sprintf("file record says %d blocks, index has %d: run «paquidermus verify»", a, b)})
		}
		rows.Close()
	}
	return append(out, w.avisosEsquema()...)
}

// Refresh: incremental scan for read paths. Never fails because of content; returns warnings and logs new ones.
func (w *Workspace) Refresh() []Warning {
	r, err := w.Scan(".", false)
	ws := append([]Warning{}, r.Avisos...)
	if err != nil {
		ws = append(ws, Warning{Code: "scan-error", Message: err.Error()})
	}
	ws = append(ws, w.Inconsistencies()...)
	w.LogWarnings(ws)
	return ws
}

func clean(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if strings.HasPrefix(s, "@") {
		s = "." + s
	}
	return s
}

// CodeInboxFailed: an inbox original that could not be digested (log.lnd).
const CodeInboxFailed = "inbox-failed"

// LogInboxFailures writes digest failures («REL: message», REL relative to inbox/) to log.lnd.
// The workspace root is cut from messages (no host paths) and, with Memory Defense on, the
// message is redacted like indexed text, so a secret quoted in an error never lands in the log.
func (w *Workspace) LogInboxFailures(errs []string) {
	var ws []Warning
	for _, e := range errs {
		rel, msg, ok := strings.Cut(e, ": ")
		if !ok {
			rel, msg = "", e
		}
		file := "inbox"
		if rel != "" && rel != "state" {
			file = "inbox/" + rel
		}
		msg = strings.ReplaceAll(msg, filepath.ToSlash(w.Raiz)+"/", "")
		msg = strings.ReplaceAll(msg, w.Raiz+string(filepath.Separator), "")
		ws = append(ws, Warning{File: w.RedactarTexto(file), Code: CodeInboxFailed, Message: w.RedactarTexto(msg)})
	}
	w.LogWarnings(ws)
}

// LogWarnings stores new warnings (identical ones are deduped by file+id+code+message) and rewrites log.lnd only when something is new.
func (w *Workspace) LogWarnings(ws []Warning) {
	if len(ws) == 0 {
		return
	}
	w.DB.Exec(ddlAvisos)
	now := w.Ahora().Unix()
	nuevos := 0
	for _, x := range ws {
		k := sha(x.File + "\x00" + x.ID + "\x00" + x.Code + "\x00" + x.Message)[:12]
		res, err := w.DB.Exec("INSERT INTO aviso(clave,archivo,id,codigo,mensaje,primera,ultima,veces) VALUES(?,?,?,?,?,?,?,1) ON CONFLICT(clave) DO NOTHING", k, x.File, x.ID, x.Code, x.Message, now, now)
		if err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				nuevos++
			}
		}
	}
	if nuevos == 0 {
		return
	}
	w.DB.Exec("DELETE FROM aviso WHERE clave NOT IN (SELECT clave FROM aviso ORDER BY primera DESC, clave LIMIT ?)", LogMax)
	w.escribirLog()
}

func (w *Workspace) escribirLog() {
	rows, err := w.DB.Query("SELECT clave, archivo, id, codigo, mensaje, primera FROM aviso ORDER BY primera, clave")
	if err != nil {
		return
	}
	defer rows.Close()
	var b strings.Builder
	b.WriteString("# Paquidermus log\nInconsistencies found by automatic refresh scans. Generated: identical warnings are written once; capped at the newest entries. Nothing here was auto-fixed.\n\n// perfil: lnd-1.1 · id: paquidermus-log · ámbito: paquidermus/log\n\n---\n")
	var bloques []string
	for rows.Next() {
		var k, f, id, c, m string
		var t int64
		rows.Scan(&k, &f, &id, &c, &m, &t)
		var e strings.Builder
		fmt.Fprintf(&e, "\n@evento w-%s\ntitulo: %s %s\nfecha: %s\narchivo: %s\n", k, clean(c), clean(f), time.Unix(t, 0).Format("2006-01-02 15:04"), clean(f))
		if id != "" {
			fmt.Fprintf(&e, "bloque: %s\n", clean(id))
		}
		fmt.Fprintf(&e, "codigo: %s\n\n%s\n@@\n", clean(c), clean(m))
		bloques = append(bloques, e.String())
	}
	b.WriteString(strings.Join(bloques, ""))
	p := filepath.Join(w.Raiz, Dir, "log.lnd")
	atomicfs.WriteFile(p, []byte(b.String()), 0o644)
}
