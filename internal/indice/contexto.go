package indice

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DefaultBudget: tokens for «context» when none is given.
const DefaultBudget = 2000

// EstimateTokens: ~4 characters per token.
func EstimateTokens(s string) int { return (len([]rune(s)) + 3) / 4 }

// CtxBlock: one block packed into a context answer.
type CtxBlock struct {
	Ref       string  `json:"ref"` // file#id (or file:line without id)
	Anchor    string  `json:"anchor"`
	Type      string  `json:"type"`
	Status    string  `json:"status,omitempty"`
	Score     float64 `json:"score"`
	Via       string  `json:"via,omitempty"` // neighbor of this ref (1-hop rel)
	Tokens    int     `json:"tokens"`
	Truncated bool    `json:"truncated,omitempty"`
	Content   string  `json:"content"`
}

// CtxResult: what «context» returns.
type CtxResult struct {
	Question string     `json:"question"`
	Budget   int        `json:"budget"`
	Used     int        `json:"used"`
	Mode     string     `json:"mode"`
	Vectors  string     `json:"vectors,omitempty"` // embedded/total when vectors are in use
	Blocks   []CtxBlock `json:"blocks"`
	// Summaries: block content is its extractive summary; Files: summaries of the files of the
	// packed blocks, added while they fit in the budget.
	Summaries bool          `json:"summaries,omitempty"`
	Files     []FileSummary `json:"files,omitempty"`
	Omitted   int           `json:"omitted"`
	Warnings  []Warning     `json:"warnings,omitempty"`
}

// TruncMarker closes a block cut to fit the budget.
const TruncMarker = "\n… [truncated]"

// Context: search (hybrid by default, keyword fallback), then pack hits and their 1-hop rel neighbors
// (neighbors after all hits) greedily into budget tokens, without duplicates. Hidden blocks are omitted.
func (w *Workspace) Context(ctx context.Context, e Embebedor, question string, budget int, keyword bool) (CtxResult, error) {
	return w.ContextOpts(ctx, e, question, budget, keyword, ReadOpts{})
}

// ContextOpts is Context with shared read options.
func (w *Workspace) ContextOpts(ctx context.Context, e Embebedor, question string, budget int, keyword bool, o ReadOpts) (CtxResult, error) {
	return w.ContextWith(ctx, e, question, budget, keyword, o, false)
}

// ContextWith is ContextOpts; with summaries each block is packed as its 1–2 line summary (see
// BlockSummary) and file summaries fill what is left of the budget.
func (w *Workspace) ContextWith(ctx context.Context, e Embebedor, question string, budget int, keyword bool, o ReadOpts, summaries bool) (CtxResult, error) {
	if budget <= 0 {
		budget = DefaultBudget
	}
	out := CtxResult{Question: question, Budget: budget, Blocks: []CtxBlock{}}
	hits, mode, err := w.Search(ctx, e, Filtro{Texto: question, Max: 20, ConTexto: true, IncludeHidden: o.IncludeHidden}, keyword, false)
	if err != nil {
		return out, err
	}
	out.Mode = mode
	out.Vectors = w.VectorsLabel()
	type cand struct {
		r   Resultado
		via string
	}
	var cs []cand
	for _, h := range hits {
		cs = append(cs, cand{r: h})
	}
	for _, h := range hits {
		if h.ID == "" {
			continue
		}
		es, _ := w.RelsOpts(h.ID, o)
		for _, en := range es {
			if en.Sentido == DirIn {
				if en.Otro == "" {
					continue
				}
				if rs, _ := w.GetOpts(en.Otro, o); len(rs) > 0 {
					cs = append(cs, cand{r: rs[0], via: ref(h)})
				}
				continue
			}
			if !en.Existe {
				continue
			}
			rs, _ := w.GetOpts(en.Otro, o)
			if i := strings.LastIndex(en.Otro, "#"); len(rs) == 0 && i > 0 {
				rs, _ = w.GetOpts(en.Otro[i+1:], o) // same rule as Rels' «Existe»: bare id
			}
			if len(rs) > 0 {
				cs = append(cs, cand{r: rs[0], via: ref(h)})
			}
		}
	}
	seen := map[string]bool{}
	var bs []CtxBlock
	var rutas []string
	for _, c := range cs {
		k := fmt.Sprintf("%s:%d", c.r.Ruta, c.r.Linea)
		if seen[k] {
			continue
		}
		seen[k] = true
		content := c.r.Texto
		if summaries {
			content = w.summaryAt(c.r.Ruta, c.r.Linea)
		}
		rutas = append(rutas, c.r.Ruta)
		bs = append(bs, CtxBlock{Ref: ref(c.r), Anchor: c.r.Anchor, Type: c.r.Tipo, Status: w.estadoDe(c.r), Score: c.r.Puntaje, Via: c.via, Content: content})
	}
	var kept []int
	out.Used, kept = packBudget(bs, budget)
	for _, i := range kept {
		out.Blocks = append(out.Blocks, bs[i])
	}
	if summaries {
		out.Summaries = true
		vistos := map[string]bool{}
		for _, i := range kept {
			p := rutas[i]
			if vistos[p] {
				continue
			}
			vistos[p] = true
			fs := w.fileSummary(p, o.IncludeHidden)
			if t := EstimateTokens(fs.Summary) + EstimateTokens(fs.Path) + 4; out.Used+t <= budget {
				out.Files = append(out.Files, fs)
				out.Used += t
			}
		}
	}
	out.Omitted = len(bs) - len(out.Blocks)
	out.Warnings = w.Inconsistencies()
	return out, nil
}

