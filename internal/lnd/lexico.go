package lnd

// Léxico único (v3): nombres de tipo de bloque y claves de campo en tres idiomas.
// Orden de idiomas (d-idiomas-1111): inglés canónico, español primer alias, chino
// simplificado (zh-Hans, borrador; d-a24-respuestas-1111) tercer alias. lexico.json es la fuente única; tipos-es-en.json (v2) queda como
// exportación derivada para las copias externas (lnd_check v13, kit) hasta que migren, y una
// prueba la compara con el léxico. El lector acepta en, es, zh y nombres anteriores; quien
// escriba debe emitir el canónico (Canon). Nunca se reescribe un archivo del usuario al leer.

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed lexico.json
var LexicoJSON []byte

// Idioma de un nombre leído.
const (
	IdiomaEN     = "en"     // canónico
	IdiomaES     = "es"     // alias español
	IdiomaZH     = "zh"     // alias chino simplificado, zh-Hans (borrador, pendiente de revisión)
	IdiomaLegacy = "legacy" // nombre anterior que se sigue aceptando
)

// EntradaLexico: un tipo o una clave. ES[0] es la grafía española preferida.
// Todo nombre zh lleva su estado de revisión (NombreZH): solo resuelve desde «eval-passed».
type EntradaLexico struct {
	EN      string     `json:"en"`
	ES      []string   `json:"es"`
	ZH      []NombreZH `json:"zh"`
	Legacy  []string   `json:"former,omitempty"`
	Familia string     `json:"family,omitempty"`
	Origen  string     `json:"origin,omitempty"`
}

// NombreZH: un nombre zh-Hans, su estado de revisión y su procedencia.
type NombreZH struct {
	Name   string `json:"name"`
	Review string `json:"review"`
	Kind   string `json:"kind"`
}

// Estados de revisión de un nombre zh (d-a24-respuestas-1111; relayed 2026-11-11, round 2):
// primero un eval automático (OpenRouter), después un revisor nativo. Vale para todos los
// nombres zh, también los heredados de keywords.json.
const (
	ReviewPendingEval    = "pending-eval"    // no se carga; solo se comprueba que no choque
	ReviewEvalPassed     = "eval-passed"     // pasó el eval: se carga (borrador)
	ReviewNativeApproved = "native-approved" // aprobado por un nativo: se carga
)

// Procedencia de un nombre zh.
const (
	ZHInherited = "inherited" // traducción automática heredada (keywords.json 1.2, registro)
	ZHCandidate = "candidate" // nombre nuevo para una clave que no tenía zh
	ZHFormer    = "former"    // nombre zh anterior: cargado, se lee como nombre anterior
)

// ZHCargado indica si el lector usa un nombre zh con ese estado.
func ZHCargado(review string) bool {
	return review == ReviewEvalPassed || review == ReviewNativeApproved
}

// ZHActivos: los nombres zh que el lector carga (sin los anteriores), en orden; el primero
// es el que se escribe en un archivo en chino.
func (e EntradaLexico) ZHActivos() []string {
	var out []string
	for _, z := range e.ZH {
		if ZHCargado(z.Review) && z.Kind != ZHFormer {
			out = append(out, z.Name)
		}
	}
	return out
}

// EntradaTipo es la vista v2 de un tipo (en, es, familia, alias no chinos).
type EntradaTipo struct {
	EN      string
	ES      string
	Familia string
	Origen  string
	Alias   []string
	ZH      []string
}

// Lexico cargado y resuelto.
type Lexico struct {
	Version    int               `json:"version"`
	Registro   string            `json:"registry"`
	Reservados map[string]string `json:"reserved"`
	Tipos      []EntradaLexico   `json:"types"`
	Campos     []EntradaLexico   `json:"fields"`
	// Cabecera: claves reservadas del comentario de perfil del archivo («// profile: … · scope: …»);
	// Vistas: nombres de suggested_views. Las dos vienen de keywords.json (lnd_check v12).
	Cabecera []EntradaLexico   `json:"header"`
	Vistas   []EntradaLexico   `json:"views"`
	tipo     map[string]nombre // minúsculas → canónico
	campo    map[string]nombre // tal cual (las claves distinguen mayúsculas) → canónico
	cab      map[string]nombre
	vista    map[string]nombre // minúsculas
	esTipo   map[string]string // canónico → es preferido
	esCampo  map[string]string
	esCab    map[string]string
	esVista  map[string]string
	// pendTipo, pendCampo: nombres zh que esperan el eval (nombre normalizado → canónico).
	pendTipo  map[string]string
	pendCampo map[string]string
}

type nombre struct{ canon, idioma string }

