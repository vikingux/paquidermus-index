package esquema

// Diff of two versions of a pack as proposed @schema-change blocks. Only what the closed op set
// can express becomes a change; the rest (added types or fields, a removed alias, a changed
// fields: list) is listed in Notes. Both inputs must hold exactly one @pack with the same id
// (QA b09). A type absent from the new version that another given pack defines is a move to
// that pack, not a retire (QA b10).

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

type defDiff struct {
	nombre, familia, rel, modo string
	alias, obsoletos           []string
}

type ladoDiff struct {
	pack          string
	tipos, campos map[string]*defDiff
	orden, ordenC []string
	retiros       map[string]retiroDiff // retired name → its tombstone
	retirosCampo  map[string]retiroDiff
	npacks        int
}

type retiroDiff struct{ por, motivo string }

func leerLado(src string) *ladoDiff {
	l := &ladoDiff{tipos: map[string]*defDiff{}, campos: map[string]*defDiff{}, retiros: map[string]retiroDiff{}, retirosCampo: map[string]retiroDiff{}}
	d := parsear(src)
	for i := range d.Bloques {
		b := &d.Bloques[i]
		switch b.Canon {
		case "pack":
			l.npacks++
			if l.pack = strings.ToLower(b.Get("id")); l.pack == "" {
				l.pack = strings.ToLower(b.ID)
			}
		case "type":
			n := strings.ToLower(nombreBloque(b))
			x := &defDiff{nombre: n, familia: b.Get("family")}
			for _, a := range vals(b, "alias") {
				x.alias = append(x.alias, strings.ToLower(a))
			}
			for _, a := range todos(b, "deprecated") {
				x.obsoletos = append(x.obsoletos, strings.ToLower(a))
			}
			if l.tipos[n] == nil {
				l.orden = append(l.orden, n)
			}
			l.tipos[n] = x
		case "field":
			n := nombreBloque(b)
			x := &defDiff{nombre: n, rel: b.Get("relation"), modo: b.Get("mode"), alias: vals(b, "alias"), obsoletos: todos(b, "deprecated")}
			if l.campos[n] == nil {
				l.ordenC = append(l.ordenC, n)
			}
			l.campos[n] = x
		case "retire":
			n := nombreBloque(b)
			r := retiroDiff{valor(b, "replaced_by"), valor(b, "reason")}
			if k := strings.ToLower(valor(b, "kind")); k == "field" || k == "campo" {
				l.retirosCampo[n] = r
			} else {
				l.retiros[strings.ToLower(n)] = r
			}
		}
	}
	return l
}

// ResultadoDiff: proposed changes plus what the op set cannot express.
type ResultadoDiff struct {
	Pack    string   `json:"pack"`
	Changes []Cambio `json:"changes"`
	Notes   []string `json:"notes"`
	otros   []*ladoDiff
}

// ErrorDiff: inputs diff refuses (code LND-CHG-014).
type ErrorDiff struct{ Code, Msg string }

func (e *ErrorDiff) Error() string { return e.Code + " " + e.Msg }

// Diff compares pack version a with version b. otros: the new versions of other packs (any
// order; the one with b's id is skipped), used to tell a move from a retire.
func Diff(a, b string, otros ...string) (ResultadoDiff, error) {
	A, B := leerLado(a), leerLado(b)
	for _, x := range []struct {
		n string
		l *ladoDiff
	}{{"OLD", A}, {"NEW", B}} {
		if x.l.npacks != 1 {
			return ResultadoDiff{}, &ErrorDiff{ChgNoPack, fmt.Sprintf("%s holds %d @pack blocks: schema diff compares two versions of one pack", x.n, x.l.npacks)}
		}
	}
	if A.pack != B.pack {
		return ResultadoDiff{}, &ErrorDiff{ChgNoPack, fmt.Sprintf("OLD is pack %q and NEW is pack %q: schema diff compares two versions of one pack", A.pack, B.pack)}
	}
	pack := B.pack
	r := ResultadoDiff{Pack: pack, Changes: []Cambio{}, Notes: []string{}}
	for _, o := range otros {
		if l := leerLado(o); l.npacks == 1 && l.pack != pack {
			r.otros = append(r.otros, l)
		}
	}
	add := func(c Cambio) {
		if c.Pack == "" {
			c.Pack = pack
		}
		c.Status = StatusProposed
		c.ID = IDContenido(c)
		r.Changes = append(r.Changes, c)
	}
	r.lado("type", A.orden, A.tipos, B.orden, B.tipos, A.retiros, B.retiros, add)
	r.lado("field", A.ordenC, A.campos, B.ordenC, B.campos, A.retirosCampo, B.retirosCampo, add)
	return r, nil
}

