package indice

import (
	"database/sql"
	"encoding/json"

	"paquidermus/internal/lnd"
)

// ReadOpts are shared options for index reads. The zero value hides blocks
// marked hidden (oculto: si / hidden: yes, and the other truthy forms of esSi).
type ReadOpts struct {
	IncludeHidden bool
}

// esOculto: a block is hidden when any property whose canonical key is «hidden»
// has a truthy value (si, sí, true, yes — the same forms as config flags).
func esOculto(props []lnd.Prop) bool {
	for _, p := range props {
		if lnd.CampoCanon(p.K) == "hidden" && esSi(p.V) {
			return true
		}
	}
	return false
}

func esOcultoJSON(s string) bool {
	var p []lnd.Prop
	if json.Unmarshal([]byte(s), &p) != nil {
		return false
	}
	return esOculto(p)
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// visSQL is the shared visibility predicate. alias is the bloque table alias
// (default «b»). Empty when includeHidden is set, so new queries that use it
// are safe by default.
func visSQL(includeHidden bool, alias string) string {
	if includeHidden {
		return ""
	}
	if alias == "" {
		alias = "b"
	}
	return alias + ".oculto = 0"
}

func andVis(includeHidden bool, alias string) string {
	s := visSQL(includeHidden, alias)
	if s == "" {
		return ""
	}
	return " AND " + s
}

func backfillOculto(db *sql.DB) error {
	rows, err := db.Query("SELECT n, props FROM bloque")
	if err != nil {
		return err
	}
	type fila struct {
		n     int64
		props string
	}
	var fs []fila
	for rows.Next() {
		var f fila
		if err := rows.Scan(&f.n, &f.props); err != nil {
			rows.Close()
			return err
		}
		fs = append(fs, f)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, f := range fs {
		if !esOcultoJSON(f.props) {
			continue
		}
		if _, err := db.Exec("UPDATE bloque SET oculto=1 WHERE n=?", f.n); err != nil {
			return err
		}
	}
	return nil
}
