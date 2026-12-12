// Package esquema carga el conocimiento de tipos de LND desde un archivo .lnd de datos.
// El código no conoce tipos: todo sale de lnd-esquema.lnd (embebido) + la capa del workspace.
package esquema

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"paquidermus/internal/lnd"
)

//go:embed lnd-esquema.lnd
var Defecto string

// EmbModelos: tabla de prefijos de embeddings por modelo (datos, no código).
//
//go:embed embedding-modelos.lnd
var EmbModelos string

// Tipo de bloque conocido.
type Tipo struct {
	Nombre  string
	Familia string
	Facetas []string
	Spec    string
	// Campos: claves declaradas para el tipo (borrador 1.4, packs). Vacío = sin validar
	// claves. Se guardan como se escribieron y se canonizan al validar (CampoCanon).
	Campos []string
	Pack   string // pack que declaró Campos ("" = registro o capa del usuario)
	// Ambito: for a type a pack extends but does not own (it already existed, e.g. milestone),
	// the canonical keys that put a block in the pack's scope: the pack's relation fields named
	// after one of its own types (logistics: shipment). A block of that type is validated
	// against the pack's fields only when it carries one of them; elsewhere it is not validated.
	Ambito     []string
	compartido bool // extended by its pack, not owned (see Ambito)
}

// Campo conocido.
type Campo struct {
	Nombre string
	Faceta bool
	Titulo bool
	Rel    string // tipo de relación; "*" = línea «rel: tipo @(destino)»
	Modo   string // ref | lista | id | rel
	// Cerrado: el valor debe ser uno de «valor:» ("yes": el valor entero; "first-word":
	// la primera palabra, p. ej. «FOB Port A» → FOB, la notación de Incoterms).
	Cerrado string
	valores map[string]string
	canon   []string // valores canónicos en orden (para el mensaje)
}

// Esquema resuelto.
type Esquema struct {
	// Colisiones: aliases a pack tried to bind to a name that already means something else
	// (registry, lexicon, or another pack of the same or higher precedence). The alias is not
	// bound, so it never leaks across packs; the pack gets LND-ESQ-010 (1.4 §5.2).
	Colisiones []ColisionAlias
	duenos     map[string]dueno
	Version    string
	Spec       string
	Hash       string
	Tipos      map[string]*Tipo
	Campos     map[string]*Campo
	aTipo      map[string]string
	aCampo     map[string]string
	// Retirados: tipos quitados por «@retira» (borrador 1.4 §6.2) después de componer todas
	// las capas; siguen parseando como genéricos (familia «otro»).
	Retirados []string
	// Equivalencias «@equivalencia» (1.4 §23.3): mapean, no fusionan; cada tipo conserva
	// su nombre canónico, su familia y sus hashes.
	Equivalencias []Equivalencia
	// NoValidables: tipo canónico → pack que lo define sin verificar (pack.lock distinto o
	// nombre ambiguo). Se indexa y se busca; un validador no debe validarlo (LND-PACK-002).
	NoValidables map[string]string
	// Obsoletos, ObsoletosCampo: deprecated name → canonical (type names lowercased). Written
	// by «paquidermus schema apply»: a rename leaves «deprecated: OLD» on the renamed type or
	// field, a retire with «replaced_by:» leaves the old name redirecting to the replacement.
	// They resolve like aliases; using one is a warning (LND-CHG-101), never an error.
	Obsoletos      map[string]string
	ObsoletosCampo map[string]string
	// CamposRetirados: fields removed by «@retire NAME» + «kind: field».
	CamposRetirados []string
	// NombresRetirados, CamposRetiradosNombre: every name (canonical, alias, deprecated) of a type
	// or field retired with no replacement → its canonical name. Using one warns LND-CHG-102.
	NombresRetirados      map[string]string
	CamposRetiradosNombre map[string]string
	// RetiradoEn: retired type or field (canonical) → «date:» of its tombstone (RFC 3339 or
	// YYYY-MM-DD; "" = before any date, every use is an old use). See LND-CHG-102.
	RetiradoEn map[string]string
	// lineaBase: "type:NAME" or "field:NAME" → the uses its tombstone recorded («baseline:»;
	// empty for «baseline: -»). Absent: no baseline. See LineaBase.
	lineaBase map[string][]EntradaBase
	// Reemplazos: retired type (canonical) → the type its tombstone redirects to (QA b22).
	Reemplazos map[string]string
	// heredados: a name of a type retired with replaced_by → the fields the retired type declared
	// (the tombstone's «fields:»). A block still written with that name validates against them
	// too, so the redirect never breaks a file that validated (QA b18).
	heredados map[string][]string
	// packTipo, packCampo: name or alias → canonical, for the types and fields that pack layers
	// («@pack») declare (fmt --canonical rewrites them; see PackNames).
	packTipo, packCampo map[string]string
}

