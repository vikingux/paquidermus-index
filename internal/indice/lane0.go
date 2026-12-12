package indice

// Lane 0: el estado del proyecto sin modelo ni vectores. Consulta determinista sobre los
// bloques tipados del índice (port de src/context.mjs del kit 3.2.0, con nombres de tipo
// canónicos en inglés): mismo índice, misma pregunta y misma fecha ⇒ misma salida, byte a byte.
//
//   - ámbito: por defecto solo documentos que declaran «ámbito:» (cabecera) o «ambito:»
//     (introducción, dialecto del kit); --all incluye todo; o una lista de ámbitos.
//   - conflictos: dos @decision vigentes con la misma pregunta normalizada y distinta
//     «elegida» salen primero; si son de dominios distintos es un homónimo, no un conflicto.
//     Dominio = campo «dominio» del bloque, o el prefijo de un tipo cualificado
//     «legal.decision» (borrador 1.4 §5.1), o el prefijo de un id cualificado
//     «@decision producto.indice» (borrador 1.4 §23.2). No se deduce del doc id ni del
//     ámbito: eso separaría roadmap y producto y escondería los conflictos entre documentos.
//   - estado ≠ entrega: un @task «hecho» sin «entrega»/«evidencia» va a «sin evidencia».
//   - puntaje: el de la opción elegida cuando hay un «puntaje:» por opción (regresión ad-013).
//   - coincidencias: FTS5 (bm25) sobre el índice, nunca vectores.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"paquidermus/internal/lnd"
)

// Lane0Opts: parámetros de una consulta de lane 0.
type Lane0Opts struct {
	Scope         []string // nil = documentos con ámbito declarado; ["*"] = todos; si no, esos ámbitos
	Query         string   // opcional: coincidencias por palabras (FTS5)
	Limit         int      // coincidencias (8 por defecto)
	AsOf          string   // fecha que se informa (YYYY-MM-DD); la pone quien llama, para ser determinista
	IncludeHidden bool     // include blocks marked hidden / oculto
}

// C0Task, C0Decision… forman la respuesta.
type C0Task struct {
	ID        string `json:"id"`
	Doc       string `json:"doc"`
	Titulo    string `json:"title"`
	Estado    string `json:"status"`
	Entrega   string `json:"due"`
	Prioridad string `json:"priority"`
	Fase      string `json:"phase"`
	rank      int
}

type C0Opcion struct {
	Opcion  string `json:"option"`
	Puntaje string `json:"score,omitempty"`
}

type C0Decision struct {
	ID        string     `json:"id"`
	Doc       string     `json:"doc"`
	Domain    string     `json:"domain,omitempty"`
	Pregunta  string     `json:"question"`
	Estado    string     `json:"status"`
	Elegida   string     `json:"chosen"`
	Puntaje   string     `json:"score,omitempty"`
	ReabrirSi string     `json:"reopen_if,omitempty"`
	Opciones  []C0Opcion `json:"options,omitempty"`
	// Candidatas: «candidates:» de una decisión abierta (las que siguen en carrera).
	Candidatas []string `json:"candidates,omitempty"`
	clave      string
	rank       int
}

type C0Respuesta struct {
	ID      string `json:"id"`
	Doc     string `json:"doc"`
	Elegida string `json:"chosen"`
	Puntaje string `json:"score,omitempty"`
}

type C0Conflicto struct {
	Pregunta   string        `json:"question"`
	Respuestas []C0Respuesta `json:"answers"`
}

type C0Next struct {
	ID    string `json:"id"`
	Doc   string `json:"doc"`
	Texto string `json:"text"`
	URL   string `json:"url"`
}

type C0Metrica struct {
	ID       string `json:"id"`
	Doc      string `json:"doc"`
	Valor    string `json:"value"`
	Unidad   string `json:"unit"`
	Etiqueta string `json:"label"`
}

type C0Match struct {
	Doc     string  `json:"doc"`
	ID      string  `json:"id"`
	Type    string  `json:"type"`
	Anchor  string  `json:"anchor,omitempty"`
	Score   float64 `json:"score"`
	Snippet string  `json:"snippet"`
}

type C0Ref struct {
	ID  string `json:"id"`
	Doc string `json:"doc"`
}