// CargarLexico lee un léxico v3. Un nombre que apunta a dos entradas distintas del mismo
// espacio (tipos o campos), en cualquier idioma, es error; también un reservado usado como tipo.
func CargarLexico(raw []byte) (*Lexico, error) {
	l := &Lexico{}
	if err := json.Unmarshal(raw, l); err != nil {
		return nil, fmt.Errorf("lexico ilegible: %w", err)
	}
	if l.Version != 3 {
		return nil, fmt.Errorf("lexico: version %d, se espera 3", l.Version)
	}
	var err error
	if l.tipo, l.esTipo, l.pendTipo, err = indexar("tipos", l.Tipos, strings.ToLower); err != nil {
		return nil, err
	}
	if l.campo, l.esCampo, l.pendCampo, err = indexar("campos", l.Campos, func(s string) string { return s }); err != nil {
		return nil, err
	}
	if l.cab, l.esCab, _, err = indexar("header", l.Cabecera, func(s string) string { return s }); err != nil {
		return nil, err
	}
	if l.vista, l.esVista, _, err = indexar("views", l.Vistas, strings.ToLower); err != nil {
		return nil, err
	}
	for k := range l.Reservados {
		if n, choca := l.tipo[strings.ToLower(k)]; choca {
			return nil, fmt.Errorf("lexico: «%s» es reservado y nombre del tipo %s a la vez", k, n.canon)
		}
	}
	return l, nil
}

func indexar(espacio string, es []EntradaLexico, norm func(string) string) (map[string]nombre, map[string]string, map[string]string, error) {
	m, pref := map[string]nombre{}, map[string]string{}
	pendientes := map[string]string{}
	poner := func(n, canon, idioma string) error {
		k := norm(strings.TrimSpace(n))
		if k == "" {
			return fmt.Errorf("lexico %s: nombre vacío en %s", espacio, canon)
		}
		if o, ok := m[k]; ok && o.canon != canon {
			return fmt.Errorf("lexico %s: choque, «%s» es de %s (%s) y de %s (%s)", espacio, n, o.canon, o.idioma, canon, idioma)
		}
		if o, ok := m[k]; ok && o.idioma == IdiomaEN {
			return nil // en == es («ascii»): gana el canónico
		}
		m[k] = nombre{canon, idioma}
		return nil
	}
	for _, e := range es {
		if e.EN == "" || e.EN != norm(e.EN) {
			return nil, nil, nil, fmt.Errorf("lexico %s: canónico «%s» vacío o no normalizado", espacio, e.EN)
		}
		if o, ok := m[e.EN]; ok {
			return nil, nil, nil, fmt.Errorf("lexico %s: choque, «%s» canónico y alias de %s", espacio, e.EN, o.canon)
		}
		m[e.EN] = nombre{e.EN, IdiomaEN}
	}
	for _, e := range es {
		for _, grupo := range []struct {
			idioma string
			ns     []string
		}{{IdiomaES, e.ES}, {IdiomaLegacy, e.Legacy}} {
			for _, n := range grupo.ns {
				if err := poner(n, e.EN, grupo.idioma); err != nil {
					return nil, nil, nil, err
				}
			}
		}
		for _, z := range e.ZH {
			if z.Kind != ZHInherited && z.Kind != ZHCandidate && z.Kind != ZHFormer {
				return nil, nil, nil, fmt.Errorf("lexico %s: zh «%s» de %s: kind «%s» no es %s, %s ni %s", espacio, z.Name, e.EN, z.Kind, ZHInherited, ZHCandidate, ZHFormer)
			}
			switch {
			case ZHCargado(z.Review):
				id := IdiomaZH
				if z.Kind == ZHFormer {
					id = IdiomaLegacy
				}
				if err := poner(z.Name, e.EN, id); err != nil {
					return nil, nil, nil, err
				}
			case z.Review != ReviewPendingEval:
				return nil, nil, nil, fmt.Errorf("lexico %s: zh «%s» de %s: review «%s» no es %s, %s ni %s", espacio, z.Name, e.EN, z.Review, ReviewPendingEval, ReviewEvalPassed, ReviewNativeApproved)
			}
		}
		if len(e.ES) > 0 {
			pref[e.EN] = e.ES[0]
		}
	}
	for _, e := range es { // zh pendientes: no resuelven, pero no pueden chocar con nada
		for _, z := range e.ZH {
			if ZHCargado(z.Review) {
				continue
			}
			k := norm(z.Name)
			if o, ok := m[k]; ok && o.canon != e.EN {
				return nil, nil, nil, fmt.Errorf("lexico %s: zh pendiente «%s» de %s choca con %s", espacio, z.Name, e.EN, o.canon)
			}
			if o, ok := pendientes[k]; ok && o != e.EN {
				return nil, nil, nil, fmt.Errorf("lexico %s: zh pendiente «%s» en %s y en %s", espacio, z.Name, o, e.EN)
			}
			pendientes[k] = e.EN
		}
	}
	return m, pref, pendientes, nil
}