// PackNames returns the type and field names (canonical and aliases, the type ones lowercased)
// that loaded pack layers declare, each mapped to its canonical name. Copies: safe to keep.
func (e *Esquema) PackNames() (types, fields map[string]string) {
	types, fields = map[string]string{}, map[string]string{}
	for k, v := range e.packTipo {
		types[k] = v
	}
	for k, v := range e.packCampo {
		fields[k] = v
	}
	return types, fields
}

// Equivalencia entre dos tipos (1.4 §23.3).
type Equivalencia struct {
	Origen   string `json:"source"`
	Objetivo string `json:"target"`
	Relacion string `json:"relation"` // equivalente | mas_estrecho | mas_amplio (schema values)
	Nota     string `json:"note,omitempty"`
}

// Validable: false si el tipo viene de un pack sin verificar (1.4 §6.3, falla cerrado).
func (e *Esquema) Validable(canon string) bool { _, no := e.NoValidables[canon]; return !no }

// Equivalentes devuelve los tipos mapeados a «canon» (en ambos sentidos), sin fusionarlos.
func (e *Esquema) Equivalentes(canon string) []Equivalencia {
	var out []Equivalencia
	for _, q := range e.Equivalencias {
		if q.Origen == canon || q.Objetivo == canon {
			out = append(out, q)
		}
	}
	return out
}

func vals(b *lnd.Bloque, k string) []string { // por clave canónica: «alias:», «别名:»…
	var out []string
	for _, v := range b.GetAll(k) {
		out = append(out, strings.TrimSpace(v))
	}
	return out
}

// ColisionAlias: one alias that was not bound (see Esquema.Colisiones).
type ColisionAlias struct {
	Pack      string `json:"pack"`
	Kind      string `json:"kind"` // type | field
	Alias     string `json:"alias"`
	Wanted    string `json:"wanted"`               // the pack's type or field
	Owner     string `json:"owner"`                // what the name already means
	OwnerPack string `json:"owner_pack,omitempty"` // "" = registry, lexicon or user layer
}

func (c ColisionAlias) String() string {
	de := "the registry"
	if c.OwnerPack != "" {
		de = "pack " + c.OwnerPack
	}
	return fmt.Sprintf("%s alias %q of %s is already %s in %s: not bound", c.Kind, c.Alias, c.Wanted, c.Owner, de)
}

type dueno struct {
	pack string
	prec float64
}

// ligar binds alias a → n in m (kind "type" or "field"). A non-pack layer (registry, user
// esquema.lnd) binds as before. A pack binds only a free name, a name that already means n, or
// one bound by a pack of lower precedence; else the collision is recorded and nothing changes.
func (e *Esquema) ligar(kind string, m map[string]string, a, n, pack string, prec float64) bool {
	k := kind + ":" + a
	if pack == "" {
		m[a] = n
		e.duenos[k] = dueno{}
		return true
	}
	owner, ok := m[a]
	if !ok { // a lexicon name (registry) of some type or field
		var idioma string
		if kind == "type" {
			owner, idioma = lnd.Lex.Tipo(a)
		} else {
			owner, idioma = lnd.Lex.Campo(a)
		}
		ok = idioma != ""
	}
	d, has := e.duenos[k]
	switch {
	case !ok: // a free name: this pack owns it
		m[a], e.duenos[k] = n, dueno{pack, prec}
		return true
	case owner == n: // already means n (registry or another pack): no new owner
		m[a] = n
		if !has {
			e.duenos[k] = dueno{}
		}
		return true
	case has && d.pack == pack:
		m[a] = n
		return true
	case has && d.pack != "" && prec > d.prec: // a higher-precedence pack wins over a lower one
		m[a], e.duenos[k] = n, dueno{pack, prec}
		return true
	}
	e.Colisiones = append(e.Colisiones, ColisionAlias{Pack: pack, Kind: kind, Alias: a, Wanted: n, Owner: owner, OwnerPack: d.pack})
	return false
}

