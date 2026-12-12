package lnd

// Writing names in a given language (d-a24-respuestas-1111).
//
// Reading never rewrites a file. When a tool writes or edits a block in an existing file it
// keeps the file's language: DominantLanguage tells which one, Localize writes the block's
// type and field keys in it. Rewrite with IdiomaEN is the opt-in «fmt --canonical».
// Only the type token of each «@type id» line and the key token of each «key:» / «key::»
// property line change; values, multiline bodies, comments, ids, order and line endings
// stay byte for byte.

import (
	"errors"
	"regexp"
	"strings"
)

// Diagnostic codes of Rewrite.
const (
	FmtReserved  = "LND-FMT-001" // reserved name (cita) left as is
	FmtDuplicate = "LND-FMT-002" // two keys of a block end up with the same name
	FmtSkipped   = "LND-FMT-003" // line not rewritten (control characters inside the name)
)

// ErrLoneCR: the file uses bare «\r» line breaks; Rewrite refuses rather than guess.
var ErrLoneCR = errors.New("lnd: bare carriage returns (\\r without \\n); normalize line endings first")

// zh preferred names (canonical → first zh alias), built from the embedded lexicon
// (initZH runs from lexico.go's init, after Lex is loaded).
var zhTipo, zhCampo, zhCab, zhVista map[string]string

// initZH rebuilds them from the active lexicon; only zh names past the eval are written.
func initZH() {
	zhTipo, zhCampo, zhCab, zhVista = map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	for _, g := range []struct {
		es []EntradaLexico
		m  map[string]string
	}{{Lex.Tipos, zhTipo}, {Lex.Campos, zhCampo}, {Lex.Cabecera, zhCab}, {Lex.Vistas, zhVista}} {
		for _, e := range g.es {
			if zs := e.ZHActivos(); len(zs) > 0 {
				g.m[e.EN] = zs[0]
			}
		}
	}
}

func esDe(m map[string]string) func(string) string {
	return func(c string) string {
		if s, ok := m[c]; ok {
			return s
		}
		return c
	}
}

// nameIn returns how canonical name c is written in lang; c itself when lang has no name for it.
func nameIn(c, lang string, es func(string) string, zh map[string]string) string {
	switch lang {
	case IdiomaES:
		return es(c)
	case IdiomaZH:
		if z, ok := zh[c]; ok {
			return z
		}
	}
	return c
}

// DominantLanguage returns the language (IdiomaEN, IdiomaES or IdiomaZH) most of the file's
// block types and field keys are written in. An English name only counts when it differs
// from its Spanish alias (so «id» or «hash» say nothing); former names do not count.
// Ties and files with no telling names give IdiomaEN.
func DominantLanguage(src string) string {
	n := map[string]int{}
	count := func(id, canon string, es func(string) string) {
		switch id {
		case IdiomaES, IdiomaZH:
			n[id]++
		case IdiomaEN:
			if es(canon) != canon {
				n[id]++
			}
		}
	}
	for _, b := range Parse(src).Bloques {
		if len(b.lineasAncla) == 0 {
			continue // loose Markdown
		}
		c, id := Lex.Tipo(b.TipoCrudo)
		count(id, c, TipoES)
		for _, p := range b.Props {
			c, id := Lex.Campo(p.K)
			count(id, c, CampoES)
		}
	}
	best := IdiomaEN
	for _, l := range []string{IdiomaES, IdiomaZH} {
		if n[l] > n[best] {
			best = l
		}
	}
	return best
}

// Localize writes a block (or several) with its types and keys in lang.
func Localize(block, lang string) string {
	out, _, err := Rewrite(block, lang)
	if err != nil {
		return block
	}
	return out
}

// LocalizeForFile writes block in the dominant language of file (the text it goes into)
// and returns it with that language. Every tool that writes a block into an existing file
// goes through here (d-a24-respuestas-1111: editing respects the file's language).
func LocalizeForFile(file, block string) (string, string) {
	lang := DominantLanguage(file)
	return Localize(block, lang), lang
}

// Rewrite returns src with every block type and field key in the lexicon written in lang
// (IdiomaEN = canonical). Names outside the lexicon, and the reserved «cita», stay as
// written. In file-level comments (outside blocks) it also rewrites the reserved header
// keys of the profile comment («perfil:» → «profile:», «ámbito:» → «scope:»…), the view
// names in suggested_views and the language code of «keys:», as lnd_check v12's
// lnd_keys.py does; lnd_check reports a file with mixed key languages, so the header has to
// follow. Other comment text is never touched. It is idempotent: Rewrite(Rewrite(x)) == Rewrite(x).
func Rewrite(src, lang string) (string, []Diag, error) { return RewriteWith(src, lang, nil) }

// PackNames: extra type and field names (name or alias → canonical) from installed ontology
// packs, for RewriteWith. Type keys are lowercase.
// TypeFields: keys that are names only inside one canonical block type (canonical type → key →
// canonical key), e.g. the Spanish keys of @schema-change; elsewhere the key stays as written.
type PackNames struct {
	Types, Fields map[string]string
	TypeFields    map[string]map[string]string
}

