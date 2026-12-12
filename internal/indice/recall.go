package indice

// Recall: 4-way retrieval fused with Reciprocal Rank Fusion and packed into a token budget.
// Pure Go, no LLM. Lanes, each a ranked list of blocks:
//   - bm25: FTS5 keyword search (AND, then OR fallback), as «query --keyword»;
//   - vector: sqlite-vec KNN of the query embedding (paquidermus-vec build only, and only when the
//     index holds vectors of the configured model); the static build reports it «unavailable»
//     and fuses the other three lanes;
//   - graph: blocks one relation away (out or in) from the bm25+vector seeds, ranked by the
//     summed 1/rank of the seeds they touch;
//   - temporal: with a window (--since/--until, or ISO dates YYYY, YYYY-MM, YYYY-MM-DD in the
//     query, which are then removed from the text the bm25 and vector lanes search) the blocks
//     dated inside it, newest first; without one, the candidates of the other
//     lanes that carry a date, newest first.
// Every lane reads through the hidden-block filter (ReadOpts / Filtro.IncludeHidden), so a hidden
// block never enters a lane nor the fused list. Fusion: score = Σ 1/(k+rank) with k = RRFK (60),
// ties by path:line. Packing: packBudget (same rules as context).

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Recall lane names, in fusion order.
const (
	LaneBM25     = "bm25"
	LaneVector   = "vector"
	LaneGraph    = "graph"
	LaneTemporal = "temporal"
)

// RecallLanes: every lane, in fusion order.
var RecallLanes = []string{LaneBM25, LaneVector, LaneGraph, LaneTemporal}

// Lane states.
const (
	LaneOK          = "ok"
	LaneEmpty       = "empty"       // ran, no hits
	LaneUnavailable = "unavailable" // could not run (static build, no vectors, endpoint down…)
	LaneOff         = "off"         // not requested
)

// RecallOpts: input of Recall. Zero values take the defaults.
type RecallOpts struct {
	Query         string
	MaxTokens     int      // budget (default DefaultBudget)
	Max           int      // fused candidates considered (default 20); each lane returns up to 3×Max
	Lanes         []string // subset of RecallLanes (default all)
	Since, Until  string   // temporal window: YYYY, YYYY-MM or YYYY-MM-DD (inclusive)
	IncludeHidden bool
}

// RecallLane: what one lane did.
type RecallLane struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Hits   int    `json:"hits"`
	Reason string `json:"reason,omitempty"`
}

// RecallBlock: one fused block. Score is the RRF score; Ranks gives its 1-based rank per lane.
type RecallBlock struct {
	CtxBlock
	Ranks map[string]int `json:"ranks"`
	Date  string         `json:"date,omitempty"`
}

// RecallWindow: the temporal window in use.
type RecallWindow struct {
	Since  string `json:"since"`
	Until  string `json:"until"`
	Source string `json:"source"` // flags | query
}

// RecallResult: what recall returns.
type RecallResult struct {
	Query      string        `json:"query"`
	MaxTokens  int           `json:"max_tokens"`
	Used       int           `json:"used"`
	K          int           `json:"rrf_k"`
	Build      string        `json:"build"`
	Window     *RecallWindow `json:"window,omitempty"`
	Lanes      []RecallLane  `json:"lanes"`
	Blocks     []RecallBlock `json:"blocks"`
	Candidates int           `json:"candidates"`
	Omitted    int           `json:"omitted"`
	Warnings   []Warning     `json:"warnings,omitempty"`
}