// Cargar une capas en orden (la última manda). Cada capa es el texto de un .lnd.
func Cargar(capas ...string) *Esquema {
	e := &Esquema{Tipos: map[string]*Tipo{}, Campos: map[string]*Campo{}, aTipo: map[string]string{}, aCampo: map[string]string{}, NoValidables: map[string]string{},
		packTipo: map[string]string{}, packCampo: map[string]string{}, Obsoletos: map[string]string{}, ObsoletosCampo: map[string]string{}, RetiradoEn: map[string]string{}, lineaBase: map[string][]EntradaBase{}, Reemplazos: map[string]string{}, heredados: map[string][]string{},
		NombresRetirados: map[string]string{}, CamposRetiradosNombre: map[string]string{}, duenos: map[string]dueno{}}
	var retirar []retiro
	h := sha256.New()
	for _, src := range capas {
		h.Write([]byte(src))
		h.Write([]byte{0})
		d := lnd.Parse(src)
		var packID string // la capa es un pack («@pack»): sus tipos con campos llevan su id
		var packPrec float64
		var comunes []string // «fields:» del @pack: claves comunes a los tipos que declara
		var conCampos []*Tipo
		propios := map[string]bool{}     // tipos que el pack crea (no existían antes de la capa)
		compartidos := map[string]bool{} // tipos que ya existían y el pack amplía con «fields:»
		var camposCapa []string
		for i := range d.Bloques {
			if b := &d.Bloques[i]; b.Canon == "pack" {
				packID = b.Get("id")
				comunes = listaCampos(b)
				packPrec, _ = strconv.ParseFloat(strings.TrimSpace(b.Get("precedencia")), 64)
			}
		}
		for i := range d.Bloques {
			b := &d.Bloques[i]
			switch b.Canon { // «@tipo»/«@type», «@campo»/«@field», «@esquema»/«@schema»
			case "schema":
				if v := b.Get("version"); v != "" {
					e.Version = v
				}
				if v := b.Get("spec"); v != "" {
					e.Spec = v
				}
			case "type":
				n := strings.ToLower(b.Get("nombre"))
				if n == "" {
					continue
				}
				// Una capa que nombra el tipo por su alias (p. ej. «nombre: tarea» en un
				// .paquidermus/esquema.lnd anterior al canónico inglés) amplía el mismo tipo.
				if c, ok := e.aTipo[n]; ok {
					n = c
				} else {
					n = lnd.TipoCanon(n)
				}
				t := e.Tipos[n]
				if packID != "" {
					if t == nil {
						propios[n] = true
					} else if !propios[n] {
						compartidos[n] = true
					}
				}
				if t == nil {
					t = &Tipo{Nombre: n, Familia: "otro"}
					e.Tipos[n] = t
				}
				if f := b.Get("familia"); f != "" {
					t.Familia = f
				}
				if s := b.Get("spec"); s != "" {
					t.Spec = s
				}
				t.Facetas = append(t.Facetas, vals(b, "faceta")...)
				if fs := listaCampos(b); len(fs) > 0 {
					t.Campos = append(t.Campos, fs...)
					t.Pack = packID
					conCampos = append(conCampos, t)
				}
				e.aTipo[n] = n
				if packID != "" {
					e.packTipo[n] = n
				}
				dep := todos(b, "deprecated")
				for _, a := range append(vals(b, "alias"), dep...) {
					// «cita» no es alias de tipo (borrador 1.4 §15.2); un zh que espera el eval tampoco
					if !lnd.EsReservado(a) && !lnd.Lex.ZHPendiente(a, true) && e.ligar("type", e.aTipo, strings.ToLower(a), n, packID, packPrec) {
						if packID != "" {
							e.packTipo[strings.ToLower(a)] = n
						}
					}
				}
				for _, a := range dep {
					if !lnd.EsReservado(a) && !lnd.Lex.ZHPendiente(a, true) && e.aTipo[strings.ToLower(a)] == n {
						e.Obsoletos[strings.ToLower(a)] = n
					}
				}
			case "retire": // «@retira nombre» o «@retira» + «nombre:»; se aplica al final
				n := b.Get("nombre")
				if n == "" {
					n = b.ID
				}
				if n != "" {
					r := retiro{nombre: n, campo: strings.EqualFold(valor(b, "kind"), "field") || strings.EqualFold(valor(b, "kind"), "campo"),
						por: valor(b, "replaced_by"), fecha: strings.TrimSpace(b.Get("date")), pack: packID != "", alias: append(vals(b, "alias"), todos(b, "deprecated")...)}
					if bs := todos(b, "baseline"); len(bs) > 0 {
						r.base = []string{}
						for _, v := range bs {
							for _, h := range strings.Split(v, ",") {
								if h = strings.TrimSpace(h); h != "" && h != "-" {
									r.base = append(r.base, h)
								}
							}
						}
					}
					if !r.campo {
						r.nombre = strings.ToLower(n)
						r.campos = listaCampos(b)
					}
					retirar = append(retirar, r)
				}
			case "equivalencia", "equivalence":
				o, obj := b.ID, b.Get("objetivo")
				if o == "" || obj == "" {
					continue
				}
				rel := b.Get("tipo")
				if rel == "" {
					rel = "equivalente"
				}
				e.Equivalencias = append(e.Equivalencias, Equivalencia{Origen: e.TipoCanon(o), Objetivo: e.TipoCanon(obj), Relacion: rel, Nota: b.Get("nota")})
			case "field":
				n := b.Get("nombre")
				if n == "" {
					continue
				}
				camposCapa = append(camposCapa, n)
				c := e.Campos[n]
				if c == nil {
					c = &Campo{Nombre: n, valores: map[string]string{}}
					e.Campos[n] = c
				}
				if v := b.Get("faceta"); v != "" {
					c.Faceta = v == "si" || v == "sí" || v == "yes"
				}
				if v := b.Get("titulo"); v != "" {
					c.Titulo = v == "si" || v == "sí" || v == "yes"
				}
				if v := b.Get("relacion"); v != "" {
					c.Rel, c.Modo = v, b.Get("modo")
					if c.Modo == "" {
						c.Modo = "lista"
					}
				}
				if v := strings.ToLower(b.Get("closed")); v != "" {
					switch v {
					case "si", "sí", "yes":
						c.Cerrado = "yes"
					case "first-word", "primera-palabra":
						c.Cerrado = "first-word"
					default:
						c.Cerrado = ""
					}
				}
				for _, v := range vals(b, "valor") {
					parts := strings.Split(v, "|")
					canon := strings.TrimSpace(parts[0])
					if !slices.Contains(c.canon, canon) {
						c.canon = append(c.canon, canon)
					}
					for _, p := range parts {
						c.valores[strings.ToLower(strings.TrimSpace(p))] = canon
					}
				}
				e.aCampo[n] = n
				if packID != "" {
					e.packCampo[n] = n
				}
				dep := todos(b, "deprecated")
				for _, a := range append(vals(b, "alias"), dep...) {
					if !lnd.Lex.ZHPendiente(a, false) && e.ligar("field", e.aCampo, a, n, packID, packPrec) { // zh sin eval: no es alias todavía
						if packID != "" {
							e.packCampo[a] = n
						}
					}
				}
				for _, a := range dep {
					if !lnd.Lex.ZHPendiente(a, false) && e.aCampo[a] == n {
						e.ObsoletosCampo[a] = n
					}
				}
			}
		}
		for _, t := range conCampos {
			t.Campos = append(t.Campos, comunes...)
		}
		if packID != "" && len(compartidos) > 0 {
			var amb []string
			// scope by identity, not by spelling (QA b02): a relation field counts when any of its
			// names (name, alias, deprecated) is a name or alias of a type the pack owns, so a
			// rename of shipment keeps the milestones that point to it in scope
			for _, f := range camposCapa {
				c := e.Campos[f]
				if c == nil || c.Rel == "" || slices.Contains(amb, f) {
					continue
				}
				nombres := []string{f}
				for a, t := range e.aCampo {
					if t == f {
						nombres = append(nombres, a)
					}
				}
				for _, n := range nombres {
					if propios[n] || propios[e.aTipo[strings.ToLower(n)]] {
						amb = append(amb, f)
						break
					}
				}
			}
			for n := range compartidos {
				if t := e.Tipos[n]; t != nil && t.Pack == packID {
					t.Ambito, t.compartido = amb, true
				}
			}
		}
	}
	e.retirar(retirar)
	e.Hash = hex.EncodeToString(h.Sum(nil))[:16]
	return e
}