// RewriteWith is Rewrite plus pack names: with lang IdiomaEN, a type or key the lexicon does not
// know but a pack declares (@embarque, destino:) is written as the pack's canonical name
// (@shipment, destination:). The lexicon always wins, so a pack never renames a lexicon name;
// with another lang, pack names stay as written (packs carry no per-language preferred names).
func RewriteWith(src, lang string, pk *PackNames) (string, []Diag, error) {
	if strings.Contains(strings.ReplaceAll(src, "\r\n", ""), "\r") {
		return src, nil, ErrLoneCR
	}
	lines := strings.Split(src, "\n")
	var diags []Diag
	put := func(i int, nivel, cod, msg string) { diags = append(diags, Diag{i, nivel, cod, msg}) }
	doc := Parse(src)
	enBloque := make([]bool, len(lines)+2)
	for _, b := range doc.Bloques {
		if len(b.lineasAncla) > 0 {
			for i := b.Linea; i <= b.LineaFin && i <= len(lines); i++ {
				enBloque[i] = true
			}
		}
	}
	for idx, l := range lines {
		if !enBloque[idx+1] && strings.HasPrefix(l, "// ") {
			lines[idx] = "// " + cabecera(l[3:], lang)
		}
	}
	for _, b := range doc.Bloques {
		if b.Linea < 1 || b.Linea > len(lines) || len(b.lineasAncla) == 0 {
			continue // loose Markdown
		}
		// type token
		tc := b.Canon
		if c, ok := pk.tipo(b.Tipo, lang); ok {
			tc = c
		}
		l := lines[b.Linea-1]
		if m := reOpen.FindStringSubmatchIndex(l); m != nil {
			raw := l[m[2]:m[3]]
			if EsReservado(raw) {
				put(b.Linea, "aviso", FmtReserved, "@"+raw+": reserved name (draft 1.4 §15.2 anchor), left as is")
			} else if c, id := Lex.Tipo(raw); id != "" {
				if w := nameIn(c, lang, TipoES, zhTipo); w != raw {
					lines[b.Linea-1] = l[:m[2]] + w + l[m[3]:]
				}
			} else if c, ok := pk.tipo(raw, lang); ok && c != raw {
				lines[b.Linea-1] = l[:m[2]] + c + l[m[3]:]
			}
		} else {
			put(b.Linea, "aviso", FmtSkipped, "block line not rewritten")
		}
		// key tokens
		seen := map[string]string{}
		for j, p := range b.Props {
			if j >= len(b.lineasClave) {
				break
			}
			i := b.lineasClave[j]
			l := lines[i-1]
			re := reKV
			if p.Multi {
				re = reML
			}
			m := re.FindStringSubmatchIndex(l)
			if m == nil || l[m[2]:m[3]] != p.K {
				put(i, "aviso", FmtSkipped, "«"+p.K+"»: key line not rewritten")
				continue
			}
			w := p.K
			if c, id := Lex.Campo(p.K); id != "" {
				w = nameIn(c, lang, CampoES, zhCampo)
			} else if c, ok := pk.campoDe(tc, p.K, lang); ok {
				w = c
			} else if c, ok := pk.campo(p.K, lang); ok {
				w = c
			}
			if o, ok := seen[w]; ok && o != p.K {
				put(i, "aviso", FmtDuplicate, "«"+p.K+"» and «"+o+"» are both «"+w+"» now (a repeated key is a list)")
			}
			seen[w] = p.K
			if w != p.K {
				lines[i-1] = l[:m[2]] + w + l[m[3]:]
			}
		}
	}
	return strings.Join(lines, "\n"), diags, nil
}

var (
	reSepCab = regexp.MustCompile(`\s+·\s+`)
	reSegCab = regexp.MustCompile(`^(\s*)([^:：]+?)([:：])(.*)$`)
	reVista  = regexp.MustCompile(`[^,\s][^,]*?(\s*(?:,|$))`)
	reLangK  = regexp.MustCompile(`^(\s*)(es|en|zh)\b`)
)

// cabecera rewrites the reserved keys of one file-level comment line (without «// »).
func cabecera(c, lang string) string {
	seps := reSepCab.FindAllStringIndex(c, -1)
	var b strings.Builder
	prev := 0
	for i := 0; i <= len(seps); i++ {
		end := len(c)
		if i < len(seps) {
			end = seps[i][0]
		}
		seg := c[prev:end]
		if m := reSegCab.FindStringSubmatch(seg); m != nil {
			if canon, id := Lex.ClaveCabecera(m[2]); id != "" {
				val := m[4]
				switch canon {
				case "suggested_views":
					val = reVista.ReplaceAllStringFunc(val, func(v string) string {
						name := strings.TrimRight(v, ", \t")
						if cv, id := Lex.Vista(name); id != "" {
							return nameIn(cv, lang, esDe(Lex.esVista), zhVista) + v[len(name):]
						}
						return v
					})
				case "keys":
					val = reLangK.ReplaceAllString(val, "${1}"+lang)
				}
				seg = m[1] + nameIn(canon, lang, esDe(Lex.esCab), zhCab) + m[3] + val
			}
		}
		b.WriteString(seg)
		if i < len(seps) {
			b.WriteString(c[seps[i][0]:seps[i][1]])
			prev = seps[i][1]
		}
	}
	return b.String()
}

func (pk *PackNames) tipo(raw, lang string) (string, bool) {
	if pk == nil || lang != IdiomaEN {
		return "", false
	}
	c, ok := pk.Types[strings.ToLower(raw)]
	return c, ok
}

func (pk *PackNames) campoDe(tipo, k, lang string) (string, bool) {
	if pk == nil || lang != IdiomaEN {
		return "", false
	}
	c, ok := pk.TypeFields[tipo][k]
	return c, ok
}

func (pk *PackNames) campo(k, lang string) (string, bool) {
	if pk == nil || lang != IdiomaEN {
		return "", false
	}
	c, ok := pk.Fields[k]
	return c, ok
}