// Recall runs the requested lanes, fuses them with RRF and packs the best blocks into MaxTokens.
// e may be nil (no vector lane). Output depends only on the index, the options and e.
func (w *Workspace) Recall(ctx context.Context, e Embebedor, o RecallOpts) (RecallResult, error) {
	if o.MaxTokens <= 0 {
		o.MaxTokens = DefaultBudget
	}
	if o.Max <= 0 {
		o.Max = 20
	}
	out := RecallResult{Query: o.Query, MaxTokens: o.MaxTokens, K: RRFK, Build: Build, Blocks: []RecallBlock{}}
	pedidas := map[string]bool{}
	for _, l := range o.Lanes {
		for _, x := range strings.Split(l, ",") {
			if x = strings.ToLower(strings.TrimSpace(x)); x != "" {
				pedidas[x] = true
			}
		}
	}
	for x := range pedidas {
		if !contiene(RecallLanes, x) {
			return out, fmt.Errorf("unknown recall lane %q (lanes: %s)", x, strings.Join(RecallLanes, ","))
		}
	}
	activa := func(l string) bool { return len(pedidas) == 0 || pedidas[l] }
	win, err := ventanaRecall(o)
	if err != nil {
		return out, err
	}
	out.Window = win
	depth := o.Max * 3
	q := strings.TrimSpace(o.Query)
	if win != nil && win.Source == "query" {
		// the dates set the window; the text lanes search the rest of the question
		q = strings.Join(strings.Fields(reFechaQuery.ReplaceAllString(q, " ")), " ")
	}
	f := Filtro{Texto: q, Max: depth, ConTexto: true, IncludeHidden: o.IncludeHidden}
	por := map[string]Resultado{}
	listas := map[string][]string{}
	estado := map[string]RecallLane{}
	poner := func(lane string, rs []Resultado, err error) {
		if err != nil {
			estado[lane] = RecallLane{Name: lane, Status: LaneUnavailable, Reason: err.Error()}
			return
		}
		var ks []string
		for _, r := range rs {
			k := claveRes(r)
			if _, ok := por[k]; !ok {
				por[k] = r
			}
			ks = append(ks, k)
		}
		listas[lane] = ks
		st := LaneOK
		if len(ks) == 0 {
			st = LaneEmpty
		}
		estado[lane] = RecallLane{Name: lane, Status: st, Hits: len(ks)}
	}
	if activa(LaneBM25) {
		if q == "" {
			poner(LaneBM25, nil, nil)
		} else {
			rs, _, err := w.Consulta(f)
			poner(LaneBM25, rs, err)
		}
	}
	if activa(LaneVector) {
		switch {
		case !VecDisponible:
			poner(LaneVector, nil, fmt.Errorf("static build: no vectors (use paquidermus-vec)"))
		case e == nil:
			poner(LaneVector, nil, fmt.Errorf("no embedder configured"))
		case q == "":
			poner(LaneVector, nil, nil)
		default:
			if m, _ := w.ModeloVectores(); m == "" || w.Coverage().Embedded == 0 {
				poner(LaneVector, nil, fmt.Errorf("index has no vectors: run «paquidermus embed»"))
				break
			}
			c, cancel := context.WithTimeout(ctx, 3*time.Second)
			rs, err := w.semantico(c, e, f, depth)
			cancel()
			poner(LaneVector, rs, err)
		}
	}
	if activa(LaneGraph) {
		semillas := listas[LaneBM25]
		if vs := listas[LaneVector]; len(vs) > 0 {
			semillas, _ = rrfK(RRFK, listas[LaneBM25], vs)
		}
		if len(semillas) > o.Max {
			semillas = semillas[:o.Max]
		}
		rs, err := w.laneGrafo(semillas, por, f)
		poner(LaneGraph, rs, err)
	}
	if activa(LaneTemporal) {
		var base []string
		for _, l := range []string{LaneBM25, LaneVector, LaneGraph} {
			base = append(base, listas[l]...)
		}
		rs, err := w.laneTemporal(win, base, por, f)
		poner(LaneTemporal, rs, err)
	}
	var fusion [][]string
	for _, l := range RecallLanes {
		if !activa(l) {
			out.Lanes = append(out.Lanes, RecallLane{Name: l, Status: LaneOff})
			continue
		}
		out.Lanes = append(out.Lanes, estado[l])
		fusion = append(fusion, listas[l])
	}
	ks, pts := rrfK(RRFK, fusion...)
	out.Candidates = len(ks)
	if len(ks) > o.Max {
		ks = ks[:o.Max]
	}
	bs := make([]CtxBlock, len(ks))
	rb := make([]RecallBlock, len(ks))
	for i, k := range ks {
		r := por[k]
		bs[i] = CtxBlock{Ref: ref(r), Type: r.Tipo, Status: w.estadoDe(r), Score: pts[k], Content: r.Texto}
		rb[i] = RecallBlock{Ranks: map[string]int{}, Date: w.fechaBloque(r)}
		for _, l := range RecallLanes {
			for j, x := range listas[l] {
				if x == k {
					rb[i].Ranks[l] = j + 1
					break
				}
			}
		}
	}
	var kept []int
	out.Used, kept = packBudget(bs, o.MaxTokens)
	var anclados []Resultado
	for _, i := range kept {
		anclados = append(anclados, por[ks[i]])
	}
	w.anclar(anclados)
	for j, i := range kept {
		rb[i].CtxBlock = bs[i]
		rb[i].Anchor = anclados[j].Anchor
		out.Blocks = append(out.Blocks, rb[i])
	}
	out.Omitted = out.Candidates - len(out.Blocks)
	out.Warnings = w.Inconsistencies()
	return out, nil
}

