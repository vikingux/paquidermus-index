package indice

// Meta: metadata of indexed files, never content (no titles, no text, no block ids): size, mtime,
// MIME type, profile, sha256 and block counts by type. Hidden blocks are counted (a number) but
// their types are left out unless includeHidden; Memory Defense counts come from its ledger.

import (
	"mime"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// FileMeta: one file.
type FileMeta struct {
	Path         string   `json:"path"`
	Size         int64    `json:"size"`
	Mtime        string   `json:"mtime"` // RFC3339, from the file on disk
	MIME         string   `json:"mime"`
	Profile      string   `json:"profile,omitempty"`
	SHA256       string   `json:"sha256"` // as indexed
	Blocks       int      `json:"blocks"` // typed blocks shown (hidden ones only with includeHidden)
	HiddenBlocks int      `json:"hidden_blocks"`
	Types        []Conteo `json:"types"`
	Redacted     int      `json:"redacted_blocks,omitempty"`
	Blocked      int      `json:"blocked_blocks,omitempty"`
}

// MIMELND: there is no registered type for .lnd; it is UTF-8 text.
const MIMELND = "text/x-lnd; charset=utf-8"

func mimeDe(ruta string) string {
	ext := strings.ToLower(path.Ext(ruta))
	if ext == ".lnd" {
		return MIMELND
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "text/plain; charset=utf-8"
}

// FilesMeta returns the metadata of the indexed files equal to or under each of paths (all when
// empty), sorted by path.
func (w *Workspace) FilesMeta(paths []string, includeHidden bool) ([]FileMeta, error) {
	rows, err := w.DB.Query("SELECT ruta, tamano, coalesce(perfil,''), coalesce(sha256,'') FROM archivo ORDER BY ruta")
	if err != nil {
		return nil, err
	}
	var out []FileMeta
	for rows.Next() {
		var m FileMeta
		rows.Scan(&m.Path, &m.Size, &m.Profile, &m.SHA256)
		dentro := len(paths) == 0
		for _, p := range paths {
			p = strings.TrimSuffix(path.Clean(filepath.ToSlash(p)), "/")
			dentro = dentro || p == "." || m.Path == p || strings.HasPrefix(m.Path, p+"/")
		}
		if dentro {
			out = append(out, m)
		}
	}
	rows.Close()
	for i := range out {
		m := &out[i]
		m.MIME = mimeDe(m.Path)
		if st, err := w.StatFuente(m.Path); err == nil {
			m.Size, m.Mtime = st.Size(), st.ModTime().UTC().Format(time.RFC3339)
			if EsVirtual(m.Path) { // the archive's mtime, the inner file's size
				w.DB.QueryRow("SELECT tamano FROM archivo WHERE ruta = ?", m.Path).Scan(&m.Size)
			}
		}
		m.HiddenBlocks = w.contar("SELECT count(*) FROM bloque WHERE ruta = ? AND tipo <> 'md' AND oculto <> 0", m.Path)
		m.Types = []Conteo{}
		trs, err := w.DB.Query("SELECT b.tipo, count(*) FROM bloque b WHERE b.ruta = ? AND b.tipo <> 'md'"+andVis(includeHidden, "b")+" GROUP BY b.tipo ORDER BY 2 DESC, 1", m.Path)
		if err != nil {
			return nil, err
		}
		for trs.Next() {
			var c Conteo
			trs.Scan(&c.Nombre, &c.N)
			m.Types = append(m.Types, c)
			m.Blocks += c.N
		}
		trs.Close()
		m.Redacted = w.contar("SELECT count(*) FROM defensa WHERE ruta = ? AND accion = ?", m.Path, AccionRedactado)
		m.Blocked = w.contar("SELECT count(*) FROM defensa WHERE ruta = ? AND accion = ?", m.Path, AccionBloqueado)
	}
	return out, nil
}