// packBudget fills budget tokens greedily with bs in rank order (shared by context and recall).
// Each block costs its content + ref + 4 header tokens. A block that does not fit is cut
// (TruncMarker) when at least 80 characters of content fit, else skipped; a later, smaller block
// may still fit. Kept blocks keep their rank order and the result depends only on bs and budget.
// bs is updated in place (Tokens, Truncated, Content); it returns the tokens used and the indexes kept.
func packBudget(bs []CtxBlock, budget int) (int, []int) {
	used := 0
	var kept []int
	for i := range bs {
		b := &bs[i]
		b.Tokens = EstimateTokens(b.Content) + EstimateTokens(b.Ref) + 4 // header line
		left := budget - used
		if b.Tokens <= left {
			kept = append(kept, i)
			used += b.Tokens
			continue
		}
		// truncate only when something useful fits; then stop packing
		room := (left - EstimateTokens(b.Ref) - 4 - EstimateTokens(TruncMarker)) * 4
		if room >= 80 {
			rs := []rune(b.Content)
			if room < len(rs) {
				b.Content = string(rs[:room]) + TruncMarker
			}
			b.Truncated = true
			b.Tokens = EstimateTokens(b.Content) + EstimateTokens(b.Ref) + 4
			kept = append(kept, i)
			used += b.Tokens
		}
		used = min(used, budget)
	}
	return used, kept
}

func ref(r Resultado) string {
	if r.ID != "" {
		return r.Ruta + "#" + r.ID
	}
	return fmt.Sprintf("%s:%d", r.Ruta, r.Linea)
}

func (w *Workspace) estadoDe(r Resultado) string {
	var v string
	w.DB.QueryRow(`SELECT f.valor FROM faceta f JOIN bloque b ON b.n = f.n WHERE b.ruta = ? AND b.linea = ? AND f.clave = 'estado' LIMIT 1`, r.Ruta, r.Linea).Scan(&v)
	return v
}

// Text renders the result for humans/agents.
func (c CtxResult) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "// context: %q mode=%s used=%d/%d blocks=%d omitted=%d\n", c.Question, c.Mode, c.Used, c.Budget, len(c.Blocks), c.Omitted)
	for _, w := range c.Warnings {
		fmt.Fprintf(&b, "// warning: %s %s %s\n", w.File, w.Code, w.Message)
	}
	for _, k := range c.Blocks {
		fmt.Fprintf(&b, "\n// %s [%s", k.Anchor, k.Type)
		if k.Status != "" {
			fmt.Fprintf(&b, " %s", k.Status)
		}
		fmt.Fprintf(&b, "] score=%.3f", k.Score)
		if k.Via != "" {
			fmt.Fprintf(&b, " via=%s", k.Via)
		}
		fmt.Fprintf(&b, "\n%s\n", k.Content)
	}
	for _, f := range c.Files {
		fmt.Fprintf(&b, "\n// file %s\n%s\n", f.Path, f.Summary)
	}
	return b.String()
}