// Tipo resuelve un nombre de tipo: canónico e idioma en que se escribió ("" si no está).
// «dominio.concepto» (borrador 1.4 §5.1) traduce solo el concepto.
func (l *Lexico) Tipo(t string) (string, string) {
	t = strings.ToLower(t)
	if n, ok := l.tipo[t]; ok {
		return n.canon, n.idioma
	}
	if i := strings.IndexByte(t, '.'); i > 0 {
		if n, ok := l.tipo[t[i+1:]]; ok {
			return t[:i+1] + n.canon, n.idioma
		}
	}
	return t, ""
}

// Campo resuelve una clave de campo: canónico e idioma ("" si no está: vuelve tal cual).
func (l *Lexico) Campo(k string) (string, string) {
	if n, ok := l.campo[k]; ok {
		return n.canon, n.idioma
	}
	return k, ""
}

// Cabecera resuelve una clave del comentario de perfil («perfil», «ámbito», «范围»…).
func (l *Lexico) ClaveCabecera(k string) (string, string) {
	if n, ok := l.cab[k]; ok {
		return n.canon, n.idioma
	}
	return k, ""
}

// Vista resuelve un nombre de vista sugerida («tablero» → «board»).
func (l *Lexico) Vista(v string) (string, string) {
	if n, ok := l.vista[strings.ToLower(v)]; ok {
		return n.canon, n.idioma
	}
	return v, ""
}

// ZHPendiente indica si n es un nombre zh del léxico que todavía no pasó el eval, como
// tipo (tipo=true) o como clave. El esquema no lo registra como alias aunque una capa
// (p. ej. el registro lnd-esquema.lnd, con hash fijo) lo declare.
func (l *Lexico) ZHPendiente(n string, tipo bool) bool {
	if tipo {
		_, ok := l.pendTipo[strings.ToLower(strings.TrimSpace(n))]
		return ok
	}
	_, ok := l.pendCampo[strings.TrimSpace(n)]
	return ok
}

// Lex es el léxico embebido. Un choque en lexico.json detiene el programa al arrancar.
var Lex *Lexico

var (
	// TablaTipos: vista v2 de los tipos, en el orden del archivo.
	TablaTipos []EntradaTipo
	// Reservados: nombres que no son alias de ningún tipo (p. ej. «cita», la cita/ancla del
	// borrador 1.4 §15.2). Un @cita es un tipo desconocido más.
	Reservados map[string]string
)

func init() {
	l, err := CargarLexico(LexicoJSON)
	if err != nil {
		panic("lnd: " + err.Error())
	}
	usarLexico(l)
}

// usarLexico instala l como léxico activo y rehace las vistas derivadas (las pruebas
// instalan un léxico con zh en eval-passed).
func usarLexico(l *Lexico) {
	Lex = l
	Reservados = Lex.Reservados
	TablaTipos = nil
	for _, e := range Lex.Tipos {
		v := EntradaTipo{EN: e.EN, ES: e.EN, Familia: e.Familia, Origen: e.Origen, ZH: e.ZHActivos()}
		if len(e.ES) > 0 {
			v.ES = e.ES[0]
		}
		v.Alias = append(v.Alias, e.Legacy...) // los nombres zh anteriores viven en ZH, no aquí
		TablaTipos = append(TablaTipos, v)
	}
	initZH()
}

// HuellaLexico: sha256 del léxico embebido (para comparar copias).
func HuellaLexico() string {
	h := sha256.Sum256(LexicoJSON)
	return hex.EncodeToString(h[:])
}

// TipoCanon devuelve el nombre canónico (inglés) de un tipo; un tipo fuera del léxico
// vuelve tal cual, en minúsculas (un tipo desconocido nunca es error, 1.3 §6).
func TipoCanon(t string) string { c, _ := Lex.Tipo(t); return c }

// TipoES devuelve el nombre español preferido de un tipo canónico (o el mismo).
func TipoES(canon string) string {
	if s, ok := Lex.esTipo[canon]; ok {
		return s
	}
	return canon
}

// EsAliasES indica si el tipo escrito es un alias español de un canónico distinto
// (un nombre anterior como «profile» no cuenta: no es español).
func EsAliasES(t string) bool { _, id := Lex.Tipo(t); return id == IdiomaES }

// EsReservado indica si un nombre está reservado y no puede ser alias de tipo.
func EsReservado(t string) bool { _, ok := Reservados[strings.ToLower(t)]; return ok }

// CampoCanon devuelve la clave canónica (inglés) de un campo; fuera del léxico, tal cual.
func CampoCanon(k string) string { c, _ := Lex.Campo(k); return c }

// CampoES devuelve la clave española preferida de un campo canónico (o la misma).
func CampoES(canon string) string {
	if s, ok := Lex.esCampo[canon]; ok {
		return s
	}
	return canon
}