// TipoCanon devuelve el nombre canónico (inglés) de un tipo, o el mismo si es desconocido.
func (e *Esquema) TipoCanon(t string) string {
	t = strings.ToLower(t)
	if c, ok := e.aTipo[t]; ok {
		return c
	}
	return lnd.TipoCanon(t) // fuera del registro: la tabla es↔en (tipos del kit, borrador 1.4)
}

// Familia del tipo canónico ("otro" si es desconocido).
func (e *Esquema) Familia(canon string) string {
	if t := e.Tipos[canon]; t != nil {
		return t.Familia
	}
	return "otro"
}

// Conocido indica si el tipo está en el esquema.
func (e *Esquema) Conocido(canon string) bool { return e.Tipos[canon] != nil }

// CampoCanon devuelve el nombre canónico de una clave.
func (e *Esquema) CampoCanon(k string) string {
	if c, ok := e.aCampo[k]; ok {
		return c
	}
	return k
}

// Campo devuelve la definición del campo canónico (o nil).
func (e *Esquema) Campo(canon string) *Campo { return e.Campos[canon] }

// ValorCanon normaliza un valor reservado (hecho/done/完成 → hecho).
func (e *Esquema) ValorCanon(campo, v string) string {
	if c := e.Campos[campo]; c != nil {
		if x, ok := c.valores[strings.ToLower(strings.TrimSpace(v))]; ok {
			return x
		}
	}
	return strings.TrimSpace(v)
}

