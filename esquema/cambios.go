package esquema

// Schema changes as first-class blocks (docs/schema_change.lnd). The operation set is closed
// and borrows its taxonomy from KGCL (rename, add synonym, obsolete with replacement, move,
// change predicate); nothing of its syntax or data model is used. A «@schema-change» block is
// a proposal until a person sets «status: approved»; «paquidermus schema apply» then rewrites
// the pack definition (never a user .lnd), and «fmt --canonical» migrates files on request.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"paquidermus/internal/lnd"
)

// TipoCambio is the canonical block type. Its Spanish alias lives here and not in lexico.json
// because adding a type there changes tipos-es-en.json, whose copies outside this repo are
// pinned; fmt --canonical still rewrites the alias (see AliasTipoCambio).
const TipoCambio = "schema-change"

// AliasTipoCambio: written type → canonical, for @schema-change.
var AliasTipoCambio = map[string]string{"cambio-esquema": TipoCambio}

// EsCambio reports whether b is a @schema-change block (or its Spanish alias).
func EsCambio(b *lnd.Bloque) bool {
	return b.Canon == TipoCambio || AliasTipoCambio[strings.ToLower(b.Canon)] != ""
}

// Operations (closed set) and states.
const (
	OpRename         = "rename"
	OpAddAlias       = "add-alias"
	OpRetire         = "retire"
	OpMove           = "move"
	OpChangeRelation = "change-relation"

	StatusProposed = "proposed"
	StatusApproved = "approved"
	StatusRejected = "rejected"
)

// ClavesCambioES: Spanish keys of the schema-change keys. They are not in lexico.json, where an
// alias is global: «motivo:» in a @decision or an older @retira must keep its meaning and
// spelling. They are read here (in @schema-change, @retire, @type, @field and @pack blocks of a
// pack or change file) and fmt --canonical rewrites them only inside @schema-change.
var ClavesCambioES = map[string]string{"operacion": "op", "clase": "kind", "nuevo": "new", "reemplazado_por": "replaced_by",
	"motivo": "reason", "obsoleto": "deprecated", "aplicado": "applied",
	"problema": "problem", "justificacion": "rationale", "justificación": "rationale", "impacto_previsto": "predicted_impact", "impacto_observado": "observed_impact"}

var clavesCambioEN = func() map[string]string {
	m := map[string]string{}
	for es, en := range ClavesCambioES {
		m[en] = es
	}
	return m
}()

// canonClave: canonical key, with the schema-change Spanish keys.
func canonClave(k string) string {
	if c, ok := ClavesCambioES[k]; ok {
		return c
	}
	return lnd.CampoCanon(k)
}

// todos: every value of a canonical key in b, schema-change Spanish keys included.
func todos(b *lnd.Bloque, canon string) []string {
	var out []string
	for _, p := range b.Props {
		if canonClave(p.K) == canon {
			out = append(out, strings.TrimSpace(p.V))
		}
	}
	return out
}

// valor: the first value of a canonical key ("" if none).
func valor(b *lnd.Bloque, canon string) string {
	if v := todos(b, canon); len(v) > 0 {
		return v[0]
	}
	return ""
}

// Ops lists the closed operation set in documentation order.
var Ops = []string{OpRename, OpAddAlias, OpRetire, OpMove, OpChangeRelation}

// aliasOp: Spanish op values (QA b13). Values are not translated by fmt --canonical; the
// reader accepts both, like the status values.
var aliasOp = map[string]string{"renombrar": OpRename, "anadir-alias": OpAddAlias, "añadir-alias": OpAddAlias, "agregar-alias": OpAddAlias,
	"retirar": OpRetire, "mover": OpMove, "cambiar-relacion": OpChangeRelation, "cambiar-relación": OpChangeRelation}

var aliasStatus = map[string]string{"proposed": StatusProposed, "approved": StatusApproved, "rejected": StatusRejected,
	"propuesto": StatusProposed, "aprobado": StatusApproved, "rechazado": StatusRejected}