// enOtro: another given pack that defines the type or field n (nil if none).
func (r *ResultadoDiff) enOtro(kind, n string) *ladoDiff {
	for _, l := range r.otros {
		if kind == "type" && l.tipos[n] != nil || kind == "field" && l.campos[n] != nil {
			return l
		}
	}
	return nil
}

func (r *ResultadoDiff) lado(kind string, ordA []string, A map[string]*defDiff, ordB []string, B map[string]*defDiff, retA, retB map[string]retiroDiff, add func(Cambio)) {
	emparejado := map[string]string{} // name in A → name in B
	usadoB := map[string]bool{}
	for _, n := range ordA {
		if B[n] != nil {
			emparejado[n], usadoB[n] = n, true
		}
	}
	for _, n := range ordA {
		if B[n] != nil {
			continue
		}
		var nuevo string
		for _, m := range ordB {
			if A[m] == nil && !usadoB[m] && (slices.Contains(B[m].alias, n) || slices.Contains(B[m].obsoletos, n)) {
				nuevo = m
				break
			}
		}
		otro := ""
		lo := r.enOtro(kind, n)
		if lo != nil {
			otro = lo.pack
		}
		switch t, retirado := retB[n]; {
		case nuevo != "":
			emparejado[n], usadoB[nuevo] = nuevo, true
			add(Cambio{Op: OpRename, Kind: kind, Target: n, New: nuevo})
		case retirado:
			add(Cambio{Op: OpRetire, Kind: kind, Target: n, ReplacedBy: t.por, Reason: t.motivo})
		case otro != "" && kind == "type":
			// apply's family rule: a family naming the source pack follows the type
			y, esperada := lo.tipos[n], A[n].familia
			if strings.EqualFold(esperada, r.Pack) {
				esperada = otro
			}
			m := Cambio{Op: OpMove, Kind: kind, Target: n, New: otro}
			if y.familia != "" && !strings.EqualFold(y.familia, esperada) {
				m.Family = y.familia
			}
			add(m)
			r.comparar(kind, n, n, A[n], y, otro, add)
		case otro != "":
			// QA b20: the field moves with its type; what changed on it is proposed against the
			// pack it lands in, after the move
			r.Notes = append(r.Notes, "field "+n+" is now defined in pack "+otro+" (it moves with its type; no change record for the move)")
			r.comparar(kind, n, n, A[n], lo.campos[n], otro, add)
		default:
			add(Cambio{Op: OpRetire, Kind: kind, Target: n, Reason: "absent in the new version and in no other pack given: approving this removes it for its users; if it moved, rerun with the other packs (--packs DIR)"})
		}
	}
	for _, n := range ordA {
		m, ok := emparejado[n]
		if !ok {
			continue
		}
		r.comparar(kind, n, m, A[n], B[m], "", add)
	}
	for _, m := range ordB {
		if !usadoB[m] {
			r.Notes = append(r.Notes, kind+" "+m+" added (additions need no change record)")
		}
	}
	var ajenos []string
	for n := range retB {
		if _, viejo := retA[n]; !viejo && A[n] == nil {
			ajenos = append(ajenos, n)
		}
	}
	sort.Strings(ajenos)
	for _, n := range ajenos {
		r.Notes = append(r.Notes, kind+" "+n+": tombstone added for a name this pack did not define (retire from another layer)")
	}
}

// comparar proposes what changed between definition x (name n, OLD) and y (name m, NEW) of one
// type or field; pack "" is the diffed pack, else the pack the definition moved to.
func (r *ResultadoDiff) comparar(kind, n, m string, x, y *defDiff, pack string, add func(Cambio)) {
	var nuevos []string
	for _, al := range y.alias {
		if !slices.Contains(x.alias, al) && al != n && !slices.Contains(y.obsoletos, al) {
			nuevos = append(nuevos, al)
		}
	}
	sort.Strings(nuevos)
	for _, al := range nuevos {
		add(Cambio{Op: OpAddAlias, Kind: kind, Pack: pack, Target: m, New: al})
	}
	for _, al := range x.alias {
		if !slices.Contains(y.alias, al) {
			r.Notes = append(r.Notes, kind+" "+m+": alias "+al+" removed (no op for it; it stops resolving)")
		}
	}
	if kind == "type" && pack == "" && y.familia != x.familia && y.familia != "" {
		add(Cambio{Op: OpMove, Kind: kind, Pack: pack, Target: m, Family: y.familia})
	}
	if kind == "field" && (y.rel != x.rel || y.modo != x.modo) {
		if y.rel == "" {
			r.Notes = append(r.Notes, "field "+m+": relation "+x.rel+" removed (no op for it)")
		} else {
			c := Cambio{Op: OpChangeRelation, Kind: kind, Pack: pack, Target: m, New: y.rel}
			if y.modo != x.modo {
				c.Mode = y.modo
			}
			add(c)
		}
	}
}