// Lane0Result: la respuesta completa.
type Lane0Result struct {
	AsOf   string   `json:"as_of"`
	Scope  []string `json:"scope"` // [] = declarados, ["*"] = todos
	Corpus struct {
		Docs   int `json:"docs"`
		Of     int `json:"of"`
		Blocks int `json:"blocks"`
	} `json:"corpus"`
	Counts          map[string]int      `json:"counts"`
	WithoutEvidence []C0Ref             `json:"without_evidence"`
	State           map[string][]C0Task `json:"state"`
	Decisions       []C0Decision        `json:"decisions"`
	// OpenDecisions: @decision sin «elegida» y no descartadas (abierta, pendiente…), con sus
	// opciones; en orden estable (roadmap primero, luego id).
	OpenDecisions []C0Decision  `json:"open_decisions"`
	Conflicts     []C0Conflicto `json:"conflicts"`
	Next          *C0Next       `json:"next,omitempty"`
	Metrics       []C0Metrica   `json:"metrics"`
	Matches       []C0Match     `json:"matches,omitempty"`
	MatchMode     string        `json:"match_mode,omitempty"`
}

var estadosC0 = []string{"hecho", "en_curso", "pendiente", "bloqueado"}

// sinTilde: letras latinas con diacrítico → base (lo que hace NFD + quitar marcas en el kit,
// para los textos del corpus; sin dependencias nuevas).
var sinTilde = func() map[rune]rune {
	m := map[rune]rune{}
	for base, xs := range map[rune]string{'a': "áàâäãåā", 'e': "éèêëē", 'i': "íìîïī", 'o': "óòôöõō", 'u': "úùûüū", 'n': "ñ", 'c': "ç", 'y': "ýÿ"} {
		for _, x := range xs {
			m[x] = base
		}
	}
	return m
}()

// normC0: minúsculas, sin tildes, espacios a «_» (como norm() del kit).
func normC0(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if x, ok := sinTilde[r]; ok {
			r = x
		} else if r >= 0x300 && r <= 0x36f { // marca combinante suelta
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), "_")
}

