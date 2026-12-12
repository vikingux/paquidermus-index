package esquema

// Apply of approved @schema-change blocks to pack sources (text in, text out; the caller
// writes the files and pack.lock). Atomic: one error-level finding and nothing is applied.
// Idempotent: each pack records the ids it applied («applied:» in its @pack block), so a
// second run changes nothing. Changes apply in file order, each one against the result of
// the previous ones, so chains (rename a→b, then add-alias on b) work.

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"paquidermus/internal/lnd"
)

// Result values of one change.
const (
	ResApplied        = "applied"
	ResAlreadyApplied = "already-applied"
	ResPending        = "pending"    // proposed: nothing happens until approved
	ResIgnored        = "ignored"    // rejected
	ResSuperseded     = "superseded" // a later change «replaces:» it
	ResError          = "error"
)

// ResultadoCambio: what apply did (or would do) with one change.
type ResultadoCambio struct {
	ID     string   `json:"id"`
	Op     string   `json:"op"`
	Status string   `json:"status"`
	Result string   `json:"result"`
	Packs  []string `json:"packs,omitempty"`
}

// Migracion: a name in user files that now resolves through a deprecated name or redirect;
// «fmt --canonical» rewrites it on request.
type Migracion struct {
	Kind string `json:"kind"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

// Plan is the outcome of Aplicar.
type Plan struct {
	Packs      map[string]string `json:"-"`       // pack id → new source (only changed packs)
	Changed    []string          `json:"changed"` // pack ids whose source changed
	Results    []ResultadoCambio `json:"results"`
	Diags      []DiagCambio      `json:"diagnostics"`
	Migrations []Migracion       `json:"migrations"`
	// BaselineMigrations: path-less baseline entries apply bound to their only path, or left
	// as they were (several paths, or none) (QA b23).
	BaselineMigrations []MigracionBase `json:"baseline_migrations"`
	op                 Opciones
}

// Usos: the 12-hex anchor hashes (lnd.HashAncla), sorted, of the indexed blocks that use one of
// nombres as their type (kind "type") or as a key (kind "field").
type Usos func(kind string, nombres []string) []string

// Opciones of AplicarCon. Ahora: the «date:» of retire tombstones. Usos nil: no index, so no
// baseline is recorded and the in-use check is skipped. Force: retire without replaced_by
// even when blocks still use the name (decision q-retire-en-uso).
type Opciones struct {
	Ahora string
	Usos  Usos
	Force bool
	// Rutas: workspace-relative files of the indexed blocks that use one of nombres (as type or
	// key, per kind) and have anchor hash h. nil: legacy baselines are not migrated.
	Rutas func(kind string, nombres []string, h string) []string
	// Migrables: packs whose legacy baselines may be rewritten (those that verify); nil: all.
	Migrables map[string]bool
}

// MigracionBase: one path-less «baseline:» entry seen by apply (QA b23). Migrated: rewritten as
// PATH#HASH because the hash is in exactly one file; otherwise Files says why not.
type MigracionBase struct {
	Pack     string   `json:"pack"`
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Hash     string   `json:"hash"`
	Files    []string `json:"files"`
	Migrated bool     `json:"migrated"`
}

// Errores reports whether the plan has error-level findings (then nothing may be written).
func (p *Plan) Errores() bool {
	for _, d := range p.Diags {
		if d.Level == "error" {
			return true
		}
	}
	return false
}

// Aplicar applies the current (approved, not superseded) changes of l to packs (id → source).
// base: the other schema layers (embedded registry, user layer) for collision checks. ahora:
// the «date:» written in retire tombstones.
func Aplicar(packs map[string]string, base []string, l *Lote, ahora string) *Plan {
	return AplicarCon(packs, base, l, Opciones{Ahora: ahora})
}

// AplicarCon is Aplicar with the workspace's uses (baseline and in-use check) and --force.
func AplicarCon(packs map[string]string, base []string, l *Lote, op Opciones) *Plan {
	ahora := op.Ahora
	p := &Plan{Packs: map[string]string{}, Results: []ResultadoCambio{}, Diags: append([]DiagCambio{}, l.Diags...), Migrations: []Migracion{}, BaselineMigrations: []MigracionBase{}, op: op}
	cur := map[string]string{}
	for k, v := range packs {
		cur[k] = v
	}
	movidos := map[string][]string{} // type → packs it left in this batch (cycle check)
	p.Diags = append(p.Diags, RevisarAplicados(l, packs)...)
	for _, c := range l.Cambios {
		r := ResultadoCambio{ID: c.ID, Op: c.Op, Status: c.Status}
		switch {
		case tieneDiag(p.Diags, c, ChgRevertir):
			r.Result = ResError
		case c.Status == StatusProposed:
			r.Result = ResPending
		case c.Status == StatusRejected:
			r.Result = ResIgnored
		case c.Status != StatusApproved:
			r.Result = ResError
		case slices.Contains(l.Superseded, c.ID):
			r.Result = ResSuperseded
		case tieneDiagError(l.Diags, c.ID, c.Line):
			r.Result = ResError
		default:
			r.Result, r.Packs = p.uno(cur, base, c, ahora, movidos)
		}
		p.Results = append(p.Results, r)
	}
	if p.Errores() {
		return p // atomic: no pack changes
	}
	if op.Rutas != nil {
		for _, id := range clavesOrdenadas(cur) {
			if op.Migrables == nil || op.Migrables[id] {
				var ms []MigracionBase
				cur[id], ms = migrarLineaBase(cur[id], id, op.Rutas)
				p.BaselineMigrations = append(p.BaselineMigrations, ms...)
			}
		}
	}
	for id, src := range cur {
		if src != packs[id] {
			p.Packs[id] = rehash(src)
			p.Changed = append(p.Changed, id)
		}
	}
	sort.Strings(p.Changed)
	return p
}

func tieneDiag(ds []DiagCambio, c Cambio, code string) bool {
	for _, d := range ds {
		if d.Code == code && d.ID == c.ID && d.Line == c.Line {
			return true
		}
	}
	return false
}

// RevisarAplicados (decision q-revertir, QA b12): a change whose id a pack already applied but
// that is no longer approved is an error. Apply never reverts: restore «approved» and write the
// reverse change (e.g. a rename back) as a new block.
func RevisarAplicados(l *Lote, packs map[string]string) []DiagCambio {
	var out []DiagCambio
	for _, c := range l.Cambios {
		if c.Status == StatusApproved || c.ID == "" {
			continue
		}
		if src, ok := packs[c.Pack]; ok {
			if _, hecho := aplicados(src)[c.ID]; hecho {
				out = append(out, DiagCambio{c.ID, c.Line, "error", ChgRevertir, fmt.Sprintf("change %s is already applied to pack %s and is now %s: apply does not revert; set it back to approved and write the reverse change as a new block", c.ID, c.Pack, c.Status)})
			}
		}
	}
	return out
}

func tieneDiagError(ds []DiagCambio, id string, linea int) bool {
	for _, d := range ds {
		if d.Level == "error" && d.ID == id && d.Line == linea {
			return true
		}
	}
	return false
}

func (p *Plan) aviso(c Cambio, code, msg string, a ...any) {
	p.Diags = append(p.Diags, DiagCambio{c.ID, c.Line, "warning", code, fmt.Sprintf(msg, a...)})
}

func (p *Plan) err(c Cambio, code, msg string, a ...any) (string, []string) {
	p.Diags = append(p.Diags, DiagCambio{c.ID, c.Line, "error", code, fmt.Sprintf(msg, a...)})
	return ResError, nil
}

// uno applies one change to cur in place.
func (p *Plan) uno(cur map[string]string, base []string, c Cambio, ahora string, movidos map[string][]string) (string, []string) {
	src, ok := cur[c.Pack]
	if !ok {
		return p.err(c, ChgNoEncontrado, "pack %q is not installed", c.Pack)
	}
	if h, hecho := aplicados(src)[c.ID]; hecho {
		if h != "" && h != HuellaCambio(c) {
			return p.err(c, ChgIDDuplicado, "id %s is already applied to pack %s with other content (%s, now %s): use a new id", c.ID, c.Pack, h, HuellaCambio(c))
		}
		return ResAlreadyApplied, []string{c.Pack}
	}
	e := Cargar(append(append([]string{}, base...), valoresOrdenados(cur)...)...)
	switch c.Op {
	case OpRename:
		return p.renombrar(cur, e, c)
	case OpAddAlias:
		return p.alias(cur, e, c)
	case OpRetire:
		return p.retirarCambio(cur, e, c, ahora)
	case OpMove:
		return p.mover(cur, c, movidos)
	case OpChangeRelation:
		b := bloqueCampo(src, c.Target)
		if b == nil {
			return p.err(c, ChgNoEncontrado, "pack %s has no @field %q", c.Pack, c.Target)
		}
		src = ponerClave(src, b, "relation", c.New)
		if c.Mode != "" {
			src = ponerClave(src, bloqueCampo(src, c.Target), "mode", c.Mode)
		}
		cur[c.Pack] = marcar(src, c)
		return ResApplied, []string{c.Pack}
	}
	return p.err(c, ChgOpDesconocida, "unknown op %q", c.Op)
}

func valoresOrdenados(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	out := make([]string, 0, len(ks))
	for _, k := range ks {
		out = append(out, m[k])
	}
	return out
}

// colision: why n cannot become a new type or field name or alias ("" if it can).
func colision(e *Esquema, kind, n string) string {
	if kind == "type" {
		t := strings.ToLower(n)
		switch {
		case lnd.EsReservado(t):
			return "reserved name"
		case e.aTipo[t] != "":
			if o := e.Obsoletos[t]; o != "" {
				return "deprecated name of type " + o
			}
			return "already a name or alias of type " + e.aTipo[t]
		case slices.Contains(e.Retirados, t) || e.NombresRetirados[t] != "":
			return "retired type name"
		case lnd.Lex.ZHPendiente(t, true):
			return "zh name pending review in the lexicon"
		}
		if c, id := lnd.Lex.Tipo(t); id != "" {
			return fmt.Sprintf("lexicon name (%s) of type %s", id, c)
		}
		return ""
	}
	switch {
	case e.aCampo[n] != "":
		if o := e.ObsoletosCampo[n]; o != "" {
			return "deprecated name of field " + o
		}
		return "already a name or alias of field " + lnd.CampoCanon(e.aCampo[n])
	case slices.Contains(e.CamposRetirados, n) || e.CamposRetiradosNombre[n] != "":
		return "retired field name"
	case lnd.Lex.ZHPendiente(n, false):
		return "zh name pending review in the lexicon"
	}
	if c, id := lnd.Lex.Campo(n); id != "" {
		return fmt.Sprintf("lexicon key (%s) of field %s", id, c)
	}
	if e.campoListado(n) {
		return "already declared in a type's fields:"
	}
	return ""
}

func (p *Plan) noEncontradoTipo(e *Esquema, c Cambio) (string, []string) {
	if o := e.Obsoletos[strings.ToLower(c.Target)]; o != "" {
		return p.err(c, ChgNoEncontrado, "%q is a deprecated name of type %s: target %s", c.Target, o, o)
	}
	return p.err(c, ChgNoEncontrado, "pack %s defines no type %q", c.Pack, c.Target)
}

func (p *Plan) renombrar(cur map[string]string, e *Esquema, c Cambio) (string, []string) {
	src := cur[c.Pack]
	if c.Kind == "type" {
		b := bloqueTipo(src, c.Target)
		if b == nil {
			return p.noEncontradoTipo(e, c)
		}
		// QA b17: a name that already belongs to this same type (its deprecated name after an
		// earlier rename, or an alias) can become its name again: the reverse change
		mismo := e.TipoCanon(c.Target) != "" && e.aTipo[strings.ToLower(c.New)] == e.TipoCanon(c.Target) && e.TipoCanon(c.Target) != strings.ToLower(c.New)
		if why := colision(e, "type", c.New); why != "" && !mismo {
			return p.err(c, ChgColision, "rename %s → %s: %s", c.Target, c.New, why)
		}
		viejo := b.Get("name")
		if viejo == "" {
			viejo = b.ID
		}
		src = ponerClave(src, b, "name", c.New)
		if mismo {
			src = quitarNombre(src, bloqueTipo(src, c.New), c.New, true)
		}
		src = anadirClave(src, bloqueTipo(src, c.New), "alias", viejo)
		src = anadirClave(src, bloqueTipo(src, c.New), "deprecated", viejo)
		cur[c.Pack] = marcar(src, c)
		p.Migrations = append(p.Migrations, Migracion{"type", strings.ToLower(viejo), strings.ToLower(c.New)})
		return ResApplied, []string{c.Pack}
	}
	b := bloqueCampo(src, c.Target)
	if b == nil && !listado(src, c.Target) {
		return p.err(c, ChgNoEncontrado, "pack %s has no field %q (no @field and in no fields: list)", c.Pack, c.Target)
	}
	mismo := b != nil && e.aCampo[c.New] != "" && e.aCampo[c.New] == e.CampoCanon(c.Target) && e.CampoCanon(c.Target) != c.New
	if why := colision(e, "field", c.New); why != "" && !mismo {
		return p.err(c, ChgColision, "rename %s → %s: %s", c.Target, c.New, why)
	}
	if b != nil {
		src = ponerClave(src, b, "name", c.New)
		if mismo {
			src = quitarNombre(src, bloqueCampo(src, c.New), c.New, false)
		}
		src = anadirClave(src, bloqueCampo(src, c.New), "alias", c.Target)
		src = anadirClave(src, bloqueCampo(src, c.New), "deprecated", c.Target)
	} else {
		src = anexar(src, fmt.Sprintf("@%s %s\n%s: %s\n%s: %s\n%s: %s\n@@\n", tipoEn(src, "field"), c.New,
			claveEn(src, "name"), c.New, claveEn(src, "alias"), c.Target, claveEn(src, "deprecated"), c.Target))
	}
	src = cambiarEnListas(src, c.Target, c.New)
	cur[c.Pack] = marcar(src, c)
	p.Migrations = append(p.Migrations, Migracion{"field", c.Target, c.New})
	return ResApplied, append([]string{c.Pack}, propagarCampo(cur, c, c.New)...)
}

func (p *Plan) alias(cur map[string]string, e *Esquema, c Cambio) (string, []string) {
	src := cur[c.Pack]
	var b *lnd.Bloque
	if c.Kind == "type" {
		if b = bloqueTipo(src, c.Target); b == nil {
			return p.noEncontradoTipo(e, c)
		}
	} else if b = bloqueCampo(src, c.Target); b == nil {
		return p.err(c, ChgNoEncontrado, "pack %s has no @field %q", c.Pack, c.Target)
	}
	if why := colision(e, c.Kind, c.New); why != "" {
		return p.err(c, ChgColision, "alias %s for %s: %s", c.New, c.Target, why)
	}
	cur[c.Pack] = marcar(anadirClave(src, b, "alias", c.New), c)
	return ResApplied, []string{c.Pack}
}

func (p *Plan) retirarCambio(cur map[string]string, e *Esquema, c Cambio, ahora string) (string, []string) {
	src := cur[c.Pack]
	if c.Kind == "type" {
		t := strings.ToLower(c.Target)
		b := bloqueTipo(src, t)
		if b == nil && (e.Obsoletos[t] != "" || !e.Conocido(e.TipoCanon(t))) {
			return p.noEncontradoTipo(e, c)
		}
		if c.ReplacedBy != "" {
			r := e.TipoCanon(c.ReplacedBy)
			if !e.Conocido(r) || r == e.TipoCanon(t) {
				return p.err(c, ChgNoEncontrado, "replaced_by %q is not another known type", c.ReplacedBy)
			}
			p.Migrations = append(p.Migrations, Migracion{"type", t, r})
		}
		var nombres, campos []string
		if b != nil {
			nombres = nombresDe(b, true)
			if c.ReplacedBy != "" {
				campos = listaCampos(b) // QA b18: redirected uses keep validating against them
			}
			src = quitarBloque(src, b)
		}
		base, ok := p.lineaBase(c, append([]string{t}, nombres...))
		if !ok {
			return ResError, nil
		}
		src = anexar(src, tumba(src, t, "", c.ReplacedBy, ahora, c.Reason, nombres, base, campos))
		cur[c.Pack] = marcar(src, c)
		return ResApplied, []string{c.Pack}
	}
	b := bloqueCampo(src, c.Target)
	if b == nil && !listado(src, c.Target) {
		return p.err(c, ChgNoEncontrado, "pack %s has no field %q", c.Pack, c.Target)
	}
	if c.ReplacedBy != "" {
		r := e.CampoCanon(c.ReplacedBy)
		if (e.Campos[r] == nil && !e.campoListado(r)) || r == c.Target {
			return p.err(c, ChgNoEncontrado, "replaced_by %q is not another known field", c.ReplacedBy)
		}
		src = cambiarEnListas(src, c.Target, r)
		p.Migrations = append(p.Migrations, Migracion{"field", c.Target, r})
	} else {
		src = cambiarEnListas(src, c.Target, "")
	}
	var nombres []string
	if b := bloqueCampo(src, c.Target); b != nil {
		nombres = nombresDe(b, false)
		src = quitarBloque(src, b)
	}
	base, ok := p.lineaBase(c, append([]string{c.Target}, nombres...))
	if !ok {
		return ResError, nil
	}
	src = anexar(src, tumba(src, c.Target, "field", c.ReplacedBy, ahora, c.Reason, nombres, base, nil))
	cur[c.Pack] = marcar(src, c)
	nuevo := ""
	if c.ReplacedBy != "" {
		nuevo = e.CampoCanon(c.ReplacedBy)
	}
	return ResApplied, append([]string{c.Pack}, propagarCampo(cur, c, nuevo)...)
}

// propagarCampo (QA b07): a field renamed or retired in pack c.Pack also changes in the
// «fields:» lists of the other packs that use it without their own @field of that name (a
// moved type keeps using its old pack's shared fields). nuevo "" drops it from the lists.
func propagarCampo(cur map[string]string, c Cambio, nuevo string) []string {
	var out []string
	for _, id := range clavesOrdenadas(cur) {
		s := cur[id]
		if id == c.Pack || bloqueCampo(s, c.Target) != nil || !listado(s, c.Target) {
			continue
		}
		cur[id] = cambiarEnListas(s, c.Target, nuevo)
		out = append(out, id)
	}
	return out
}

func clavesOrdenadas(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// usadoPorTipo: some @type block of src lists field n.
func usadoPorTipo(src, n string) bool {
	d := parsear(src)
	for i := range d.Bloques {
		if b := &d.Bloques[i]; b.Canon == "type" && slices.Contains(listaCampos(b), n) {
			return true
		}
	}
	return false
}

// lineaBase: for a retire without replaced_by, the anchor hashes of today's uses of its names
// (nil without an index). They go into the tombstone as «baseline:», so «schema check --strict»
// tells old uses from new ones by content, not by index dates (decision q-fecha-strict, QA b03).
// A name still in use needs --force (decision q-retire-en-uso). ok=false: error recorded.
func (p *Plan) lineaBase(c Cambio, nombres []string) ([]string, bool) {
	if c.ReplacedBy != "" || p.op.Usos == nil {
		return nil, true
	}
	hs := p.op.Usos(c.Kind, nombres)
	if len(hs) > 0 && !p.op.Force {
		p.err(c, ChgEnUso, "retire %s %s without replaced_by: %d indexed blocks still use it; give replaced_by, migrate them first, or pass --force (they stay readable with LND-CHG-102)", c.Kind, c.Target, len(hs))
		return nil, false
	}
	if hs == nil {
		hs = []string{}
	}
	return hs, true
}

// migrarLineaBase (QA b23): in every tombstone of src, a «baseline:» entry without path whose
// hash rutas finds in exactly one file becomes PATH#HASH; an entry found in several files, or
// in none, stays as it is (never guessed). Only baseline lines change.
func migrarLineaBase(src, pack string, rutas func(string, []string, string) []string) (string, []MigracionBase) {
	var out []MigracionBase
	for i := 0; ; i++ {
		d := parsear(src)
		var b *lnd.Bloque
		n := 0
		for j := range d.Bloques {
			if d.Bloques[j].Canon == "retire" {
				if n == i {
					b = &d.Bloques[j]
					break
				}
				n++
			}
		}
		if b == nil {
			return src, out
		}
		var entradas []string
		legado := false
		for _, v := range todos(b, "baseline") {
			for _, h := range strings.Split(v, ",") {
				if h = strings.TrimSpace(h); h != "" && h != "-" {
					entradas = append(entradas, h)
					legado = legado || !strings.Contains(h, "#")
				}
			}
		}
		if !legado {
			continue
		}
		kind := "type"
		if k := strings.ToLower(valor(b, "kind")); k == "field" || k == "campo" {
			kind = "field"
		}
		nombre := nombreBloque(b)
		nombres := append([]string{nombre}, append(vals(b, "alias"), todos(b, "deprecated")...)...)
		if kind == "type" {
			nombre = strings.ToLower(nombre)
		}
		cambio := false
		for k, h := range entradas {
			if strings.Contains(h, "#") {
				continue
			}
			fs := rutas(kind, nombres, h)
			if fs == nil {
				fs = []string{}
			}
			m := MigracionBase{pack, kind, nombre, h, fs, len(fs) == 1}
			if m.Migrated {
				entradas[k], cambio = EntradaBase{Ruta: fs[0], Hash: h}.String(), true
			}
			out = append(out, m)
		}
		if !cambio {
			continue
		}
		lines := strings.Split(src, "\n")
		fin := cierre(lines, b)
		var nuevas []string
		for k := 0; k < len(entradas); k += 3 {
			nuevas = append(nuevas, claveEn(src, "baseline")+": "+strings.Join(entradas[k:min(k+3, len(entradas))], ", "))
		}
		var res []string
		puesto := false
		for k, l := range lines {
			if k >= b.Linea && k < fin {
				if mm := reClaveLinea.FindStringSubmatch(l); mm != nil && canonClave(mm[1]) == "baseline" {
					if !puesto {
						res, puesto = append(res, nuevas...), true
					}
					continue
				}
			}
			res = append(res, l)
		}
		src = strings.Join(res, "\n")
	}
}

// nombresDe: aliases and deprecated names of a type or field block, deduplicated, in order.
func nombresDe(b *lnd.Bloque, tipo bool) []string {
	var out []string
	for _, a := range append(vals(b, "alias"), todos(b, "deprecated")...) {
		if tipo {
			a = strings.ToLower(a)
		}
		if a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// tumba: the «@retire» tombstone; it carries the retired block's other names as «alias:» so
// they keep redirecting (or warn as retired) after the block is gone.
func tumba(src, nombre, kind, por, fecha, motivo string, nombres, base, campos []string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "@%s %s\n%s: %s\n", tipoEn(src, "retire"), nombre, claveEn(src, "name"), nombre)
	for _, a := range nombres {
		fmt.Fprintf(&sb, "%s: %s\n", claveEn(src, "alias"), a)
	}
	for _, kv := range [][2]string{{"kind", kind}, {"replaced_by", por}, {"date", fecha}, {"reason", motivo}} {
		if kv[1] != "" {
			fmt.Fprintf(&sb, "%s: %s\n", claveEn(src, kv[0]), kv[1])
		}
	}
	if len(campos) > 0 {
		fmt.Fprintf(&sb, "%s: %s\n", claveEn(src, "fields"), strings.Join(campos, ", "))
	}
	switch {
	case base == nil:
	case len(base) == 0:
		fmt.Fprintf(&sb, "%s: -\n", claveEn(src, "baseline"))
	default:
		for i := 0; i < len(base); i += 3 {
			fmt.Fprintf(&sb, "%s: %s\n", claveEn(src, "baseline"), strings.Join(base[i:min(i+3, len(base))], ", "))
		}
	}
	sb.WriteString("@@\n")
	return sb.String()
}

func (p *Plan) mover(cur map[string]string, c Cambio, movidos map[string][]string) (string, []string) {
	src := cur[c.Pack]
	t := strings.ToLower(c.Target)
	b := bloqueTipo(src, t)
	if b == nil {
		return p.err(c, ChgNoEncontrado, "pack %s defines no type %q", c.Pack, c.Target)
	}
	if c.New == "" || c.New == c.Pack {
		if c.New == c.Pack && c.Family == "" {
			return p.err(c, ChgCiclo, "type %s is already owned by pack %s", t, c.Pack)
		}
		cur[c.Pack] = marcar(ponerClave(src, b, "family", c.Family), c)
		return ResApplied, []string{c.Pack}
	}
	dst, ok := cur[c.New]
	if !ok {
		return p.err(c, ChgNoEncontrado, "target pack %q is not installed", c.New)
	}
	if bloqueTipo(dst, t) != nil {
		return p.err(c, ChgColision, "pack %s already defines type %s", c.New, t)
	}
	if slices.Contains(movidos[t], c.New) {
		return p.err(c, ChgCiclo, "type %s already left pack %s in this batch: moving it back is a cycle", t, c.New)
	}
	// family (decision q-move-familia): an explicit «family:» wins; a family equal to the
	// source pack id was that pack's namespace and follows the type; any other family is kept
	fam := b.Get("family")
	if fam == "" {
		fam = b.Get("familia")
	}
	switch {
	case c.Family != "":
		src = ponerClave(src, b, "family", c.Family)
	case strings.EqualFold(fam, c.Pack):
		src = ponerClave(src, b, "family", c.New)
	}
	b = bloqueTipo(src, t)
	campos := listaCampos(b)
	texto := strings.Join(strings.Split(src, "\n")[b.Linea-1:b.LineaFin], "\n") + "\n"
	src = quitarBloque(src, b)
	// the type's own @field blocks go with it (QA b07): moved when no other type of the source
	// pack lists them; kept (shared) otherwise, and the target's own definition wins
	for _, f := range campos {
		fb := bloqueCampo(src, f)
		switch {
		case fb == nil:
		case bloqueCampo(dst, f) != nil:
			p.aviso(c, ChgFamilia, "field %s: pack %s keeps its own @field; type %s now uses it", f, c.New, t)
		case usadoPorTipo(src, f):
			p.aviso(c, ChgFamilia, "field %s is shared with other types of pack %s and stays there; type %s keeps using it (renames and retires of it reach pack %s)", f, c.Pack, t, c.New)
		default:
			texto += "\n" + strings.Join(strings.Split(src, "\n")[fb.Linea-1:fb.LineaFin], "\n") + "\n"
			src = quitarBloque(src, fb)
		}
	}
	cur[c.Pack] = marcar(src, c)
	cur[c.New] = marcar(anexar(dst, texto), c)
	movidos[t] = append(movidos[t], c.Pack)
	return ResApplied, []string{c.Pack, c.New}
}

// ---- text edits on a pack source (line based; keys keep the spelling already written) ----

func parsear(src string) *lnd.Doc { return lnd.ParseCon(src, lnd.Opciones{Borrador14: true}) }

func nombreBloque(b *lnd.Bloque) string {
	if n := b.Get("name"); n != "" {
		return n
	}
	return b.ID
}

func bloqueTipo(src, n string) *lnd.Bloque {
	d := parsear(src)
	for i := range d.Bloques {
		if b := &d.Bloques[i]; b.Canon == "type" && strings.EqualFold(nombreBloque(b), n) {
			return b
		}
	}
	return nil
}

func bloqueCampo(src, n string) *lnd.Bloque {
	d := parsear(src)
	for i := range d.Bloques {
		if b := &d.Bloques[i]; b.Canon == "field" && nombreBloque(b) == n {
			return b
		}
	}
	return nil
}

func bloquePack(src string) *lnd.Bloque {
	d := parsear(src)
	for i := range d.Bloques {
		if d.Bloques[i].Canon == "pack" {
			return &d.Bloques[i]
		}
	}
	return nil
}

// aplicados: «applied: ID HASH8 · reason» lines of the pack → id → content hash ("" for a line
// written before the hash existed).
func aplicados(src string) map[string]string {
	out := map[string]string{}
	b := bloquePack(src)
	if b == nil {
		return out
	}
	for _, v := range todos(b, "applied") {
		v, _, _ = strings.Cut(v, " · ")
		f := strings.Fields(v)
		switch {
		case len(f) == 0:
		case len(f) >= 2 && reHuella.MatchString(f[1]):
			out[f[0]] = f[1]
		default:
			for _, x := range strings.Split(v, ",") {
				if x = strings.TrimSpace(x); x != "" {
					out[x] = ""
				}
			}
		}
	}
	return out
}

var reHuella = regexp.MustCompile(`^[0-9a-f]{8}$`)

// listado: n appears in some fields: list of the pack.
func listado(src, n string) bool {
	d := parsear(src)
	for i := range d.Bloques {
		if slices.Contains(listaCampos(&d.Bloques[i]), n) {
			return true
		}
	}
	return false
}

// espanol: the pack is written in Spanish (an edit keeps the file's language).
func espanol(src string) bool {
	d := parsear(src)
	for i := range d.Bloques {
		if lnd.EsAliasES(d.Bloques[i].TipoCrudo) {
			return true
		}
	}
	return false
}

func claveEn(src, canon string) string {
	if espanol(src) {
		if es, ok := clavesCambioEN[canon]; ok {
			return es
		}
		return lnd.CampoES(canon)
	}
	return canon
}

func tipoEn(src, canon string) string {
	if espanol(src) {
		return lnd.TipoES(canon)
	}
	return canon
}

var reClaveLinea = regexp.MustCompile(`^([a-z_][\p{L}\p{N}_-]*|\p{Han}+)[:：][ \t]?(.*)$`)

// cierre: index (0-based) of the line where new keys go: the «@@» line, or after the block.
func cierre(lines []string, b *lnd.Bloque) int {
	if b.LineaFin-1 < len(lines) && strings.TrimSpace(lines[b.LineaFin-1]) == "@@" {
		return b.LineaFin - 1
	}
	return b.LineaFin
}

// ponerClave sets the first «canon:» line of b to v (or adds it before «@@»).
func ponerClave(src string, b *lnd.Bloque, canon, v string) string {
	lines := strings.Split(src, "\n")
	for i := b.Linea; i < cierre(lines, b); i++ {
		if m := reClaveLinea.FindStringSubmatch(lines[i]); m != nil && canonClave(m[1]) == canon {
			lines[i] = m[1] + ": " + v
			return strings.Join(lines, "\n")
		}
	}
	return anadirClave(src, b, canon, v)
}

// anadirClave adds «canon: v» before «@@», in the file's language; an identical line already
// in the block is not repeated.
func anadirClave(src string, b *lnd.Bloque, canon, v string) string {
	for _, x := range todos(b, canon) {
		if x == v {
			return src
		}
	}
	lines := strings.Split(src, "\n")
	k := cierre(lines, b)
	nueva := claveEn(src, canon) + ": " + v
	lines = append(lines[:k], append([]string{nueva}, lines[k:]...)...)
	return strings.Join(lines, "\n")
}

// quitarNombre drops n from the «alias:» and «deprecated:» lines of block b (n became its name
// again); a line left empty goes.
func quitarNombre(src string, b *lnd.Bloque, n string, tipo bool) string {
	if b == nil {
		return src
	}
	igual := func(x string) bool { return x == n || tipo && strings.EqualFold(x, n) }
	lines := strings.Split(src, "\n")
	fin := cierre(lines, b)
	var out []string
	for i, l := range lines {
		if i >= b.Linea && i < fin {
			if m := reClaveLinea.FindStringSubmatch(l); m != nil && (canonClave(m[1]) == "alias" || canonClave(m[1]) == "deprecated") {
				v := m[2]
				var resto []string
				for _, x := range strings.Split(v, ",") {
					if x = strings.TrimSpace(x); x != "" && !igual(x) {
						resto = append(resto, x)
					}
				}
				if len(resto) == 0 {
					continue
				}
				l = m[1] + ": " + strings.Join(resto, ", ")
			}
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func quitarBloque(src string, b *lnd.Bloque) string {
	lines := strings.Split(src, "\n")
	ini, fin := b.Linea-1, b.LineaFin
	if fin < len(lines) && strings.TrimSpace(lines[fin]) == "" {
		fin++
	}
	return strings.Join(append(lines[:ini:ini], lines[fin:]...), "\n")
}

func anexar(src, bloque string) string {
	src = strings.TrimRight(src, "\n") + "\n"
	return src + "\n" + bloque
}

// cambiarEnListas replaces the key viejo by nuevo in every fields: list, one-line or «fields::»
// multiline ("" removes it; a key already in the list is not duplicated).
func cambiarEnListas(src, viejo, nuevo string) string {
	lines := strings.Split(src, "\n")
	borrar := map[int]bool{}
	d := parsear(src)
	for _, b := range d.Bloques {
		if b.Canon != "type" && b.Canon != "pack" {
			continue
		}
		var lista []string // every key of the list, to avoid duplicates across lines
		for _, v := range b.GetAll("fields") {
			lista = append(lista, reSepCampos.Split(v, -1)...)
		}
		yaNuevo := false
		for _, x := range lista {
			if strings.TrimSpace(x) == nuevo && nuevo != "" {
				yaNuevo = true
			}
		}
		cambiar := func(txt string) (string, bool) {
			var out []string
			hay := false
			for _, x := range strings.Split(txt, ",") {
				x = strings.TrimSpace(x)
				if x == viejo {
					hay, x = true, nuevo
					if yaNuevo {
						x = ""
					}
					yaNuevo = yaNuevo || nuevo != ""
				}
				if x != "" && !slices.Contains(out, x) {
					out = append(out, x)
				}
			}
			return strings.Join(out, ", "), hay
		}
		for i := b.Linea; i < b.LineaFin && i < len(lines); i++ {
			if m := reMLLinea.FindStringSubmatch(lines[i]); m != nil && lnd.CampoCanon(m[1]) == "fields" {
				for j := i + 1; j < b.LineaFin && j < len(lines) && strings.TrimSpace(lines[j]) != "::"; j++ {
					if v, hay := cambiar(lines[j]); hay {
						if v == "" {
							borrar[j] = true
						} else {
							lines[j] = v
						}
					}
				}
				continue
			}
			m := reClaveLinea.FindStringSubmatch(lines[i])
			if m == nil || lnd.CampoCanon(m[1]) != "fields" {
				continue
			}
			if v, hay := cambiar(m[2]); hay {
				lines[i] = m[1] + ": " + v
			}
		}
	}
	var out []string
	for i, l := range lines {
		if !borrar[i] {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

var reMLLinea = regexp.MustCompile(`^([a-z_][\p{L}\p{N}_-]*|\p{Han}+)(?:::|：：)\s*$`)

// marcar records «applied: ID HASH8 · reason» in the pack's @pack block (QA b05, b16).
func marcar(src string, c Cambio) string {
	b := bloquePack(src)
	if b == nil {
		return src
	}
	v := c.ID + " " + HuellaCambio(c)
	if r := strings.Join(strings.Fields(c.Reason), " "); r != "" {
		v += " · " + r
	}
	return anadirClave(src, b, "applied", v)
}

// rehash updates the pack's own «hash:» line (only if it has one: a pack without it does not
// load, and apply must not make it load).
func rehash(src string) string {
	b := bloquePack(src)
	if b == nil || b.Get("hash") == "" {
		return src
	}
	return ponerClave(src, b, "hash", lnd.HashPack(src))
}
