package indice

// Schema changes on a workspace (docs/schema_change.lnd): apply approved @schema-change blocks
// to the installed packs and pack.lock, and the impact report of a batch (blocks, files,
// packs, views and citations a change touches). Neither ever writes a user .lnd file.

import (
	"encoding/json"
	"fmt"
	"os"
	"paquidermus/internal/atomicfs"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"paquidermus/esquema"
	"paquidermus/internal/lnd"
)

// BlockRef: an indexed block a change touches.
type BlockRef struct {
	File string `json:"file"`
	Line int    `json:"line"`
	ID   string `json:"id,omitempty"`
	Type string `json:"type"`           // as written
	Name string `json:"name,omitempty"` // the type or key as written that matches the target
}

// MigrationUse: a place «fmt --canonical» would rewrite after the batch is applied.
type MigrationUse struct {
	BlockRef
	Kind string `json:"kind"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

// ApplyReport is what «schema apply» did or (dry run) would do.
type ApplyReport struct {
	*esquema.Plan
	DryRun     bool           `json:"dry_run"`
	Written    []string       `json:"written"` // workspace-relative pack files and pack.lock
	Lock       []string       `json:"lock"`    // pack.lock lines of the changed packs
	FmtMigrate []MigrationUse `json:"fmt_migrate"`
	Hint       string         `json:"hint,omitempty"`
}

// ApplyOptions: Dry computes everything and writes nothing; Now goes into retire tombstones;
// Force retires a name without replaced_by although blocks still use it.
type ApplyOptions struct {
	Dry   bool
	Now   time.Time
	Force bool
}

// ApplyChanges applies the approved changes in src to the packs of the workspace at raiz.
func ApplyChanges(raiz, src string, o ApplyOptions) (*ApplyReport, error) {
	dry, ahora := o.Dry, o.Now
	ps, err := leerPacks(raiz)
	if err != nil {
		return nil, err
	}
	packs := map[string]string{}
	arch := map[string]packLeido{}
	for _, p := range ps {
		packs[p.ID], arch[p.ID] = p.src, p
	}
	base := capasBase(raiz)
	lote := esquema.LeerCambios(src)
	// a pack whose own hash or lock already failed holds edits nobody reviewed: apply must not
	// re-lock them; «schema lock» after a review comes first
	for _, c := range lote.Cambios {
		if !lote.Vigente(c) {
			continue
		}
		for _, id := range []string{c.Pack, c.New} {
			if p, ok := arch[id]; ok && (!p.Carga || p.Lock == LockDistinto) && (id == c.Pack || c.Op == esquema.OpMove) {
				lote.Diags = append(lote.Diags, esquema.DiagCambio{ID: c.ID, Line: c.Line, Level: "error", Code: esquema.ChgLock,
					Message: fmt.Sprintf("pack %s does not verify (own hash or pack.lock mismatch, LND-PACK-002): review it and run `paquidermus schema lock` first", id)})
			}
		}
	}
	op := esquema.Opciones{Ahora: ahora.UTC().Format(time.RFC3339), Force: o.Force}
	var usos []filaBloque
	if w, err := Abrir(raiz); err == nil {
		w.Refresh()
		usos, _ = w.bloques(ReadOpts{IncludeHidden: true})
		w.Cerrar()
		op.Usos = func(kind string, nombres []string) []string { return usosDe(usos, kind, nombres) }
		op.Rutas = func(kind string, nombres []string, h string) []string { return rutasDe(usos, kind, nombres, h) }
		op.Migrables = map[string]bool{}
		for id, p := range arch {
			op.Migrables[id] = p.Carga && p.Lock != LockDistinto
		}
	}
	plan := esquema.AplicarCon(packs, base, lote, op)
	rep := &ApplyReport{Plan: plan, DryRun: dry, Written: []string{}, Lock: []string{}, FmtMigrate: []MigrationUse{}}
	if plan.Errores() {
		return rep, nil
	}
	// a change can reach other packs (field rename/retire in a moved type's list): the same
	// rule holds for every pack apply would rewrite and re-lock
	for _, id := range plan.Changed {
		if p, ok := arch[id]; ok && (!p.Carga || p.Lock == LockDistinto) {
			plan.Diags = append(plan.Diags, esquema.DiagCambio{Level: "error", Code: esquema.ChgLock,
				Message: fmt.Sprintf("apply would rewrite pack %s, which does not verify (own hash or pack.lock mismatch, LND-PACK-002): review it and run `paquidermus schema lock` first", id)})
		}
	}
	if plan.Errores() {
		plan.Changed, plan.Packs = []string{}, map[string]string{}
		return rep, nil
	}
	for _, id := range plan.Changed {
		p := arch[id]
		p.Sha256 = lnd.HashPack(plan.Packs[id])
		rep.Lock = append(rep.Lock, fmt.Sprintf("%s  sha256:%s", clavePack(p.EstadoPack), p.Sha256))
		arch[id] = p
	}
	if w, err := Abrir(raiz); err == nil {
		rep.FmtMigrate = w.usosMigracion(plan.Migrations)
		w.Cerrar()
	}
	if len(plan.Changed) == 0 || dry {
		return rep, nil
	}
	dir := filepath.Join(raiz, Dir, PacksDir)
	for _, id := range plan.Changed {
		if err := atomicfs.WriteFile(filepath.Join(dir, arch[id].Archivo), []byte(plan.Packs[id]), 0o644); err != nil {
			return rep, err
		}
		rep.Written = append(rep.Written, filepath.ToSlash(filepath.Join(Dir, PacksDir, arch[id].Archivo)))
	}
	if err := actualizarLock(dir, plan.Changed, arch); err != nil {
		return rep, err
	}
	rep.Written = append(rep.Written, filepath.ToSlash(filepath.Join(Dir, PacksDir, LockPack)))
	rep.Hint = "the index re-derives on its next open (schema hash changed; no re-parse). User .lnd files are untouched: `paquidermus fmt --canonical --check FILE` lists what a migration would rewrite"
	return rep, nil
}

// capasBase: the schema layers under the packs (embedded registry, user layer).
func capasBase(raiz string) []string {
	base := []string{esquema.Defecto}
	if b, err := os.ReadFile(filepath.Join(raiz, Dir, "esquema.lnd")); err == nil {
		base = append(base, string(b))
	}
	return base
}

// esquemaTras: the schema after the changes before position i of the batch, applied in file
// order as apply does, each taken as approved unless rejected (QA b19). nil when there are none
// or they do not apply cleanly (the caller keeps the previous schema).
func esquemaTras(fuentes map[string]string, base []string, l *esquema.Lote, i int) *esquema.Esquema {
	var prev []esquema.Cambio
	for _, c := range l.Cambios[:i] {
		if c.Status != esquema.StatusRejected {
			c.Status = esquema.StatusApproved
			prev = append(prev, c)
		}
	}
	if len(prev) == 0 {
		return nil
	}
	plan := esquema.Aplicar(fuentes, base, &esquema.Lote{Cambios: prev, Superseded: l.Superseded}, "")
	if plan.Errores() {
		return nil
	}
	capas := append([]string{}, base...)
	ids := make([]string, 0, len(fuentes))
	for id := range fuentes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if s, ok := plan.Packs[id]; ok {
			capas = append(capas, s)
		} else {
			capas = append(capas, fuentes[id])
		}
	}
	return esquema.Cargar(capas...)
}

// actualizarLock rewrites the pack.lock lines of the changed packs only; other lines stay.
func actualizarLock(dir string, ids []string, arch map[string]packLeido) error {
	ruta := filepath.Join(dir, LockPack)
	lock := map[string]string{}
	if b, err := os.ReadFile(ruta); err == nil {
		lock = LeerLock(string(b))
	}
	for _, id := range ids {
		lock[clavePack(arch[id].EstadoPack)] = arch[id].Sha256
	}
	var ls []string
	for k, h := range lock {
		ls = append(ls, fmt.Sprintf("%s  sha256:%s", k, h))
	}
	sort.Strings(ls)
	return atomicfs.WriteFile(ruta, []byte("# pack.lock · paquidermus schema lock · lnd-1.4 §6.3\n"+strings.Join(ls, "\n")+"\n"), 0o644)
}

type filaBloque struct {
	BlockRef
	ord   int
	props []lnd.Prop
	ancla string // 12-hex anchor hash (hashDeAncla)
}

// usosDe: sorted distinct anchor hashes of the blocks that use one of nombres as their type
// (kind "type") or as a key (kind "field").
func usosDe(fs []filaBloque, kind string, nombres []string) []string {
	var out []string
	for _, f := range fs {
		usa := false
		if kind == "type" {
			usa = slices.ContainsFunc(nombres, func(n string) bool { return strings.EqualFold(n, f.Type) })
		} else {
			usa = slices.ContainsFunc(f.props, func(p lnd.Prop) bool { return slices.Contains(nombres, p.K) })
		}
		// QA b21 (owner decision): path and anchor hash, so a copy of an old block in another
		// file is a new use
		if x := (esquema.EntradaBase{Ruta: f.File, Hash: f.ancla}).String(); usa && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

// rutasDe: sorted distinct files of the blocks that use one of nombres (as usosDe) and have
// anchor hash h.
func rutasDe(fs []filaBloque, kind string, nombres []string, h string) []string {
	var out []string
	for _, f := range fs {
		if f.ancla != h || slices.Contains(out, f.File) {
			continue
		}
		if len(usosDe([]filaBloque{f}, kind, nombres)) > 0 {
			out = append(out, f.File)
		}
	}
	sort.Strings(out)
	return out
}

func (w *Workspace) bloques(o ReadOpts) ([]filaBloque, error) {
	rows, err := w.DB.Query("SELECT ruta, linea, coalesce(id,''), coalesce(tipo_crudo,''), ord, coalesce(props,''), coalesce(hash,''), coalesce(ancla,'') FROM bloque WHERE tipo_crudo <> 'md'" + andVis(o.IncludeHidden, "bloque") + " ORDER BY ruta, linea")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []filaBloque
	for rows.Next() {
		var f filaBloque
		var props, h, an string
		if err := rows.Scan(&f.File, &f.Line, &f.ID, &f.Type, &f.ord, &props, &h, &an); err != nil {
			return nil, err
		}
		f.ancla, _ = hashDeAncla(an, h)
		json.Unmarshal([]byte(props), &f.props)
		out = append(out, f)
	}
	return out, rows.Err()
}

// usosMigracion: blocks that write a name a migration replaces.
func (w *Workspace) usosMigracion(ms []esquema.Migracion) []MigrationUse {
	out := []MigrationUse{}
	if len(ms) == 0 {
		return out
	}
	fs, err := w.bloques(ReadOpts{IncludeHidden: true})
	if err != nil {
		return out
	}
	for _, f := range fs {
		for _, m := range ms {
			if m.Kind == "type" && strings.EqualFold(f.Type, m.Old) {
				out = append(out, MigrationUse{f.BlockRef, m.Kind, m.Old, m.New})
			}
			if m.Kind == "field" {
				for _, p := range f.props {
					if p.K == m.Old {
						out = append(out, MigrationUse{f.BlockRef, m.Kind, m.Old, m.New})
						break
					}
				}
			}
		}
	}
	return out
}

// CitationRef: a citation written in an indexed file that points at an affected block.
type CitationRef struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Anchor string `json:"anchor"`
	Status string `json:"status"` // resolution now: ok | stale | missing | invalid
	// StaleOnMigrate: «fmt --canonical» would rewrite the cited block (its type or a key), so
	// the anchor goes stale after the migration. Apply alone never makes it stale.
	StaleOnMigrate bool `json:"stale_on_migrate"`
}

// ViewRef: a file with suggested_views that holds affected blocks.
type ViewRef struct {
	File  string   `json:"file"`
	Views []string `json:"views"`
}

// Impact of one change.
type Impact struct {
	esquema.Cambio
	Blocks    []BlockRef    `json:"blocks"`
	Files     []string      `json:"files"`
	Packs     []string      `json:"packs"`
	Views     []ViewRef     `json:"views"`
	Citations []CitationRef `json:"citations"`
	// Effect: what a reader sees after apply, before any migration.
	Effect string `json:"effect"`
	// InheritedKeys: retire with replaced_by of a type: keys the affected blocks use that the
	// retired type declared and the replacement does not (they keep validating; QA b18).
	InheritedKeys []string `json:"inherited_keys"`
}

// ImpactReport of a batch.
type ImpactReport struct {
	Changes     []Impact             `json:"changes"`
	Diagnostics []esquema.DiagCambio `json:"diagnostics"`
	// Problems: the changes grouped by «problem:» (Self-Improvement fields).
	Problems []esquema.GrupoProblema `json:"problems,omitempty"`
}

// Impact reports, for every change in src that is not rejected, the blocks, files, packs,
// views and citations it touches. Read-only.
func (w *Workspace) Impact(src string) (*ImpactReport, error) {
	return w.ImpactOpts(src, ReadOpts{})
}

// ImpactOpts is Impact with shared read options. Hidden user blocks are omitted
// from the usage lists unless IncludeHidden is set.
func (w *Workspace) ImpactOpts(src string, o ReadOpts) (*ImpactReport, error) {
	lote := esquema.LeerCambios(src)
	rep := &ImpactReport{Changes: []Impact{}, Diagnostics: lote.Diags, Problems: esquema.Problemas(lote.Cambios)}
	fs, err := w.bloques(o)
	if err != nil {
		return nil, err
	}
	ps, err := leerPacks(w.Raiz)
	if err != nil {
		return nil, err
	}
	fuentes := map[string]string{}
	for _, p := range ps {
		fuentes[p.ID] = p.src
	}
	rep.Diagnostics = append(rep.Diagnostics, esquema.RevisarAplicados(lote, fuentes)...)
	cits := w.citasIndexadas()
	vistas := map[string][]string{}
	base := capasBase(w.Raiz)
	for i, c := range lote.Cambios {
		if c.Status == esquema.StatusRejected {
			continue
		}
		e := w.Esq
		if x := esquemaTras(fuentes, base, lote, i); x != nil {
			e = x
		}
		im := Impact{Cambio: c, Blocks: []BlockRef{}, Files: []string{}, Packs: []string{}, Views: []ViewRef{}, Citations: []CitationRef{}, InheritedKeys: []string{}}
		reescribe := map[string]bool{} // file#ord of blocks fmt --canonical would rewrite
		tc, fc := e.TipoCanon(c.Target), e.CampoCanon(c.Target)
		// QA b18: keys the retired type declared that its replacement does not; redirected
		// blocks keep validating through the tombstone's «fields:», and the report says so
		viejos, nuevos := map[string]bool{}, map[string]bool{}
		if c.Op == esquema.OpRetire && c.Kind == "type" && c.ReplacedBy != "" {
			if t := e.Tipos[tc]; t != nil {
				for _, k := range t.Campos {
					viejos[e.CampoCanon(k)] = true
				}
			}
			if t := e.Tipos[e.TipoCanon(c.ReplacedBy)]; t != nil {
				for _, k := range t.Campos {
					nuevos[e.CampoCanon(k)] = true
				}
			}
		}
		for _, f := range fs {
			nombre := ""
			if c.Kind == "type" {
				if e.TipoCanon(f.Type) == tc || strings.EqualFold(f.Type, c.Target) {
					nombre = f.Type
				}
			} else {
				for _, p := range f.props {
					if p.K == c.Target || e.CampoCanon(p.K) == fc {
						nombre = p.K
						break
					}
				}
			}
			if nombre == "" {
				continue
			}
			for _, p := range f.props {
				if k := e.CampoCanon(p.K); viejos[k] && !nuevos[k] && !slices.Contains(im.InheritedKeys, k) {
					im.InheritedKeys = append(im.InheritedKeys, k)
				}
			}
			b := f.BlockRef
			b.Name = nombre
			im.Blocks = append(im.Blocks, b)
			if !slices.Contains(im.Files, f.File) {
				im.Files = append(im.Files, f.File)
			}
			if migra(c, nombre) {
				reescribe[fmt.Sprintf("%s:%d", f.File, f.Line)] = true
			}
		}
		for _, p := range ps {
			if packToca(p, w.Packs, c, tc) {
				im.Packs = append(im.Packs, p.ID)
			}
		}
		for _, f := range im.Files {
			v, ok := vistas[f]
			if !ok {
				v = w.vistasDe(f)
				vistas[f] = v
			}
			if len(v) > 0 {
				im.Views = append(im.Views, ViewRef{f, v})
			}
		}
		for _, ct := range cits {
			if ct.res.Block == nil {
				continue
			}
			for _, b := range im.Blocks {
				if b.File == ct.res.Block.Ruta && b.Line == ct.res.Block.Linea {
					st := reescribe[fmt.Sprintf("%s:%d", b.File, b.Line)]
					im.Citations = append(im.Citations, CitationRef{ct.file, ct.pos.Line, ct.pos.Column, ct.res.Anchor, ct.res.Status, st})
					break
				}
			}
		}
		im.Effect = efecto(c, len(im.Blocks))
		if len(im.InheritedKeys) > 0 {
			sort.Strings(im.InheritedKeys)
			im.Effect += fmt.Sprintf("; they use keys %s does not declare (%s): those keep validating through the tombstone's fields:", c.ReplacedBy, strings.Join(im.InheritedKeys, ", "))
		}
		rep.Changes = append(rep.Changes, im)
	}
	return rep, nil
}

// migra: after c, fmt --canonical rewrites a block that writes nombre (any name other than the
// new canonical one).
func migra(c esquema.Cambio, nombre string) bool {
	nuevo := ""
	switch {
	case c.Op == esquema.OpRename:
		nuevo = c.New
	case c.Op == esquema.OpRetire && c.ReplacedBy != "":
		nuevo = c.ReplacedBy
	default:
		return false
	}
	if c.Kind == "type" {
		return !strings.EqualFold(nombre, nuevo)
	}
	return nombre != nuevo
}

func efecto(c esquema.Cambio, n int) string {
	switch c.Op {
	case esquema.OpRename:
		return fmt.Sprintf("%d block(s) keep working: %s resolves to %s with warning LND-CHG-101", n, c.Target, c.New)
	case esquema.OpRetire:
		if c.ReplacedBy != "" {
			return fmt.Sprintf("%d block(s) keep working: %s redirects to %s with warning LND-CHG-101", n, c.Target, c.ReplacedBy)
		}
		if c.Kind == "type" {
			return fmt.Sprintf("%d block(s) parse as generic with warning LND-CHG-102 (error for new uses under `schema check --strict`)", n)
		}
		return fmt.Sprintf("%d block(s) carry an undeclared key with warning LND-CHG-102", n)
	case esquema.OpAddAlias:
		return fmt.Sprintf("no change for %d block(s); %s becomes another name of %s", n, c.New, c.Target)
	case esquema.OpMove:
		return fmt.Sprintf("%d block(s) change owner pack or family; validation follows the new owner's lock", n)
	case esquema.OpChangeRelation:
		return fmt.Sprintf("relations of %d block(s) re-derive with relation %s", n, c.New)
	}
	return ""
}

func packToca(p packLeido, estado []EstadoPack, c esquema.Cambio, tc string) bool {
	if c.Pack == p.ID || c.Op == esquema.OpMove && c.New == p.ID {
		return true
	}
	if c.Kind == "type" {
		for _, x := range estado {
			if x.ID == p.ID && slices.Contains(x.Tipos, tc) {
				return true
			}
		}
		return false
	}
	d := lnd.ParseCon(p.src, lnd.Opciones{Borrador14: true})
	for i := range d.Bloques {
		b := &d.Bloques[i]
		if b.Canon == "field" && b.Get("name") == c.Target {
			return true
		}
		for _, v := range b.GetAll("fields") {
			for _, x := range strings.Split(v, ",") {
				if strings.TrimSpace(x) == c.Target {
					return true
				}
			}
		}
	}
	return false
}

type citaIndexada struct {
	file string
	pos  CitationPos
	res  Resolution
}

func (w *Workspace) citasIndexadas() []citaIndexada {
	var out []citaIndexada
	fs, _ := w.IndexedLND(".")
	for _, f := range fs {
		b, err := w.LeerFuente(f)
		if err != nil {
			continue
		}
		for _, c := range findCitations(string(b)) {
			out = append(out, citaIndexada{f, c.pos, w.Resolve(c.texto, false)})
		}
	}
	return out
}

var reSepVista = regexp.MustCompile(`\s+·\s+`)
var reSegVista = regexp.MustCompile(`^\s*([^:：]+)[:：]\s*(.+?)\s*$`)

// vistasDe: the suggested_views of a file's header comment (canonical names).
func (w *Workspace) vistasDe(ruta string) []string {
	b, err := w.LeerFuente(ruta)
	if err != nil {
		return nil
	}
	var out []string
	for _, c := range lnd.Parse(string(b)).Comentarios {
		for _, seg := range reSepVista.Split(c, -1) {
			m := reSegVista.FindStringSubmatch(seg)
			if m == nil {
				continue
			}
			if k, _ := lnd.Lex.ClaveCabecera(strings.TrimSpace(m[1])); k != "suggested_views" {
				continue
			}
			for _, v := range strings.Split(m[2], ",") {
				if v = strings.TrimSpace(v); v != "" {
					cv, _ := lnd.Lex.Vista(v)
					out = append(out, cv)
				}
			}
		}
	}
	return out
}

// NewRetiredUse: a use of a retired name (LND-CHG-102) that did not exist when it was retired:
// its block's anchor hash is not in the tombstone's «baseline:». «schema check --strict» fails
// on these; older uses stay warnings.
type NewRetiredUse struct {
	SchemaDiag
	RetiredAt string `json:"retired_at"`
	Anchor    string `json:"anchor"` // the block's 12-hex anchor hash
}

// NewRetiredUses lists the LND-CHG-102 diagnostics on blocks that are not in the baseline
// «schema apply» recorded in the tombstone (decision q-fecha-strict, QA b03). The decision
// depends only on file content: rebuilding the index, «scan --fresh» or a fresh clone give the
// same answer. A use is old only when its exact «PATH#HASH» is in the baseline (QA b21, owner
// decision): an old block copied to another file, or a file moved or renamed, is a new use;
// an edited old use is new too. A bare HASH entry (5bb50cf) matches by content alone. A
// tombstone without baseline grandfathers every use.
func (w *Workspace) NewRetiredUses() ([]NewRetiredUse, error) {
	rows, err := w.DB.Query(`SELECT b.ruta, b.linea, coalesce(b.id,''), b.tipo, b.tipo_crudo, coalesce(b.hash,''), coalesce(b.ancla,''), d.codigo, d.campo, d.mensaje
		FROM diag d JOIN bloque b ON b.n = d.n WHERE d.codigo = ? ORDER BY b.ruta, b.linea`, esquema.DiagRetirado)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NewRetiredUse{}
	for rows.Next() {
		var d SchemaDiag
		var crudo, h, an string
		if err := rows.Scan(&d.File, &d.Line, &d.ID, &d.Type, &crudo, &h, &an, &d.Code, &d.Field, &d.Message); err != nil {
			return nil, err
		}
		// the name as written may be an alias of what was retired (rename, then retire)
		kind, nombre := "type", w.Esq.TipoCanon(crudo)
		if c := w.Esq.NombresRetirados[strings.ToLower(crudo)]; c != "" {
			nombre = c
		}
		if d.Field != "" {
			kind, nombre = "field", w.Esq.CampoCanon(d.Field)
			if c := w.Esq.CamposRetiradosNombre[d.Field]; c != "" {
				nombre = c
			}
		}
		ancla, _ := hashDeAncla(an, h)
		es, ok := w.Esq.LineaBase(kind, nombre)
		viejo := !ok
		for _, x := range es {
			if x.Hash == ancla && (x.Ruta == "" || x.Ruta == d.File) {
				viejo = true
				break
			}
		}
		if !viejo {
			out = append(out, NewRetiredUse{d, w.Esq.RetiradoEn[nombre], ancla})
		}
	}
	return out, rows.Err()
}

// LegacyBaseline: a path-less «baseline:» entry of a tombstone (LND-CHG-017, warning) and the
// files where blocks using the retired name have that anchor hash today (QA b23).
type LegacyBaseline struct {
	esquema.LegadoBase
	Files   []string `json:"files"`
	Status  string   `json:"status"` // migratable (one file) | ambiguous (several) | unused (none)
	Code    string   `json:"code"`
	Message string   `json:"message"`
}

// LegacyBaselines lists the path-less baseline entries. Such an entry matches by content in any
// file, so a copy of an old block elsewhere is not told apart: «schema apply» binds it to its
// file when there is exactly one; with several (an old block copied before the migration) it
// stays ambiguous and keeps warning.
func (w *Workspace) LegacyBaselines() ([]LegacyBaseline, error) {
	out := []LegacyBaseline{}
	leg := w.Esq.BaseLegado()
	if len(leg) == 0 {
		return out, nil
	}
	rows, err := w.DB.Query(`SELECT b.ruta, b.tipo_crudo, coalesce(b.hash,''), coalesce(b.ancla,''), d.campo
		FROM diag d JOIN bloque b ON b.n = d.n WHERE d.codigo = ? ORDER BY b.ruta`, esquema.DiagRetirado)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rutas := map[string][]string{} // kind:name|hash → files
	for rows.Next() {
		var ruta, crudo, h, an, campo string
		if err := rows.Scan(&ruta, &crudo, &h, &an, &campo); err != nil {
			return nil, err
		}
		kind, nombre := "type", w.Esq.TipoCanon(crudo)
		if c := w.Esq.NombresRetirados[strings.ToLower(crudo)]; c != "" {
			nombre = c
		}
		if campo != "" {
			kind, nombre = "field", w.Esq.CampoCanon(campo)
			if c := w.Esq.CamposRetiradosNombre[campo]; c != "" {
				nombre = c
			}
		}
		ancla, _ := hashDeAncla(an, h)
		k := kind + ":" + nombre + "|" + ancla
		if !slices.Contains(rutas[k], ruta) {
			rutas[k] = append(rutas[k], ruta)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, l := range leg {
		fs := rutas[l.Kind+":"+l.Name+"|"+l.Hash]
		if fs == nil {
			fs = []string{}
		}
		x := LegacyBaseline{LegadoBase: l, Files: fs, Code: esquema.ChgBaseLegado}
		switch len(fs) {
		case 1:
			x.Status = "migratable"
			x.Message = fmt.Sprintf("baseline entry %s of retired %s %s has no path (matches by content in any file); it is in %s only: `schema apply` rewrites it as %s#%s", l.Hash, l.Kind, l.Name, fs[0], fs[0], l.Hash)
		case 0:
			x.Status = "unused"
			x.Message = fmt.Sprintf("baseline entry %s of retired %s %s has no path and no indexed block has that hash; left as is", l.Hash, l.Kind, l.Name)
		default:
			x.Status = "ambiguous"
			x.Message = fmt.Sprintf("baseline entry %s of retired %s %s has no path and matches blocks in %d files (%s): ambiguous, all pass --strict until someone writes the right PATH#HASH or migrates the copies", l.Hash, l.Kind, l.Name, len(fs), strings.Join(fs, ", "))
		}
		out = append(out, x)
	}
	return out, nil
}