// LND renders the result as an lnd-1.1 document (block content kept in a :: multiline value).
func (c CtxResult) LND() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Context: %s\n\n// perfil: lnd-1.1 · ámbito: contexto · vistas sugeridas: Web\n\n@config contexto\nmodo: %s\npresupuesto: %d\nusado: %d\nomitidos: %d\n", strings.Join(strings.Fields(c.Question), " "), c.Mode, c.Budget, c.Used, c.Omitted)
	if c.Summaries {
		b.WriteString("resumenes: si\n")
	}
	b.WriteString("@@\n")
	if len(c.Warnings) > 0 {
		b.WriteString("\n@nota avisos\ntitulo: Warnings\n\n")
		for _, w := range c.Warnings {
			fmt.Fprintf(&b, "- %s %s %s\n", strings.Join(strings.Fields(w.File), " "), w.Code, strings.Join(strings.Fields(w.Message), " "))
		}
		b.WriteString("@@\n")
	}
	for i, k := range c.Blocks {
		fmt.Fprintf(&b, "\n@nota c-%d\ntitulo: %s\nref: %s\nanchor: %s\ntipo_bloque: %s\n", i+1, k.Ref, k.Ref, k.Anchor, k.Type)
		if k.Status != "" {
			fmt.Fprintf(&b, "estado_bloque: %s\n", k.Status)
		}
		fmt.Fprintf(&b, "puntaje: %.3f\n", k.Score)
		if k.Via != "" {
			fmt.Fprintf(&b, "via: %s\n", k.Via)
		}
		fmt.Fprintf(&b, "contenido::\n%s\n::\n@@\n", valorML(k.Content))
	}
	// file summaries (context --summaries): one block per file, after the blocks, as in Text
	for i, f := range c.Files {
		fmt.Fprintf(&b, "\n@nota f-%d\ntitulo: %s\nref: %s\nbloques: %d\nresumen::\n%s\n::\n@@\n", i+1, strings.Join(strings.Fields(f.Path), " "), f.Path, f.Blocks, valorML(f.Summary))
	}
	return b.String()
}

// valorML: s as the body of a «::» multiline value (no line may close it or open a block).
func valorML(s string) string {
	s = indentar(s)
	if strings.HasPrefix(s, "::") {
		s = " " + s
	}
	return strings.ReplaceAll(s, "\n::", "\n ::")
}

func indentar(s string) string {
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		if strings.HasPrefix(l, "@") {
			ls[i] = "  " + l
		}
	}
	return strings.Join(ls, "\n")
}

// Change: an index change event; Tombstone marks deleted blocks/files.
type Change struct {
	Evento
	Tombstone bool   `json:"tombstone,omitempty"`
	Anchor    string `json:"anchor,omitempty"` // current anchor of the block (blocks still present)
	// AnchorStatus «stale»: ancla con el hash viejo hasta «scan --fresh» (no se reescribe sola)
	AnchorStatus string `json:"anchor_status,omitempty"`
	// Author: the block's last commit now (git authorship on), not necessarily this change's.
	Author *BlockAuthor `json:"author,omitempty"`
}

// ChangesResult: changes after a cursor plus the cursor to pass next time.
type ChangesResult struct {
	Changes []Change `json:"changes"`
	Cursor  string   `json:"cursor"`
	More    bool     `json:"more,omitempty"`
}

// ChangesSince: cursor is an event sequence number (as returned in «cursor»), an RFC3339 time, or empty (from the start).
// The sequence lives in the index (table evento), is monotonic and survives restarts.
func (w *Workspace) ChangesSince(cursor string, max int) (ChangesResult, error) {
	return w.ChangesSinceOpts(cursor, max, ReadOpts{})
}

// ChangesSinceOpts is ChangesSince with shared read options.
func (w *Workspace) ChangesSinceOpts(cursor string, max int, o ReadOpts) (ChangesResult, error) {
	if max <= 0 {
		max = 200
	}
	cursor = strings.TrimSpace(cursor)
	var desde int64
	var err error
	switch {
	case cursor == "":
	case strings.ContainsAny(cursor, "T:-") && len(cursor) > 9:
		t, e := time.Parse(time.RFC3339, cursor)
		if e != nil {
			return ChangesResult{}, fmt.Errorf("cursor: %q is neither a sequence number nor RFC3339", cursor)
		}
		w.DB.QueryRow("SELECT coalesce(max(n),0) FROM evento WHERE ts < ?", t.Unix()).Scan(&desde)
	default:
		desde, err = strconv.ParseInt(cursor, 10, 64)
		if err != nil || desde < 0 {
			return ChangesResult{}, fmt.Errorf("cursor: %q is neither a sequence number nor RFC3339", cursor)
		}
	}
	es, err := w.CambiosOpts(desde, max+1, o)
	if err != nil {
		return ChangesResult{}, err
	}
	out := ChangesResult{Changes: []Change{}}
	if len(es) > max {
		es, out.More = es[:max], true
	}
	last := desde
	for _, e := range es {
		c := Change{Evento: e, Tombstone: e.Cambio == ChangeDeleted || e.Cambio == ChangeFileDeleted}
		if !c.Tombstone && e.ID != "" {
			c.Anchor, c.AnchorStatus = w.anchorOf(e.Ruta, e.ID)
			c.Author = w.autorDeBloque(e.Ruta, e.ID)
		}
		out.Changes = append(out.Changes, c)
		last = e.N
	}
	out.Cursor = strconv.FormatInt(last, 10)
	return out, nil
}