// EsFaceta dice si el campo canónico es faceta para el tipo canónico.
func (e *Esquema) EsFaceta(tipo, campo string) bool {
	if c := e.Campos[campo]; c != nil && c.Faceta {
		return true
	}
	if t := e.Tipos[tipo]; t != nil {
		for _, f := range t.Facetas {
			if f == campo {
				return true
			}
		}
	}
	return false
}

// CamposTitulo devuelve los campos que sirven de título, en orden estable.
func (e *Esquema) CamposTitulo() []string {
	pref := []string{"titulo", "texto", "pregunta", "nombre", "alt"}
	var out []string
	seen := map[string]bool{}
	for _, p := range pref {
		if c := e.Campos[p]; c != nil && c.Titulo {
			out = append(out, p)
			seen[p] = true
		}
	}
	var rest []string
	for n, c := range e.Campos {
		if c.Titulo && !seen[n] {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// DigestTipos: reglas de digest por patrón de archivo (datos, no código).
//
//go:embed digest-tipos.lnd
var DigestTipos string

var reSepCampos = regexp.MustCompile(`[,\n]`)

// listaCampos: «fields: a, b» (también repetida, o «campos:») → [a b].
func listaCampos(b *lnd.Bloque) []string {
	var out []string
	for _, v := range b.GetAll("fields") {
		for _, x := range reSepCampos.Split(v, -1) { // «fields: a, b» or «fields::» one per line (QA b04)
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		}
	}
	return out
}

// Diag: un hallazgo de validación de un bloque contra el esquema (avisos, nunca errores:
// el bloque se indexa igual).
type Diag struct {
	Code    string `json:"code"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

const (
	// DiagCampo: clave no declarada para el tipo (borrador 1.4, packs).
	DiagCampo = "LND-ESQ-020"
	// DiagValor: valor fuera del conjunto cerrado del campo.
	DiagValor = "LND-ESQ-021"
)

// Validar comprueba un bloque de tipo canónico «tipo» contra lo que su tipo declara: claves
// fuera de «fields:» (LND-ESQ-020) y valores fuera de un campo «closed:» (LND-ESQ-021). Sin
// «fields:» o con el tipo sin verificar (pack.lock distinto, LND-PACK-002) no valida nada.
func (e *Esquema) Validar(tipo string, props []lnd.Prop) []Diag {
	t := e.Tipos[tipo]
	if t == nil || len(t.Campos) == 0 || !e.Validable(tipo) || !e.enAmbito(t, props) {
		return nil
	}
	decl := map[string]bool{}
	for _, f := range t.Campos {
		decl[e.CampoCanon(f)] = true
	}
	var out []Diag
	visto := map[string]bool{}
	for _, p := range props {
		k := e.CampoCanon(p.K)
		if _, ret := e.RetiradoCampo(p.K); ret {
			continue // LND-CHG-102 instead (see Avisos): a retired key is not an undeclared one
		}
		if !decl[k] {
			if !visto[k] {
				visto[k] = true
				out = append(out, Diag{DiagCampo, p.K, fmt.Sprintf("field %q is not declared for type %s%s", p.K, tipo, dePack(t.Pack))})
			}
			continue
		}
		c := e.Campos[k]
		if c == nil || c.Cerrado == "" || p.Multi {
			continue
		}
		v := strings.TrimSpace(p.V)
		if c.Cerrado == "first-word" {
			if f := strings.Fields(v); len(f) > 0 {
				v = f[0]
			}
		}
		if _, ok := c.valores[strings.ToLower(v)]; !ok {
			out = append(out, Diag{DiagValor, p.K, fmt.Sprintf("%s %q is not one of %s", p.K, v, strings.Join(c.canon, ", "))})
		}
	}
	return out
}

// enAmbito: a type a pack only extends is validated on blocks in the pack's scope (they carry
// one of t.Ambito); a type without Ambito (registry, user layer, or owned by its pack) always.
// A shared type extended by a pack without any scope field is never validated by that pack.
func (e *Esquema) enAmbito(t *Tipo, props []lnd.Prop) bool {
	if t.Pack == "" {
		return true
	}
	if len(t.Ambito) == 0 {
		return !t.compartido
	}
	for _, p := range props {
		if slices.Contains(t.Ambito, e.CampoCanon(p.K)) {
			return true
		}
	}
	return false
}

func dePack(p string) string {
	if p == "" {
		return ""
	}
	return " (pack " + p + ")"
}

// retiro: a «@retire» tombstone, applied after every layer is composed.
type retiro struct {
	nombre, por, fecha string
	alias              []string // names the tombstone carries («alias:», «deprecated:»)
	base               []string // «baseline:» entries; nil when the tombstone has none
	campos             []string // «fields:» of the retired type (written by schema apply)
	campo, pack        bool
}

// retirar removes retired types and fields. With «replaced_by:» the old name redirects to the
// replacement and is deprecated (LND-CHG-101); without it the name is gone: a type parses as
// generic, a field is no longer declared (LND-CHG-102 on use). All removals happen first, so a
// redirect never makes a later tombstone hit the replacement.
func (e *Esquema) retirar(rs []retiro) {
	type redir struct {
		viejo, nuevo string
		campo, pack  bool
		campos       []string
	}
	var redirs []redir
	for _, r := range rs {
		al, ob, ret, nom := e.aTipo, e.Obsoletos, e.NombresRetirados, strings.ToLower
		canon := e.TipoCanon
		existe := func(c string) bool { return e.Tipos[c] != nil }
		pk := e.packTipo
		if r.campo {
			al, ob, ret, nom, canon, pk = e.aCampo, e.ObsoletosCampo, e.CamposRetiradosNombre, func(x string) string { return x }, e.CampoCanon, e.packCampo
			existe = func(c string) bool { return e.Campos[c] != nil || e.campoListado(c) }
		}
		c := canon(r.nombre)
		// every name of the retired type or field: its canonical name, its aliases and deprecated
		// names in any layer, and the ones the tombstone carries (schema apply copies them there
		// when it drops the block). None of them may stop resolving silently (QA b01).
		nombres := []string{nom(r.nombre)}
		for _, a := range r.alias {
			if a = nom(a); !slices.Contains(nombres, a) {
				nombres = append(nombres, a)
			}
		}
		if existe(c) {
			if !slices.Contains(nombres, c) {
				nombres = append(nombres, c)
			}
			for a, t := range al {
				if t == c && !slices.Contains(nombres, a) {
					nombres = append(nombres, a)
				}
			}
			if r.campo {
				delete(e.Campos, c)
				e.CamposRetirados = append(e.CamposRetirados, c)
			} else {
				delete(e.Tipos, c)
				e.Retirados = append(e.Retirados, c)
			}
		} else if r.por == "" && r.fecha == "" && len(r.alias) == 0 {
			continue // an undated tombstone of an unknown name: nothing to do (as before)
		} else if !r.campo && !slices.Contains(e.Retirados, c) {
			e.Retirados = append(e.Retirados, c)
		} else if r.campo && !slices.Contains(e.CamposRetirados, c) {
			e.CamposRetirados = append(e.CamposRetirados, c)
		}
		e.RetiradoEn[c] = r.fecha
		if !r.campo && r.por != "" {
			e.Reemplazos[c] = strings.ToLower(r.por)
		}
		if r.base != nil {
			k := "type:" + c
			if r.campo {
				k = "field:" + c
			}
			es := []EntradaBase{}
			for _, h := range r.base {
				es = append(es, leerEntradaBase(h))
			}
			e.lineaBase[k] = es
		}
		for _, n := range nombres {
			if t, ok := al[n]; ok && t != c && existe(t) {
				continue // the name already belongs to another live type or field
			}
			delete(al, n)
			delete(pk, n)
			delete(ob, n)
			if r.por != "" {
				redirs = append(redirs, redir{n, r.por, r.campo, r.pack, r.campos})
			} else {
				ret[n] = c
			}
		}
	}
	for _, r := range redirs {
		if r.campo {
			n := e.CampoCanon(r.nuevo)
			if e.Campos[n] == nil && !e.campoListado(n) {
				e.CamposRetiradosNombre[r.viejo] = r.viejo // replacement gone: retired, not silent
				continue
			}
			e.aCampo[r.viejo], e.ObsoletosCampo[r.viejo] = n, n
			if r.pack {
				e.packCampo[r.viejo] = n
			}
			continue
		}
		n := e.TipoCanon(r.nuevo)
		if e.Tipos[n] == nil {
			e.NombresRetirados[r.viejo] = r.viejo
			continue
		}
		e.aTipo[r.viejo], e.Obsoletos[r.viejo] = n, n
		if r.pack {
			e.packTipo[r.viejo] = n
		}
		if len(r.campos) > 0 {
			e.heredados[r.viejo] = r.campos
		}
	}
	sort.Strings(e.Retirados)
	sort.Strings(e.CamposRetirados)
}

// RetiradoCampo: the key k names a field retired with no replacement (canonical, ok).
func (e *Esquema) RetiradoCampo(k string) (string, bool) {
	if c, ok := e.CamposRetiradosNombre[k]; ok {
		return c, true
	}
	if c := e.CampoCanon(k); slices.Contains(e.CamposRetirados, c) && e.Campos[c] == nil {
		return c, true
	}
	return "", false
}

// RetiradoTipo: the type name t (as written) names a type retired with no replacement.
func (e *Esquema) RetiradoTipo(t string) (string, bool) {
	t = strings.ToLower(t)
	if c, ok := e.NombresRetirados[t]; ok {
		return c, true
	}
	if c := e.TipoCanon(t); e.Tipos[c] == nil && slices.Contains(e.Retirados, c) {
		return c, true
	}
	return "", false
}

// campoListado: a key some type declares in «fields:» without a «@field» block.
func (e *Esquema) campoListado(c string) bool {
	for _, t := range e.Tipos {
		for _, f := range t.Campos {
			if e.CampoCanon(f) == c {
				return true
			}
		}
	}
	return false
}

// Códigos de los avisos de cambio de esquema (@schema-change, docs/schema_change.lnd).
const (
	// DiagObsoleto: the block uses a deprecated type or field name; it resolves to the new one.
	DiagObsoleto = "LND-CHG-101"
	// DiagRetirado: the block uses a type or field retired with no replacement.
	DiagRetirado = "LND-CHG-102"
)

// Avisos: deprecation warnings for one block, by the type and keys as written. Never errors:
// the block still indexes (a retired type as generic).
func (e *Esquema) Avisos(tipoCrudo string, props []lnd.Prop) []Diag {
	var out []Diag
	t := strings.ToLower(tipoCrudo)
	if n, ok := e.Obsoletos[t]; ok {
		out = append(out, Diag{DiagObsoleto, "", fmt.Sprintf("type %q is deprecated; use %s", tipoCrudo, n)})
	} else if c, ok := e.RetiradoTipo(t); ok {
		out = append(out, Diag{DiagRetirado, "", fmt.Sprintf("type %q is retired (%s, no replacement); it parses as generic", tipoCrudo, c)})
	}
	visto := map[string]bool{}
	for _, p := range props {
		if visto[p.K] {
			continue
		}
		visto[p.K] = true
		if n, ok := e.ObsoletosCampo[p.K]; ok {
			out = append(out, Diag{DiagObsoleto, p.K, fmt.Sprintf("field %q is deprecated; use %s", p.K, n)})
		} else if c, ok := e.RetiradoCampo(p.K); ok {
			out = append(out, Diag{DiagRetirado, p.K, fmt.Sprintf("field %q is retired (%s, no replacement)", p.K, c)})
		}
	}
	return out
}

// EntradaBase: one «baseline:» entry, «PATH#HASH»: workspace-relative file path and the
// block's anchor hash (12 hex). A bare HASH (written by 5bb50cf) has no path and matches by
// content only (backward compatibility).
type EntradaBase struct{ Ruta, Hash string }

func (x EntradaBase) String() string {
	if x.Ruta == "" {
		return x.Hash
	}
	return x.Ruta + "#" + x.Hash
}

func leerEntradaBase(s string) EntradaBase {
	if h := strings.LastIndex(s, "#"); h >= 0 {
		return EntradaBase{Ruta: s[:h], Hash: s[h+1:]}
	}
	return EntradaBase{Hash: s}
}

// LineaBase: the uses the tombstone of retired type or field canon recorded; ok=false when it
// has no «baseline:» (then every use is grandfathered). See indice.NewRetiredUses.
func (e *Esquema) LineaBase(kind, canon string) ([]EntradaBase, bool) {
	es, ok := e.lineaBase[kind+":"+canon]
	return es, ok
}

// ValidarDesde is Validar for a block written with type name crudo: when crudo is a name of a
// type retired with replaced_by, the retired type's fields count as declared too (QA b18).
func (e *Esquema) ValidarDesde(crudo, tipo string, props []lnd.Prop) []Diag {
	extra := e.heredados[strings.ToLower(crudo)]
	if len(extra) == 0 {
		return e.Validar(tipo, props)
	}
	var out []Diag
	for _, d := range e.Validar(tipo, props) {
		if d.Code == DiagCampo && slices.ContainsFunc(extra, func(f string) bool { return e.CampoCanon(f) == e.CampoCanon(d.Field) }) {
			continue
		}
		out = append(out, d)
	}
	return out
}

// Heredados: the fields a block written with type name crudo keeps from a type retired with
// replaced_by (nil if none).
func (e *Esquema) Heredados(crudo string) []string { return e.heredados[strings.ToLower(crudo)] }

// LegadoBase: a «baseline:» entry without path (written by 5bb50cf) of the tombstone of retired
// type or field Name (kind "type" or "field"). See LND-CHG-017.
type LegadoBase struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Hash string `json:"hash"`
}

// BaseLegado lists the path-less baseline entries of every tombstone, sorted (QA b23).
func (e *Esquema) BaseLegado() []LegadoBase {
	var out []LegadoBase
	for k, es := range e.lineaBase {
		kind, name, _ := strings.Cut(k, ":")
		for _, x := range es {
			if x.Ruta == "" {
				out = append(out, LegadoBase{kind, name, x.Hash})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Kind+out[i].Name+out[i].Hash < out[j].Kind+out[j].Name+out[j].Hash
	})
	return out
}