func contiene(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// laneGrafo: visible blocks one relation away from the seeds (outgoing to an existing block, or
// incoming from one), scored by Σ 1/rank of the seeds they touch; ties by path:line.
func (w *Workspace) laneGrafo(semillas []string, por map[string]Resultado, f Filtro) ([]Resultado, error) {
	pts := map[int64]float64{}
	for i, k := range semillas {
		s := por[k]
		var ns []int64
		rows, err := w.DB.Query(`SELECT d.n FROM rel r JOIN bloque d ON (d.id = r.destino OR (instr(r.destino,'#')>0 AND d.id = substr(r.destino, instr(r.destino,'#')+1)))
			WHERE r.n = ? AND d.n <> ?`+andVis(f.IncludeHidden, "d"), s.n, s.n)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var n int64
			rows.Scan(&n)
			ns = append(ns, n)
		}
		rows.Close()
		if s.ID != "" {
			rows, err = w.DB.Query(`SELECT b.n FROM rel r JOIN bloque b ON b.n = r.n
				WHERE (r.destino = ? OR r.destino LIKE ? ESCAPE '\') AND b.n <> ?`+andVis(f.IncludeHidden, "b"), s.ID, "%#"+escLike(s.ID), s.n)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var n int64
				rows.Scan(&n)
				ns = append(ns, n)
			}
			rows.Close()
		}
		vistos := map[int64]bool{}
		for _, n := range ns {
			if !vistos[n] {
				vistos[n] = true
				pts[n] += 1.0 / float64(i+1)
			}
		}
	}
	if len(pts) == 0 {
		return nil, nil
	}
	ns := make([]int64, 0, len(pts))
	for n := range pts {
		ns = append(ns, n)
	}
	sort.Slice(ns, func(i, j int) bool { return ns[i] < ns[j] })
	g := f
	g.Texto = ""
	rs, err := w.porNs(ns, g) // same filters (hidden too)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rs, func(i, j int) bool {
		if pts[rs[i].n] != pts[rs[j].n] {
			return pts[rs[i].n] > pts[rs[j].n]
		}
		return claveRes(rs[i]) < claveRes(rs[j])
	})
	if len(rs) > f.Max {
		rs = rs[:f.Max]
	}
	return rs, nil
}

// camposFechaRecall: date fields read by the temporal lane, in order (first match wins).
var camposFechaRecall = append([]string{"date", "updated", "modified", "created"}, camposFechaPropios...)

// fechaProps: the first ISO date of the props JSON of a block (date fields above), or "".
func (w *Workspace) fechaProps(props string) string {
	var ps propsTL
	if json.Unmarshal([]byte(props), &ps) != nil {
		return ""
	}
	for _, k := range camposFechaRecall {
		for _, v := range w.allTL(ps, k) {
			if d := fechaDe(v); d != "" {
				return d
			}
		}
	}
	return ""
}

func (w *Workspace) fechaBloque(r Resultado) string {
	var p string
	w.DB.QueryRow("SELECT props FROM bloque WHERE n = ?", r.n).Scan(&p)
	return w.fechaProps(p)
}

// laneTemporal: with a window, the visible blocks dated inside it; without one, the dated
// candidates of the other lanes. Newest first, ties by path:line.
func (w *Workspace) laneTemporal(win *RecallWindow, base []string, por map[string]Resultado, f Filtro) ([]Resultado, error) {
	type fechado struct {
		r Resultado
		d string
	}
	var fs []fechado
	if win != nil {
		rows, err := w.DB.Query("SELECT b.n, b.props FROM bloque b WHERE b.tipo <> 'md' AND b.props GLOB '*[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]*'" + andVis(f.IncludeHidden, "b"))
		if err != nil {
			return nil, err
		}
		fecha := map[int64]string{}
		var ns []int64
		for rows.Next() {
			var n int64
			var p string
			rows.Scan(&n, &p)
			if d := w.fechaProps(p); d != "" && d[:10] >= win.Since && d[:10] <= win.Until {
				fecha[n] = d
				ns = append(ns, n)
			}
		}
		rows.Close()
		g := f
		g.Texto = ""
		rs, err := w.porNs(ns, g) // same filters (hidden too)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			fs = append(fs, fechado{r, fecha[r.n]})
			if k := claveRes(r); por[k].Ruta == "" {
				por[k] = r
			}
		}
	} else {
		vistos := map[string]bool{}
		for _, k := range base {
			if vistos[k] {
				continue
			}
			vistos[k] = true
			if d := w.fechaBloque(por[k]); d != "" {
				fs = append(fs, fechado{por[k], d})
			}
		}
	}
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].d != fs[j].d {
			return fs[i].d > fs[j].d
		}
		return claveRes(fs[i].r) < claveRes(fs[j].r)
	})
	if len(fs) > f.Max {
		fs = fs[:f.Max]
	}
	out := make([]Resultado, len(fs))
	for i, x := range fs {
		out[i] = x.r
	}
	return out, nil
}

