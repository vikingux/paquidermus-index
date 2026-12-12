package indice

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Anchors: stable citations of a block.
//
// Canonical form:  PATH#ID@HASH
//   PATH  workspace-relative path with «/» separators (as stored in the index)
//   ID    block id; a block without id uses «~N» (N = 0-based block position in the file)
//   HASH  first 12 lowercase hex chars of lnd.HashAncla: sha256 of the block source lines with
//         trailing spaces cut, blank lines outside «::» values, «@@» and the closing «::»
//         dropped (1.3 §15 as fixed by the L3 fixtures; same as lnd_check v13 and the Node kit).
//         Stored in bloque.ancla; bloque.hash stays the content hash for events and embeddings.
// Escaping (PATH and ID): «%», «#», «@», «~» at the start of an ID, whitespace and control
// characters are percent-encoded as %XX (UTF-8 bytes, uppercase hex). Everything else,
// including non-ASCII letters, stays as is. Example: «docs/plan año.lnd#t-1@3f2a9c0d1e4b»
// → «docs/plan%20año.lnd#t-1@3f2a9c0d1e4b».

// AnchorHashLen: hex chars of the block hash kept in an anchor.
const AnchorHashLen = 12

func escAnchor(s string, id bool) string {
	var b strings.Builder
	for i, c := range []byte(s) {
		switch {
		case c == '%' || c == '#' || c == '@' || c <= ' ' || c == 0x7f || (id && i == 0 && c == '~'):
			fmt.Fprintf(&b, "%%%02X", c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func unescAnchor(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", fmt.Errorf("bad escape in %q", s)
		}
		v, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
		if err != nil {
			return "", fmt.Errorf("bad escape in %q", s)
		}
		b.WriteByte(byte(v))
		i += 2
	}
	return b.String(), nil
}

// MakeAnchor builds the canonical anchor.
func MakeAnchor(ruta, id string, ord int, hash string) string {
	k := "~" + strconv.Itoa(ord)
	if id != "" {
		k = escAnchor(id, true)
	}
	if len(hash) > AnchorHashLen {
		hash = hash[:AnchorHashLen]
	}
	return escAnchor(ruta, false) + "#" + k + "@" + strings.ToLower(hash)
}

// Anchor is a parsed anchor.
type Anchor struct {
	Path string
	ID   string // empty when Ord is used
	Ord  int    // -1 when ID is used
	Hash string // "" only in a 1.4 citation without «h:» (an address, never verified)
	// Type: the «@type» of a 1.4 citation («doc · @type id · h:12hex», draft 1.4 §15.2), as
	// written; the cited block must be of that type (canonical names compared).
	Type string
}

var reAnchor = regexp.MustCompile(`^([^#@]+)#([^#@]+)@([0-9a-fA-F]{12})$`)

// reCita14: «doc · @type id · h:HEX» (draft 1.4 §15.2); «· h:…» optional (then an address).
var reCita14 = regexp.MustCompile(`^(\S(?:.*\S)?)\s*·\s*@([^\s·@#]+)\s+([^\s·@#]+)(?:\s*·\s*h:([0-9a-fA-F]+))?$`)

// LooksLikeAnchor: PATH#ID@12hex, or a 1.4 citation «doc · @type id · h:12hex».
func LooksLikeAnchor(s string) bool {
	s = strings.TrimSpace(s)
	if reAnchor.MatchString(s) {
		return true
	}
	m := reCita14.FindStringSubmatch(s)
	return m != nil && len(m[4]) == AnchorHashLen
}

// ParseAnchor parses the canonical form and the 1.4 citation form.
func ParseAnchor(s string) (Anchor, error) {
	m := reAnchor.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		if c := reCita14.FindStringSubmatch(strings.TrimSpace(s)); c != nil {
			if c[4] != "" && len(c[4]) != AnchorHashLen {
				return Anchor{}, fmt.Errorf("bad citation %q: h: wants %d hex characters", s, AnchorHashLen)
			}
			return Anchor{Path: c[1], ID: c[3], Ord: -1, Hash: strings.ToLower(c[4]), Type: c[2]}, nil
		}
		return Anchor{}, fmt.Errorf("not an anchor: %q (want PATH#ID@12hex or «doc · @type id · h:12hex»)", s)
	}
	p, err := unescAnchor(m[1])
	if err != nil {
		return Anchor{}, err
	}
	a := Anchor{Path: p, Ord: -1, Hash: strings.ToLower(m[3])}
	if strings.HasPrefix(m[2], "~") {
		n, err := strconv.Atoi(m[2][1:])
		if err != nil {
			return Anchor{}, fmt.Errorf("bad block position in %q", s)
		}
		a.Ord = n
		return a, nil
	}
	if a.ID, err = unescAnchor(m[2]); err != nil {
		return Anchor{}, err
	}
	return a, nil
}

// hashDeAncla: los 12 hex del ancla de un bloque. «ancla» es la columna con la definición
// de 1.3 §15 que fijan los fixtures L3 (lnd.HashAncla); vacía en un índice anterior a ella.
// Entonces se usa el hash viejo (sha256 de Texto()) y el ancla se marca «stale»: no
// verifica hasta «scan --fresh», y no se reescribe sola.
func hashDeAncla(ancla, hash string) (string, string) {
	if ancla != "" {
		return ancla, ""
	}
	return hash, AnchorStale
}

const selAncla = "coalesce(id,''), ord, hash, coalesce(ancla,'')"

// anchorAt: current anchor of the block at ruta:linea («» if gone) and its status.
func (w *Workspace) anchorAt(ruta string, linea int) (string, string) {
	var id, h, an string
	var ord int
	if w.DB.QueryRow("SELECT "+selAncla+" FROM bloque WHERE ruta=? AND linea=?", ruta, linea).Scan(&id, &ord, &h, &an) != nil {
		return "", ""
	}
	x, st := hashDeAncla(an, h)
	return MakeAnchor(ruta, id, ord, x), st
}

// anchorOf: current anchor of the block ruta + key (id or «#ord» as in events) and its status.
func (w *Workspace) anchorOf(ruta, id string) (string, string) {
	q, arg := "SELECT "+selAncla+" FROM bloque WHERE ruta=? AND id=? ORDER BY ord LIMIT 1", any(id)
	if strings.HasPrefix(id, "#") {
		n, _ := strconv.Atoi(id[1:])
		q, arg = "SELECT "+selAncla+" FROM bloque WHERE ruta=? AND ord=?", n
	}
	var bid, h, an string
	var ord int
	if w.DB.QueryRow(q, ruta, arg).Scan(&bid, &ord, &h, &an) != nil {
		return "", ""
	}
	x, st := hashDeAncla(an, h)
	return MakeAnchor(ruta, bid, ord, x), st
}

func (w *Workspace) anclar(rs []Resultado) {
	for i := range rs {
		rs[i].Anchor, rs[i].AnchorStatus = w.anchorAt(rs[i].Ruta, rs[i].Linea)
	}
}

// AnclasViejas: bloques indexados sin el hash de ancla actual (índice anterior a la
// columna «ancla»). Mientras sea > 0, sus anclas resuelven «stale»: corre «scan --fresh».
func (w *Workspace) AnclasViejas() int {
	var n int
	w.DB.QueryRow("SELECT count(*) FROM bloque WHERE tipo <> 'md' AND coalesce(ancla,'') = ''").Scan(&n)
	return n
}

// Resolution of one anchor.
type Resolution struct {
	Anchor        string     `json:"anchor"`
	Status        string     `json:"status"` // ok | stale | missing | invalid
	Verified      bool       `json:"verified"`
	CurrentAnchor string     `json:"current_anchor,omitempty"`
	Block         *Resultado `json:"block,omitempty"`
	Tombstone     *Change    `json:"tombstone,omitempty"`
	Warning       string     `json:"warning,omitempty"`
	Error         string     `json:"error,omitempty"`
}

// Anchor statuses.
const (
	AnchorOK      = "ok"
	AnchorStale   = "stale"
	AnchorMissing = "missing"
	AnchorInvalid = "invalid"

	// WarnReindex: el bloque se indexó antes del hash de ancla actual; «scan --fresh».
	WarnReindex = "anchor-reindex-needed"
	// WarnSinHash: a 1.4 citation without «h:» (an address): the block is shown, not verified.
	WarnSinHash = "citation-without-hash"
	// WarnHashViejo: el ancla trae el hash viejo (sha256 de Texto()); citar con current_anchor.
	WarnHashViejo = "anchor-old-hash-method"
)

// Resolve verifies one anchor; withText includes the block text.
// A hidden block looks missing (same error as a block that is not there).
func (w *Workspace) Resolve(s string, withText bool) Resolution {
	return w.ResolveOpts(s, withText, ReadOpts{})
}

// ResolveOpts is Resolve with shared read options.
func (w *Workspace) ResolveOpts(s string, withText bool, o ReadOpts) Resolution {
	r := Resolution{Anchor: s}
	a, err := ParseAnchor(s)
	if err != nil {
		r.Status, r.Error = AnchorInvalid, err.Error()
		return r
	}
	const sel = "SELECT ruta, linea, coalesce(id,''), tipo, familia, coalesce(titulo,''), texto, hash, coalesce(ancla,''), ord FROM bloque"
	// una @tumba (borrador 1.4 §15.4) con el mismo id no es el bloque citado
	q, arg := sel+" WHERE ruta=? AND id=? AND tipo <> 'tombstone'"+andVis(o.IncludeHidden, "bloque")+" ORDER BY ord LIMIT 1", any(a.ID)
	key := a.ID
	if a.Ord >= 0 {
		q, arg, key = sel+" WHERE ruta=? AND ord=?"+andVis(o.IncludeHidden, "bloque"), a.Ord, fmt.Sprintf("#%d", a.Ord)
	}
	var b Resultado
	var h, an string
	var ord int
	if err := w.DB.QueryRow(q, a.Path, arg).Scan(&b.Ruta, &b.Linea, &b.ID, &b.Tipo, &b.Familia, &b.Titulo, &b.Texto, &h, &an, &ord); err != nil {
		r.Status = AnchorMissing
		r.Error = fmt.Sprintf("no block %s in %s", key, a.Path)
		var tl int
		if a.ID != "" && w.DB.QueryRow("SELECT linea FROM bloque WHERE ruta=? AND id=? AND tipo='tombstone' ORDER BY ord LIMIT 1", a.Path, a.ID).Scan(&tl) == nil {
			// 1.3 tiene tres resultados: sigue «missing»; la tumba dice adónde fue (1.4: «tombstone»)
			r.Tombstone = &Change{Evento: Evento{Ruta: a.Path, ID: a.ID, Cambio: ChangeTombstone}, Tombstone: true}
			r.Warning = "anchor-tombstone"
			return r
		}
		var e Evento
		if w.DB.QueryRow(`SELECT n, ruta, coalesce(id,''), cambio, ts FROM evento WHERE ruta=? AND ((id=? AND cambio='baja') OR cambio='archivo_baja') ORDER BY n DESC LIMIT 1`, a.Path, key).
			Scan(&e.N, &e.Ruta, &e.ID, &e.Cambio, &e.TS) == nil {
			e.Cambio = cambioPublico(e.Cambio)
			r.Tombstone = &Change{Evento: e, Tombstone: true}
		}
		return r
	}
	if a.Type != "" && w.Esq.TipoCanon(a.Type) != b.Tipo {
		// 1.4: the citation names the block by type and id; another type with that id is not it
		r.Status = AnchorMissing
		r.Error = fmt.Sprintf("no @%s %s in %s (that id is a @%s)", a.Type, a.ID, a.Path, b.Tipo)
		return r
	}
	x, st := hashDeAncla(an, h)
	b.Anchor, b.AnchorStatus = MakeAnchor(b.Ruta, b.ID, ord, x), st
	r.CurrentAnchor = b.Anchor
	if !withText {
		b.Texto = ""
	}
	r.Block = &b
	switch {
	case a.Hash == "":
		// 1.4 §15.2: a citation without «h:» is an address: shown, never presented as verified
		r.Status, r.Warning = AnchorStale, WarnSinHash
	case an == "":
		// índice anterior al hash de ancla actual: no se puede verificar; no se adivina
		r.Status, r.Warning = AnchorStale, WarnReindex
	case strings.HasPrefix(an, a.Hash):
		r.Status, r.Verified = AnchorOK, true
	case strings.HasPrefix(h, a.Hash):
		// el texto no cambió, pero el ancla se calculó con el hash viejo: hay que volver a citar
		r.Status, r.Warning = AnchorStale, WarnHashViejo
	default:
		r.Status, r.Warning = AnchorStale, "anchor-stale"
	}
	return r
}

// ResolveAll: batch verification of citations.
func (w *Workspace) ResolveAll(anchors []string) []Resolution {
	return w.ResolveAllOpts(anchors, ReadOpts{})
}

// ResolveAllOpts is ResolveAll with shared read options.
func (w *Workspace) ResolveAllOpts(anchors []string, o ReadOpts) []Resolution {
	out := make([]Resolution, 0, len(anchors))
	for _, s := range anchors {
		out = append(out, w.ResolveOpts(s, false, o))
	}
	return out
}
