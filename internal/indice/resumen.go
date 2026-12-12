package indice

// Extractive summaries, pure Go, no LLM, deterministic: a block is its title plus the first
// sentence of its description-like field or its body; a file is its title plus its block counts.
// They are built at read time from the indexed (Memory Defense redacted) title, props and body,
// so they never contain what the index does not.

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"paquidermus/internal/lnd"
)

// SummaryMaxRunes caps each summary line.
const SummaryMaxRunes = 160

// campos whose value describes the block (canonical or common alias), in priority order.
var camposResumen = []string{"summary", "resumen", "摘要", "description", "descripcion", "描述", "text", "detail", "detalle", "notes", "notas", "sub"}

// recortar caps s to max runes, at a word boundary when one is close, with «…».
func recortar(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	cut := max - 1
	for i := cut; i > cut-40 && i > 0; i-- {
		if rs[i] == ' ' {
			cut = i
			break
		}
	}
	return strings.TrimRightFunc(string(rs[:cut]), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) && r != ')' }) + "…"
}

// primeraOracion: the first sentence of s (ends at . ! ? followed by space or end, or at the
// full-width 。！？ that need no space), markdown headings, tables, code and markers skipped,
// first paragraph only.
func primeraOracion(s string) string {
	var par []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "```") || strings.HasPrefix(l, "|") || strings.HasPrefix(l, "//") || strings.HasPrefix(l, "#") {
			if len(par) > 0 {
				break
			}
			continue
		}
		l = strings.TrimSpace(strings.TrimLeft(l, "#>-*+ "))
		if l == "" {
			if len(par) > 0 {
				break
			}
			continue
		}
		par = append(par, l)
	}
	rs := []rune(strings.Join(par, " "))
	for i, r := range rs {
		switch r {
		case '。', '！', '？':
			return strings.TrimSpace(string(rs[:i+1]))
		case '.', '!', '?':
			if i+1 == len(rs) || unicode.IsSpace(rs[i+1]) {
				return strings.TrimSpace(string(rs[:i+1]))
			}
		}
	}
	return strings.TrimSpace(string(rs))
}

// BlockSummary: the 1–2 line summary of a block.
func BlockSummary(tipo, id, titulo string, props []lnd.Prop, cuerpo string) string {
	l1 := strings.TrimSpace(titulo)
	if l1 == "" {
		l1 = strings.TrimSpace(tipo + " " + id)
	}
	l1 = recortar(l1, SummaryMaxRunes)
	var l2 string
	for _, k := range camposResumen {
		for _, p := range props {
			if (lnd.CampoCanon(p.K) == k || strings.EqualFold(p.K, k)) && strings.TrimSpace(p.V) != "" {
				l2 = primeraOracion(p.V)
				break
			}
		}
		if l2 != "" {
			break
		}
	}
	if l2 == "" {
		l2 = primeraOracion(cuerpo)
		if recortar(l2, SummaryMaxRunes) == l1 { // the title came from the body
			l2 = ""
		}
	}
	if l2 == "" { // short key facts instead
		var fs []string
		for _, p := range props {
			c := lnd.CampoCanon(p.K)
			if c == "title" || c == "hidden" || p.Multi || strings.TrimSpace(p.V) == "" || len(fs) == 3 {
				continue
			}
			fs = append(fs, p.K+": "+strings.TrimSpace(p.V))
		}
		l2 = strings.Join(fs, " · ")
	}
	l2 = recortar(l2, SummaryMaxRunes)
	if l2 == "" || l2 == l1 {
		return l1
	}
	return l1 + "\n" + l2
}

// summaryAt: summary of the indexed block at ruta:linea.
func (w *Workspace) summaryAt(ruta string, linea int) string {
	var tipo, id, titulo, pj, cuerpo string
	w.DB.QueryRow("SELECT coalesce(tipo,''), coalesce(id,''), coalesce(titulo,''), coalesce(props,'[]'), coalesce(cuerpo,'') FROM bloque WHERE ruta = ? AND linea = ? LIMIT 1", ruta, linea).Scan(&tipo, &id, &titulo, &pj, &cuerpo)
	var ps []lnd.Prop
	json.Unmarshal([]byte(pj), &ps)
	return BlockSummary(tipo, id, titulo, ps, cuerpo)
}

