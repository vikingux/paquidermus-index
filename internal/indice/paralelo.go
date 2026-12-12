package indice

// Parallel keyword ranking for large indexes (C5). bm25() is computed for every row that matches
// the query, and at 20k files a common term matches ~40k blocks: on one connection that is most
// of the time of a search. The rowid space is split into ranges, each ranked on its own read-only
// connection (WAL readers do not block each other), and the per-range top N are merged. bm25 uses
// table-wide statistics, so a row has the same score in its range as in the whole table, and the
// global top N (by score, path, position) is always within the union of the per-range top N: the
// result is the same as the one-pass query.

import (
	"database/sql"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// UmbralParalelo: below this many blocks a search runs on the main connection only.
var UmbralParalelo = 20000

type lectores struct {
	once sync.Once
	dbs  []*sql.DB
}

func (w *Workspace) abrirLectores() []*sql.DB {
	if w.lect == nil {
		return nil
	}
	w.lect.once.Do(func() {
		n := min(runtime.GOMAXPROCS(0), 4)
		if n < 2 || w.dbRuta == "" {
			return
		}
		for i := 0; i < n; i++ {
			db, err := abrirDB(w.dbRuta)
			if err != nil {
				break
			}
			db.SetMaxOpenConns(1)
			if _, err := db.Exec("PRAGMA busy_timeout=5000; PRAGMA query_only=1"); err != nil {
				db.Close()
				break
			}
			w.lect.dbs = append(w.lect.dbs, db)
		}
		if len(w.lect.dbs) < 2 {
			for _, db := range w.lect.dbs {
				db.Close()
			}
			w.lect.dbs = nil
		}
	})
	return w.lect.dbs
}

func (w *Workspace) cerrarLectores() {
	if w.lect == nil {
		return
	}
	for _, db := range w.lect.dbs {
		db.Close()
	}
	w.lect.dbs = nil
}

// consultaParalela runs qs (which must end in «… WHERE <conds>» before ORDER BY/LIMIT are added
// by the caller through orden and lim) per rowid range; ok=false means «run it the usual way».
func (w *Workspace) consultaParalela(base, orden, lim string, args []any, leer func(*sql.Rows) ([]Resultado, error)) ([]Resultado, bool, error) {
	var maxN int64
	if w.DB.QueryRow("SELECT coalesce(max(n),0) FROM bloque").Scan(&maxN) != nil || maxN < int64(UmbralParalelo) {
		return nil, false, nil
	}
	dbs := w.abrirLectores()
	if len(dbs) < 2 {
		return nil, false, nil
	}
	// CROSS JOIN pins bloque_fts as the outer loop: with a range on its rowid plus a selective
	// filter on bloque (e.g. tipo), the planner may otherwise drive from bloque and re-run the
	// MATCH once per row.
	q := strings.Replace(base, "FROM bloque_fts JOIN bloque b", "FROM bloque_fts CROSS JOIN bloque b", 1)
	p := int64(len(dbs))
	paso := maxN/p + 1
	res := make([][]Resultado, p)
	errs := make([]error, p)
	var wg sync.WaitGroup
	for i := int64(0); i < p; i++ {
		wg.Add(1)
		go func(i int64) {
			defer wg.Done()
			a := append(append([]any{}, args...), i*paso, (i+1)*paso-1)
			rows, err := dbs[i].Query(q+" AND bloque_fts.rowid BETWEEN ? AND ?"+orden+lim, a...)
			if err != nil {
				errs[i] = err
				return
			}
			defer rows.Close()
			res[i], errs[i] = leer(rows)
		}(i)
	}
	wg.Wait()
	var out []Resultado
	for i := range res {
		if errs[i] != nil {
			return nil, false, nil // e.g. a reader opened before a migration: fall back
		}
		out = append(out, res[i]...)
	}
	sort.SliceStable(out, func(a, b int) bool {
		x, y := out[a], out[b]
		if x.Puntaje != y.Puntaje {
			return x.Puntaje < y.Puntaje
		}
		if x.Ruta != y.Ruta {
			return x.Ruta < y.Ruta
		}
		return x.Linea < y.Linea
	})
	return out, true, nil
}