// Message codes of @schema-change validation and apply.
const (
	ChgOpDesconocida = "LND-CHG-001" // unknown op
	ChgFaltaArg      = "LND-CHG-002" // missing required argument (id, op, pack, target, new…)
	ChgNoEncontrado  = "LND-CHG-003" // target, replacement or pack not found
	ChgEstado        = "LND-CHG-004" // illegal status
	ChgConflicto     = "LND-CHG-005" // two approved changes on the same target, or the same new name
	ChgIDDuplicado   = "LND-CHG-006" // duplicate change id
	ChgColision      = "LND-CHG-007" // new name collides with a name, alias (en/es/zh), retired or reserved name
	ChgCiclo         = "LND-CHG-008" // move to the owning pack, or back to a pack it left in the batch
	ChgReemplazaNada = "LND-CHG-009" // replaces: names no change in the batch (warning)
	ChgClase         = "LND-CHG-010" // kind is not type|field, or the op does not take that kind
	ChgNombre        = "LND-CHG-011" // new name is not a valid type or key name
	ChgLock          = "LND-CHG-012" // pack's lock already mismatched before apply: review and lock first
	ChgRevertir      = "LND-CHG-013" // an applied change is no longer approved: apply never reverts, write a reverse change
	ChgNoPack        = "LND-CHG-014" // diff input is not exactly one @pack, or the two pack ids differ
	ChgFamilia       = "LND-CHG-015" // move left a @field of the type behind: shared, or the target has its own (warning)
	ChgEnUso         = "LND-CHG-016" // retire without replaced_by of a name still in use, without --force
	ChgBaseLegado    = "LND-CHG-017" // tombstone baseline entry without path (5bb50cf): content-only match (warning)
)