var reFechaQuery = regexp.MustCompile(`\b((?:19|20)\d{2})(?:-(0[1-9]|1[0-2])(?:-(0[1-9]|[12]\d|3[01]))?)?\b`)

// rangoFecha: YYYY, YYYY-MM or YYYY-MM-DD as an inclusive [from, to] of YYYY-MM-DD.
func rangoFecha(s string) (string, string, bool) {
	m := reFechaQuery.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil || m[0] != strings.TrimSpace(s) {
		return "", "", false
	}
	switch {
	case m[3] != "":
		if _, err := time.Parse("2006-01-02", m[0]); err != nil {
			return "", "", false
		}
		return m[0], m[0], true
	case m[2] != "":
		t, _ := time.Parse("2006-01", m[0])
		return m[0] + "-01", t.AddDate(0, 1, -1).Format("2006-01-02"), true
	default:
		return m[1] + "-01-01", m[1] + "-12-31", true
	}
}

// ventanaRecall: the window from Since/Until (flags win), else from the dates written in the query
// (from the earliest to the latest). Nil when there is none. Only absolute dates: no clock is read.
func ventanaRecall(o RecallOpts) (*RecallWindow, error) {
	if o.Since != "" || o.Until != "" {
		v := &RecallWindow{Since: "0000-01-01", Until: "9999-12-31", Source: "flags"}
		if o.Since != "" {
			d, _, ok := rangoFecha(o.Since)
			if !ok {
				return nil, fmt.Errorf("since: %q is not YYYY, YYYY-MM or YYYY-MM-DD", o.Since)
			}
			v.Since = d
		}
		if o.Until != "" {
			_, d, ok := rangoFecha(o.Until)
			if !ok {
				return nil, fmt.Errorf("until: %q is not YYYY, YYYY-MM or YYYY-MM-DD", o.Until)
			}
			v.Until = d
		}
		if v.Since > v.Until {
			return nil, fmt.Errorf("since %s is after until %s", v.Since, v.Until)
		}
		return v, nil
	}
	var v *RecallWindow
	for _, m := range reFechaQuery.FindAllString(o.Query, -1) {
		a, z, ok := rangoFecha(m)
		if !ok {
			continue
		}
		if v == nil {
			v = &RecallWindow{Since: a, Until: z, Source: "query"}
			continue
		}
		v.Since, v.Until = min(v.Since, a), max(v.Until, z)
	}
	return v, nil
}

// Text renders the result for humans/agents.
func (r RecallResult) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "// recall: %q used=%d/%d blocks=%d candidates=%d omitted=%d rrf_k=%d\n", r.Query, r.Used, r.MaxTokens, len(r.Blocks), r.Candidates, r.Omitted, r.K)
	var ls []string
	for _, l := range r.Lanes {
		s := fmt.Sprintf("%s=%s", l.Name, l.Status)
		if l.Status == LaneOK {
			s += fmt.Sprintf("(%d)", l.Hits)
		}
		ls = append(ls, s)
	}
	fmt.Fprintf(&b, "// lanes: %s\n", strings.Join(ls, " "))
	for _, l := range r.Lanes {
		if l.Reason != "" {
			fmt.Fprintf(&b, "// lane %s: %s\n", l.Name, l.Reason)
		}
	}
	if r.Window != nil {
		fmt.Fprintf(&b, "// window: %s..%s (%s)\n", r.Window.Since, r.Window.Until, r.Window.Source)
	}
	for _, x := range r.Warnings {
		fmt.Fprintf(&b, "// warning: %s %s %s\n", x.File, x.Code, x.Message)
	}
	for _, k := range r.Blocks {
		fmt.Fprintf(&b, "\n// %s [%s", k.Anchor, k.Type)
		if k.Status != "" {
			fmt.Fprintf(&b, " %s", k.Status)
		}
		fmt.Fprintf(&b, "] rrf=%.4f", k.Score)
		for _, l := range RecallLanes {
			if n, ok := k.Ranks[l]; ok {
				fmt.Fprintf(&b, " %s#%d", l, n)
			}
		}
		if k.Date != "" {
			fmt.Fprintf(&b, " date=%s", k.Date)
		}
		fmt.Fprintf(&b, "\n%s\n", k.Content)
	}
	return b.String()
}
