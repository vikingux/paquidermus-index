package indice

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"paquidermus/esquema"
	"paquidermus/internal/lnd"
)

// Prefijos de tarea que se anteponen al texto antes de embeber.
type Prefijos struct {
	Doc, Query string
	Regla      string // id del bloque que coincidió; vacío = modelo desconocido
}

func (p Prefijos) huella() string { return strconv.Quote(p.Doc) + "|" + strconv.Quote(p.Query) }

func (p Prefijos) String() string {
	q := func(s string) string {
		if s == "" {
			return "none"
		}
		return strconv.Quote(s)
	}
	return "document " + q(p.Doc) + ", query " + q(p.Query)
}

// Índices anteriores a la tabla usaban siempre los prefijos de nomic.
var huellaLegado = Prefijos{Doc: "search_document: ", Query: "search_query: "}.huella()

func (w *Workspace) prefijosGuardados() string {
	if h := w.meta("emb_prefijos"); h != "" {
		return h
	}
	return huellaLegado
}

type reglaPref struct {
	id         string
	patrones   []string
	doc, query string
}

// leerPrefijo: «none» o vacío = sin prefijo; entre comillas conserva espacios y «\n».
func leerPrefijo(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "none") {
		return ""
	}
	if strings.HasPrefix(v, `"`) {
		if u, err := strconv.Unquote(v); err == nil {
			return u
		}
	}
	return v
}

func parsearTabla(src string) []reglaPref {
	var out []reglaPref
	for _, b := range lnd.Parse(src).Bloques {
		r := reglaPref{id: b.ID}
		for _, p := range b.Props {
			switch p.K {
			case "pattern":
				r.patrones = append(r.patrones, strings.ToLower(strings.TrimSpace(p.V)))
			case "document":
				r.doc = leerPrefijo(p.V)
			case "query":
				r.query = leerPrefijo(p.V)
			}
		}
		if len(r.patrones) > 0 {
			out = append(out, r)
		}
	}
	return out
}

// normalizarModelo: minúsculas, sin «@url» (Nombre del cliente), sin «:tag» (Ollama) y sin «org/» (Hugging Face).
func normalizarModelo(m string) string {
	m = strings.ToLower(strings.TrimSpace(m))
	if i := strings.Index(m, "@"); i >= 0 {
		m = m[:i]
	}
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	if i := strings.Index(m, ":"); i >= 0 {
		m = m[:i]
	}
	return m
}

func buscarPrefijos(tabla []reglaPref, modelo string) (Prefijos, bool) {
	n := normalizarModelo(modelo)
	for _, r := range tabla {
		for _, pat := range r.patrones {
			if ok, _ := path.Match(pat, n); ok {
				return Prefijos{Doc: r.doc, Query: r.query, Regla: r.id}, true
			}
		}
	}
	return Prefijos{}, false
}

var (
	tablaDefecto    = sync.OnceValue(func() []reglaPref { return parsearTabla(esquema.EmbModelos) })
	avisadosMu      sync.Mutex
	avisados        = map[string]bool{}
	salidaAvisoPref = os.Stderr
)

// Prefijos efectivos para un modelo: capa del workspace, tabla embebida y overrides de config.
func (w *Workspace) Prefijos(modelo string) Prefijos {
	var tabla []reglaPref
	if b, err := os.ReadFile(filepath.Join(w.Raiz, Dir, "embedding-modelos.lnd")); err == nil {
		tabla = parsearTabla(string(b))
	}
	tabla = append(tabla, tablaDefecto()...)
	p, ok := buscarPrefijos(tabla, modelo)
	if !ok && w.Emb.PrefDoc == nil && w.Emb.PrefQuery == nil {
		avisadosMu.Lock()
		if !avisados[modelo] {
			avisados[modelo] = true
			fmt.Fprintf(salidaAvisoPref, "info: no prefix rule for embedding model %q; using no prefixes (set embeddings_prefix_document / embeddings_prefix_query to override)\n", modelo)
		}
		avisadosMu.Unlock()
	}
	if w.Emb.PrefDoc != nil {
		p.Doc = *w.Emb.PrefDoc
	}
	if w.Emb.PrefQuery != nil {
		p.Query = *w.Emb.PrefQuery
	}
	return p
}