// Cambio is one @schema-change block.
type Cambio struct {
	ID         string `json:"id"`
	Op         string `json:"op"`
	Kind       string `json:"kind"` // type | field
	Pack       string `json:"pack"`
	Target     string `json:"target"`
	New        string `json:"new,omitempty"`
	ReplacedBy string `json:"replaced_by,omitempty"`
	Family     string `json:"family,omitempty"`
	Mode       string `json:"mode,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Status     string `json:"status"`
	Replaces   string `json:"replaces,omitempty"`
	// Self-Improvement Memory fields (optional, free text; never part of the change's content
	// id): the problem it answers (changes with the same «problem:» form one group), why, what
	// it was expected to do, and what it did once applied.
	Problem         string `json:"problem,omitempty"`
	Rationale       string `json:"rationale,omitempty"`
	PredictedImpact string `json:"predicted_impact,omitempty"`
	ObservedImpact  string `json:"observed_impact,omitempty"`
	Line            int    `json:"line,omitempty"`
}

// GrupoProblema: the changes of a batch that share one «problem:», in file order.
type GrupoProblema struct {
	Problem string   `json:"problem"`
	Changes []string `json:"changes"`
}

// Problemas groups changes by «problem:» (first appearance order; changes without one are left out).
func Problemas(cs []Cambio) []GrupoProblema {
	var out []GrupoProblema
	idx := map[string]int{}
	for _, c := range cs {
		p := strings.Join(strings.Fields(c.Problem), " ")
		if p == "" {
			continue
		}
		k := strings.ToLower(p)
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, GrupoProblema{Problem: p})
		}
		out[i].Changes = append(out[i].Changes, c.ID)
	}
	return out
}

// DiagCambio is a finding about a change; level error blocks apply of the whole batch.
type DiagCambio struct {
	ID      string `json:"id,omitempty"`
	Line    int    `json:"line,omitempty"`
	Level   string `json:"level"` // error | warning
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Lote is a parsed batch of changes, in file order.
type Lote struct {
	Cambios    []Cambio     `json:"changes"`
	Diags      []DiagCambio `json:"diagnostics"`
	Superseded []string     `json:"superseded,omitempty"` // ids another change «replaces:»
}

// Errores reports whether the batch has error-level diagnostics.
func (l *Lote) Errores() bool {
	for _, d := range l.Diags {
		if d.Level == "error" {
			return true
		}
	}
	return false
}

func (l *Lote) diag(c Cambio, nivel, code, msg string, a ...any) {
	l.Diags = append(l.Diags, DiagCambio{c.ID, c.Line, nivel, code, fmt.Sprintf(msg, a...)})
}

// Vigente: approved and not superseded by a later change.
func (l *Lote) Vigente(c Cambio) bool {
	return c.Status == StatusApproved && !slices.Contains(l.Superseded, c.ID)
}

var (
	reNombreTipo  = regexp.MustCompile(`^(?:[a-z][a-z0-9_-]*|\p{Han}+)$`)
	reNombreCampo = regexp.MustCompile(`^(?:[a-z_][\p{L}\p{N}_-]*|\p{Han}+)$`)
	rePack        = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
)

// LeerCambios parses the @schema-change blocks of src and runs the checks that need no
// schema: op, kind, required arguments, status, duplicate ids, replaces and conflicts.
func LeerCambios(src string) *Lote {
	l := &Lote{Cambios: []Cambio{}, Diags: []DiagCambio{}}
	d := lnd.ParseCon(src, lnd.Opciones{Borrador14: true})
	for i := range d.Bloques {
		b := &d.Bloques[i]
		if !EsCambio(b) {
			continue
		}
		g := func(k string) string { return valor(b, k) }
		c := Cambio{ID: b.ID, Op: strings.ToLower(g("op")), Kind: strings.ToLower(g("kind")), Pack: strings.ToLower(g("pack")), Target: g("target"),
			New: g("new"), ReplacedBy: g("replaced_by"), Family: g("family"), Mode: g("mode"), Reason: g("reason"), Replaces: g("replaces"), Line: b.Linea,
			Problem: g("problem"), Rationale: g("rationale"), PredictedImpact: g("predicted_impact"), ObservedImpact: g("observed_impact")}
		if c.ID == "" {
			c.ID = g("id")
		}
		if o, ok := aliasOp[c.Op]; ok {
			c.Op = o
		}
		switch c.Kind {
		case "", "type", "tipo":
			c.Kind = "type"
		case "field", "campo":
			c.Kind = "field"
		}
		st := strings.ToLower(g("status"))
		if st == "" {
			st = StatusProposed // the provisional mode: nothing applies until a person approves
		}
		if s, ok := aliasStatus[st]; ok {
			c.Status = s
		} else {
			c.Status = st
			l.diag(c, "error", ChgEstado, "status %q: use proposed, approved or rejected", st)
		}
		l.Cambios = append(l.Cambios, c)
	}
	ids := map[string]bool{}
	for _, c := range l.Cambios {
		if c.ID == "" {
			l.diag(c, "error", ChgFaltaArg, "a change needs an id («@schema-change ID»): apply records it to stay idempotent")
		} else if ids[c.ID] {
			l.diag(c, "error", ChgIDDuplicado, "duplicate change id %q", c.ID)
		}
		ids[c.ID] = true
	}
	for _, c := range l.Cambios {
		if c.Replaces == "" {
			continue
		}
		if !ids[c.Replaces] || c.Replaces == c.ID {
			l.diag(c, "warning", ChgReemplazaNada, "replaces %q: no such change in this file", c.Replaces)
			continue
		}
		l.Superseded = append(l.Superseded, c.Replaces)
	}
	for _, c := range l.Cambios {
		l.validarForma(c)
	}
	l.conflictos()
	return l
}

func (l *Lote) validarForma(c Cambio) {
	if !slices.Contains(Ops, c.Op) {
		if c.Op == "" {
			l.diag(c, "error", ChgFaltaArg, "missing op (%s)", strings.Join(Ops, ", "))
		} else {
			l.diag(c, "error", ChgOpDesconocida, "unknown op %q (%s)", c.Op, strings.Join(Ops, ", "))
		}
		return
	}
	if c.Kind != "type" && c.Kind != "field" {
		l.diag(c, "error", ChgClase, "kind %q: use type or field", c.Kind)
		return
	}
	falta := func(k string) { l.diag(c, "error", ChgFaltaArg, "%s needs %s:", c.Op, k) }
	if c.Pack == "" {
		falta("pack")
	} else if !rePack.MatchString(c.Pack) {
		l.diag(c, "error", ChgNombre, "pack %q is not a pack id", c.Pack)
	}
	if c.Target == "" {
		falta("target")
	}
	switch c.Op {
	case OpRename, OpAddAlias:
		if c.New == "" {
			falta("new")
		} else if !nombreValido(c.Kind, c.New) {
			l.diag(c, "error", ChgNombre, "%q is not a valid %s name", c.New, c.Kind)
		}
	case OpMove:
		if c.Kind != "type" {
			l.diag(c, "error", ChgClase, "move takes kind: type (a field has no owner pack of its own)")
		}
		if c.New == "" && c.Family == "" {
			falta("new (target pack) or family")
		}
	case OpChangeRelation:
		if c.Kind != "field" {
			l.diag(c, "error", ChgClase, "change-relation takes kind: field")
		}
		if c.New == "" {
			falta("new (relation name)")
		}
	}
}

func nombreValido(kind, n string) bool {
	if kind == "type" {
		return reNombreTipo.MatchString(strings.ToLower(n))
	}
	return reNombreCampo.MatchString(n)
}

func clave(kind, n string) string {
	if kind == "type" {
		return strings.ToLower(n)
	}
	return n
}

// conflictos (decision q-mismo-target, QA b06): two current changes on the same pack, kind and
// target conflict when either one renames, retires or moves it to another pack, or both change
// its relation. Several add-alias on one target do not (a diff proposes them that way). Two
// changes that introduce the same new name always conflict. Chains (rename a→b, then b→c, or
// add-alias on b) are not conflicts: their targets differ, and they apply in file order.
func (l *Lote) conflictos() {
	previos := map[string][]Cambio{}
	nuevo := map[string]string{}
	destructivo := func(c Cambio) bool {
		return c.Op == OpRename || c.Op == OpRetire || c.Op == OpMove && c.New != "" && c.New != c.Pack
	}
	for _, c := range l.Cambios {
		if !l.Vigente(c) {
			continue
		}
		k := c.Pack + "|" + c.Kind + "|" + clave(c.Kind, c.Target)
		for _, p := range previos[k] {
			if destructivo(c) || destructivo(p) || c.Op == OpChangeRelation && p.Op == OpChangeRelation {
				l.diag(c, "error", ChgConflicto, "%s %s %q conflicts with change %s (%s) on the same target (mark one rejected, or «replaces:» it)", c.Op, c.Kind, c.Target, p.ID, p.Op)
				break
			}
		}
		previos[k] = append(previos[k], c)
		if c.Op == OpRename || c.Op == OpAddAlias {
			k := c.Kind + "|" + clave(c.Kind, c.New)
			if prev, ok := nuevo[k]; ok {
				l.diag(c, "error", ChgConflicto, "new name %q is also introduced by change %s", c.New, prev)
			} else {
				nuevo[k] = c.ID
			}
		}
	}
}

// HuellaCambio: 8 hex of the sha256 of what a change does (not its id or status). Apply stores
// it next to the id in «applied:», so a reused id with other content is caught (QA b05).
func HuellaCambio(c Cambio) string { return strings.TrimPrefix(IDContenido(c), "chg-") }

// IDContenido: a content-derived id («chg-» + 8 hex of sha256 of the operation), so the same
// change proposed twice gets the same id and apply stays idempotent across diff runs.
func IDContenido(c Cambio) string {
	h := sha256.Sum256([]byte(strings.Join([]string{c.Op, c.Kind, c.Pack, clave(c.Kind, c.Target), c.New, c.ReplacedBy, c.Family, c.Mode}, "\x00")))
	return "chg-" + hex.EncodeToString(h[:])[:8]
}

// FormatoCambios writes changes as a .lnd document (English keys), one block each.
func FormatoCambios(titulo, intro, docID string, cs []Cambio) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n", titulo)
	if intro != "" {
		sb.WriteString(intro + "\n")
	}
	fmt.Fprintf(&sb, "\n// profile: lnd-1.1 · scope: paquidermus/schema-change · id: %s\n", docID)
	if len(cs) == 0 {
		return sb.String()
	}
	sb.WriteString("\n---\n")
	for _, c := range cs {
		sb.WriteString("\n" + BloqueCambio(c))
	}
	return sb.String()
}

// BloqueCambio renders one change.
func BloqueCambio(c Cambio) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "@%s %s\n", TipoCambio, c.ID)
	kv := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&sb, "%s: %s\n", k, v)
		}
	}
	kv("op", c.Op)
	kv("kind", c.Kind)
	kv("pack", c.Pack)
	kv("target", c.Target)
	kv("new", c.New)
	kv("replaced_by", c.ReplacedBy)
	kv("family", c.Family)
	kv("mode", c.Mode)
	kv("reason", c.Reason)
	kv("status", c.Status)
	kv("replaces", c.Replaces)
	kv("problem", c.Problem)
	kv("rationale", c.Rationale)
	kv("predicted_impact", c.PredictedImpact)
	kv("observed_impact", c.ObservedImpact)
	sb.WriteString("@@\n")
	return sb.String()
}