// FileSummary: 1–2 lines for a file (title, then visible block counts by type).
type FileSummary struct {
	Path    string `json:"path"`
	Summary string `json:"summary"`
	Blocks  int    `json:"blocks"`
}

// BlockSummaryOf: one block in a «summary» answer.
type BlockSummaryOf struct {
	Ref     string `json:"ref"`
	Anchor  string `json:"anchor"`
	Type    string `json:"type"`
	Line    int    `json:"line"`
	Summary string `json:"summary"`
}

// FileSummaryFull: a file summary with its blocks' summaries.
type FileSummaryFull struct {
	FileSummary
	BlockSummaries []BlockSummaryOf `json:"block_summaries,omitempty"`
}

func (w *Workspace) fileSummary(ruta string, includeHidden bool) FileSummary {
	fs := FileSummary{Path: ruta}
	var titulo string
	w.DB.QueryRow("SELECT coalesce(titulo,'') FROM archivo WHERE ruta = ?", ruta).Scan(&titulo)
	if strings.TrimSpace(titulo) == "" {
		w.DB.QueryRow("SELECT coalesce(b.titulo,'') FROM bloque b WHERE b.ruta = ? AND b.tipo <> 'md'"+andVis(includeHidden, "b")+" ORDER BY b.ord LIMIT 1", ruta).Scan(&titulo)
	}
	if strings.TrimSpace(titulo) == "" {
		titulo = ruta
	}
	var cs []string
	rows, err := w.DB.Query("SELECT b.tipo, count(*) FROM bloque b WHERE b.ruta = ? AND b.tipo <> 'md'"+andVis(includeHidden, "b")+" GROUP BY b.tipo ORDER BY 2 DESC, 1", ruta)
	if err == nil {
		for rows.Next() {
			var t string
			var n int
			rows.Scan(&t, &n)
			fs.Blocks += n
			cs = append(cs, fmt.Sprintf("%s %d", t, n))
		}
		rows.Close()
	}
	l2 := fmt.Sprintf("%d blocks", fs.Blocks)
	if fs.Blocks == 1 {
		l2 = "1 block"
	}
	if len(cs) > 0 {
		l2 += ": " + strings.Join(cs, ", ")
	}
	fs.Summary = recortar(titulo, SummaryMaxRunes) + "\n" + recortar(l2, SummaryMaxRunes)
	return fs
}

// Summaries: file summaries of the indexed files equal to or under paths (all when empty), with
// block summaries when blocks is true. Hidden blocks are left out unless includeHidden.
func (w *Workspace) Summaries(paths []string, blocks, includeHidden bool) ([]FileSummaryFull, error) {
	ms, err := w.FilesMeta(paths, includeHidden)
	if err != nil {
		return nil, err
	}
	out := []FileSummaryFull{}
	for _, m := range ms {
		f := FileSummaryFull{FileSummary: w.fileSummary(m.Path, includeHidden)}
		if blocks {
			rows, err := w.DB.Query("SELECT b.linea, coalesce(b.id,''), coalesce(b.tipo,'') FROM bloque b WHERE b.ruta = ? AND b.tipo <> 'md'"+andVis(includeHidden, "b")+" ORDER BY b.ord", m.Path)
			if err != nil {
				return nil, err
			}
			type fila struct {
				linea    int
				id, tipo string
			}
			var fl []fila
			for rows.Next() {
				var x fila
				rows.Scan(&x.linea, &x.id, &x.tipo)
				fl = append(fl, x)
			}
			rows.Close()
			for _, x := range fl {
				r := Resultado{Ruta: m.Path, Linea: x.linea, ID: x.id}
				an, _ := w.anchorAt(m.Path, x.linea)
				f.BlockSummaries = append(f.BlockSummaries, BlockSummaryOf{Ref: ref(r), Anchor: an, Type: x.tipo, Line: x.linea, Summary: w.summaryAt(m.Path, x.linea)})
			}
		}
		out = append(out, f)
	}
	return out, nil
}