// OpcionesDecision: «opcion:» repetida (kit) u «opciones: a · b» / «a | b» (1.1 §11).
func OpcionesDecision(rep []string, opciones string) []string {
	if len(rep) > 0 {
		return rep
	}
	var parts []string
	if strings.Contains(opciones, "|") {
		parts = strings.Split(opciones, "|")
	} else {
		parts = strings.Split(opciones, " · ")
	}
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// PuntajeElegida: con un «puntaje:» por opción, el de la posición de la elegida; uno solo
// es el de la decisión; si no se puede saber cuál corresponde, "" (nunca el de otra opción).
func PuntajeElegida(opciones, pts []string, elegida string) string {
	if len(pts) <= 1 {
		if len(pts) == 1 {
			return pts[0]
		}
		return ""
	}
	if len(pts) != len(opciones) {
		return ""
	}
	for i, o := range opciones {
		if normC0(o) == normC0(elegida) {
			return pts[i]
		}
	}
	return ""
}

type c0Bloque struct {
	ruta, id, tipo string
	ord, linea     int
	props          map[string][]string
	cuerpo         string
	rank           int
}

func (b *c0Bloque) one(k, fb string) string {
	if v := b.props[k]; len(v) > 0 && v[0] != "" {
		return v[0]
	}
	return fb
}

func primeraLinea(cuerpo string) string {
	for _, l := range strings.Split(cuerpo, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// ambitoDe: columna archivo.ambito; un índice anterior a ella la tiene NULL y se lee del disco.
func (w *Workspace) ambitosC0() (map[string]string, map[string]string, error) {
	rows, err := w.DB.Query("SELECT ruta, ambito, coalesce(doc_id,'') FROM archivo ORDER BY ruta")
	if err != nil {
		return nil, nil, err
	}
	out, ids := map[string]string{}, map[string]string{}
	var faltan []string
	for rows.Next() {
		var ruta, docID string
		var amb *string
		if err := rows.Scan(&ruta, &amb, &docID); err != nil {
			rows.Close()
			return nil, nil, err
		}
		ids[ruta] = docID
		if amb == nil {
			faltan = append(faltan, ruta)
			continue
		}
		out[ruta] = *amb
	}
	rows.Close()
	for _, ruta := range faltan {
		if b, err := w.LeerFuente(ruta); err == nil {
			out[ruta] = lnd.Parse(string(b)).Ambito()
		} else {
			out[ruta] = ""
		}
	}
	return out, ids, nil
}

// Lane0 responde el estado del proyecto. No usa vectores ni modelo.
func (w *Workspace) Lane0(o Lane0Opts) (Lane0Result, error) {
	r := Lane0Result{AsOf: o.AsOf, Scope: []string{}, Counts: map[string]int{}, State: map[string][]C0Task{},
		WithoutEvidence: []C0Ref{}, Decisions: []C0Decision{}, OpenDecisions: []C0Decision{}, Conflicts: []C0Conflicto{}, Metrics: []C0Metrica{}}
	todos := len(o.Scope) == 1 && o.Scope[0] == "*"
	quiero := map[string]bool{}
	for _, s := range o.Scope {
		quiero[normC0(s)] = true
	}
	if o.Scope != nil {
		r.Scope = o.Scope
	}
	amb, _, err := w.ambitosC0()
	if err != nil {
		return r, err
	}
	enAmbito := func(ruta string) bool {
		a := normC0(amb[ruta])
		switch {
		case todos:
			return true
		case len(quiero) == 0:
			return a != ""
		default:
			return quiero[a]
		}
	}
	usados := map[string]bool{}
	for ruta := range amb {
		r.Corpus.Of++
		if enAmbito(ruta) {
			usados[ruta] = true
			r.Corpus.Docs++
		}
	}
	rows, err := w.DB.Query("SELECT ruta, ord, coalesce(id,''), tipo, props, coalesce(cuerpo,''), linea FROM bloque WHERE tipo NOT IN ('md','tombstone')" + andVis(o.IncludeHidden, "bloque") + " ORDER BY ruta, ord")
	if err != nil {
		return r, err
	}
	var bs []c0Bloque
	for rows.Next() {
		var b c0Bloque
		var pj string
		if err := rows.Scan(&b.ruta, &b.ord, &b.id, &b.tipo, &pj, &b.cuerpo, &b.linea); err != nil {
			rows.Close()
			return r, err
		}
		if !usados[b.ruta] {
			continue
		}
		var ps []lnd.Prop
		json.Unmarshal([]byte(pj), &ps)
		b.props = map[string][]string{}
		for _, p := range ps {
			k := w.Esq.CampoCanon(p.K)
			b.props[k] = append(b.props[k], strings.TrimSpace(p.V))
		}
		if normC0(amb[b.ruta]) == "roadmap" {
			b.rank = 0
		} else {
			b.rank = 1
		}
		bs = append(bs, b)
	}
	rows.Close()
	r.Corpus.Blocks = len(bs)

	var decs []C0Decision
	var nexts []C0Next
	nextRank := map[string]int{}
	for i := range bs {
		b := &bs[i]
		tipo, dom := b.tipo, ""
		if i := strings.IndexByte(tipo, '.'); i > 0 {
			dom, tipo = tipo[:i], tipo[i+1:]
		}
		switch tipo {
		case "task":
			t := C0Task{ID: b.id, Doc: b.ruta, rank: b.rank, Titulo: b.one("titulo", b.id),
				Estado:    normC0(w.Esq.ValorCanon("estado", b.one("estado", "pendiente"))),
				Entrega:   b.one("entrega", b.one("evidencia", "")),
				Prioridad: b.one("prioridad", ""), Fase: b.one("fase", "")}
			r.State[t.Estado] = append(r.State[t.Estado], t)
			if t.Estado == "hecho" && t.Entrega == "" {
				r.WithoutEvidence = append(r.WithoutEvidence, C0Ref{t.ID, t.Doc})
			}
		case "decision":
			ops := OpcionesDecision(b.props["opcion"], b.one("opciones", ""))
			pts := b.props["puntaje"]
			eleg := b.one("elegida", "")
			preg := b.one("pregunta", b.one("titulo", b.id))
			if x := b.one("dominio", ""); x != "" {
				dom = x
			} else if i := strings.IndexByte(b.id, '.'); dom == "" && i > 0 {
				dom = b.id[:i]
			}
			d := C0Decision{ID: b.id, Doc: b.ruta, Domain: normC0(dom), rank: b.rank, Pregunta: preg, clave: normC0(dom) + "\x00" + normC0(preg),
				Estado: normC0(w.Esq.ValorCanon("estado", b.one("estado", "abierta"))), Elegida: eleg,
				Puntaje: PuntajeElegida(ops, pts, eleg), ReabrirSi: b.one("reabrir_si", "")}
			for _, c := range b.props["candidatas"] {
				d.Candidatas = append(d.Candidatas, OpcionesDecision(nil, c)...)
			}
			for j, op := range ops {
				x := C0Opcion{Opcion: op}
				if j < len(pts) {
					x.Puntaje = pts[j]
				}
				d.Opciones = append(d.Opciones, x)
			}
			decs = append(decs, d)
		case "cta":
			n := C0Next{ID: b.id, Doc: b.ruta, Texto: b.one("texto", b.one("titulo", "")), URL: b.one("url", "")}
			nextRank[b.ruta+"#"+b.id] = b.rank
			nexts = append(nexts, n)
		case "stat":
			r.Metrics = append(r.Metrics, C0Metrica{ID: b.id, Doc: b.ruta, Valor: b.one("valor", ""), Unidad: b.one("unidad", ""), Etiqueta: b.one("etiqueta", "")})
		}
	}
	for _, e := range estadosC0 {
		if r.State[e] == nil {
			r.State[e] = []C0Task{}
		}
	}
	for k, ts := range r.State {
		sort.SliceStable(ts, func(i, j int) bool {
			if ts[i].rank != ts[j].rank {
				return ts[i].rank < ts[j].rank
			}
			return ts[i].ID < ts[j].ID
		})
		r.Counts[k] = len(ts)
	}
	for _, d := range decs {
		switch {
		case d.Estado == "descartada":
		case d.Elegida != "":
			r.Decisions = append(r.Decisions, d)
		default:
			r.OpenDecisions = append(r.OpenDecisions, d)
		}
	}
	for _, ds := range [][]C0Decision{r.Decisions, r.OpenDecisions} {
		sort.SliceStable(ds, func(i, j int) bool {
			a, z := ds[i], ds[j]
			if a.rank != z.rank {
				return a.rank < z.rank
			}
			if a.ID != z.ID {
				return a.ID < z.ID
			}
			return a.Doc < z.Doc
		})
	}
	var claves []string
	grupos := map[string][]C0Decision{}
	for _, d := range r.Decisions {
		if _, ok := grupos[d.clave]; !ok {
			claves = append(claves, d.clave)
		}
		grupos[d.clave] = append(grupos[d.clave], d)
	}
	for _, k := range claves {
		g := grupos[k]
		distintas := map[string]bool{}
		for _, d := range g {
			distintas[normC0(d.Elegida)] = true
		}
		if len(distintas) > 1 {
			c := C0Conflicto{Pregunta: g[0].Pregunta}
			for _, d := range g {
				c.Respuestas = append(c.Respuestas, C0Respuesta{d.ID, d.Doc, d.Elegida, d.Puntaje})
			}
			r.Conflicts = append(r.Conflicts, c)
		}
	}
	sort.SliceStable(nexts, func(i, j int) bool {
		a, z := nextRank[nexts[i].Doc+"#"+nexts[i].ID], nextRank[nexts[j].Doc+"#"+nexts[j].ID]
		if a != z {
			return a < z
		}
		return nexts[i].ID < nexts[j].ID
	})
	if len(nexts) > 0 {
		r.Next = &nexts[0]
	}
	if q := strings.TrimSpace(o.Query); q != "" {
		lim := o.Limit
		if lim <= 0 {
			lim = 8
		}
		res, modo, err := w.Consulta(Filtro{Texto: q, Max: 200, ConTexto: true, IncludeHidden: o.IncludeHidden})
		if err != nil {
			return r, err
		}
		r.MatchMode = modo
		for _, x := range res {
			if !usados[x.Ruta] {
				continue
			}
			sn := primeraLinea(x.Texto)
			if rs := []rune(sn); len(rs) > 160 {
				sn = string(rs[:160])
			}
			r.Matches = append(r.Matches, C0Match{Doc: x.Ruta, ID: x.ID, Type: x.Tipo, Anchor: x.Anchor, Score: x.Puntaje, Snippet: sn})
			if len(r.Matches) == lim {
				break
			}
		}
	}
	return r, nil
}

// Text: forma de prompt (como toPrompt del kit, con rótulos en inglés).
func (c Lane0Result) Text(todasMetricas bool) string {
	var L []string
	sc := "declared scope"
	if len(c.Scope) == 1 && c.Scope[0] == "*" {
		sc = "all"
	} else if len(c.Scope) > 0 {
		sc = strings.Join(c.Scope, ",")
	}
	L = append(L, fmt.Sprintf("CONTEXT · %s · scope %s · %d/%d documents · %d blocks", c.AsOf, sc, c.Corpus.Docs, c.Corpus.Of, c.Corpus.Blocks))
	st := fmt.Sprintf("STATE  done %d · in progress %d · pending %d", c.Counts["hecho"], c.Counts["en_curso"], c.Counts["pendiente"])
	if c.Counts["bloqueado"] > 0 {
		st += fmt.Sprintf(" · blocked %d", c.Counts["bloqueado"])
	}
	L = append(L, st)
	for _, x := range c.Conflicts {
		L = append(L, "CONFLICT "+x.Pregunta)
		for _, r := range x.Respuestas {
			p := ""
			if r.Puntaje != "" {
				p = " (" + r.Puntaje + ")"
			}
			L = append(L, "          "+r.ID+" → "+r.Elegida+p)
		}
	}
	fmtT := func(ts []C0Task) string {
		var out []string
		for _, t := range ts {
			s := t.ID + " · " + t.Titulo
			if t.Prioridad != "" {
				s += " [" + t.Prioridad + "]"
			}
			out = append(out, s)
		}
		return strings.Join(out, " | ")
	}
	for _, e := range [][2]string{{"en_curso", "IN PROGRESS "}, {"pendiente", "PENDING "}, {"bloqueado", "BLOCKED "}} {
		if len(c.State[e[0]]) > 0 {
			L = append(L, e[1]+fmtT(c.State[e[0]]))
		}
	}
	if len(c.WithoutEvidence) > 0 {
		var ids []string
		for _, x := range c.WithoutEvidence {
			ids = append(ids, x.ID)
		}
		L = append(L, "DONE WITHOUT EVIDENCE "+strings.Join(ids, " · "))
	}
	for _, d := range c.Decisions {
		s := "DECISION  " + d.ID + " · " + d.Pregunta + " → " + d.Elegida
		if d.Puntaje != "" {
			s += " (" + d.Puntaje + ")"
		}
		if d.ReabrirSi != "" {
			s += " · reopen if: " + d.ReabrirSi
		}
		L = append(L, s)
	}
	for _, d := range c.OpenDecisions {
		s := "OPEN DECISION  " + d.ID + " · " + d.Pregunta + " · " + d.Estado
		if len(d.Opciones) > 0 {
			var ops []string
			for _, o := range d.Opciones {
				ops = append(ops, o.Opcion)
			}
			s += " · options: " + strings.Join(ops, " | ")
		}
		if len(d.Candidatas) > 0 {
			s += " · candidates: " + strings.Join(d.Candidatas, " | ")
		}
		L = append(L, s)
	}
	if c.Next != nil {
		L = append(L, "NEXT "+c.Next.ID+" · "+c.Next.Texto)
	}
	if len(c.Matches) > 0 {
		L = append(L, "MATCHES")
		for _, m := range c.Matches {
			L = append(L, "  "+m.Doc+" · @"+m.Type+" "+m.ID+" — "+m.Snippet)
		}
	}
	ms := c.Metrics
	extra := 0
	if !todasMetricas && len(ms) > 6 {
		extra, ms = len(ms)-6, ms[:6]
	}
	if len(ms) > 0 {
		var xs []string
		for _, m := range ms {
			xs = append(xs, m.Valor+m.Unidad+" "+m.Etiqueta)
		}
		s := "METRICS  " + strings.Join(xs, " · ")
		if extra > 0 {
			s += fmt.Sprintf(" · (+%d)", extra)
		}
		L = append(L, s)
	}
	return strings.Join(L, "\n") + "\n"
}
