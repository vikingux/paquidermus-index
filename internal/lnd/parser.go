// Package lnd es un parser genérico de LANDDY .lnd (perfil lnd-1.x).
// Sigue las mismas reglas de línea que lnd_check 1.2 (tools/lnd_check_v12.py).
// No conoce tipos de bloque: cualquier «@tipo id» se acepta; el conocimiento
// de tipos, alias y facetas vive en el esquema (paquete esquema).
package lnd

import (
	"regexp"
	"strings"
)

// Prop es una propiedad «clave: valor» o «clave:: … ::» en el orden del archivo.
// K es la clave tal como se escribió (ida y vuelta, diagnósticos); Canon es la clave
// canónica en inglés según el léxico (lexico.json), o K si no está en el léxico.
type Prop struct {
	K     string `json:"k"`
	V     string `json:"v"`
	Multi bool   `json:"m,omitempty"`
	Canon string `json:"-"`
}

func nuevaProp(k, v string, multi bool) Prop {
	return Prop{K: k, V: v, Multi: multi, Canon: CampoCanon(k)}
}

// Bloque es un «@tipo id … @@» o un tramo de Markdown suelto (Tipo "md").
type Bloque struct {
	Tipo        string   // tipo en minúsculas, tal cual (sin canonizar); se conserva para la ida y vuelta
	TipoCrudo   string   // tal como se escribió
	Canon       string   // nombre canónico en inglés (lexico.json); «tarea» → «task», «任务» → «task»
	ID          string   // vacío si no tiene
	Props       []Prop   // en orden; una clave repetida aparece varias veces
	Cuerpo      []string // líneas del cuerpo (sin escape)
	Comentarios []string
	Linea       int // primera línea (1-based)
	LineaFin    int // última línea que pertenece al bloque
	Sec         int // sección (cuenta de «---»)
	Implicito   bool
	// lineasAncla: líneas (1-based) que entran en el hash de ancla (ver HashAncla).
	lineasAncla []int
	// lineasClave: línea (1-based) de cada Prop, en el mismo orden (Rewrite cambia solo la clave).
	lineasClave []int
}

// Opciones del parser. El valor cero es exactamente el parser 1.2 (paridad con lnd_check_v12).
type Opciones struct {
	// Borrador14 activa los tipos cualificados «dominio.concepto» del borrador lnd-1.4 §5.1,
	// que pide el fixture L0-06 del kit. NO incluye «@tipo #id» ni la clave sintética «tipo-N»
	// del fixture L0-03: vienen de «lnd: 2» (SPEC.md raíz del kit §4.1), descartado.
	Borrador14 bool
	// AvisarAlias emite un info por cada nombre que no es el canónico inglés:
	// LND-TIP-001 tipo en español, LND-TIP-002 tipo en chino, LND-TIP-003 tipo con nombre
	// anterior, LND-KEY-004 clave en español o chino, LND-KEY-003 clave con nombre anterior.
	// Apagado por defecto: el corpus existente en español no debe llenarse de avisos.
	AvisarAlias bool
}

// Diag es un diagnóstico de sintaxis mínimo.
type Diag struct {
	Linea  int    `json:"linea"`
	Nivel  string `json:"nivel"`
	Codigo string `json:"codigo"`
	Msg    string `json:"mensaje"`
}

// Doc es el resultado de parsear un archivo.
type Doc struct {
	Intro       []string
	Comentarios []string
	Bloques     []Bloque
	Diags       []Diag
	Lineas      []string
}

var (
	reCtrl   = regexp.MustCompile("[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F\u200B-\u200F\u202A-\u202E\u2060-\u2064\u2066-\u2069\uFEFF]")
	reOpen   = regexp.MustCompile(`^[@＠]([A-Za-z_][\p{L}\p{N}_-]*|\p{Han}+)(?:\s+(\S+))?\s*$`)
	reOpen14 = regexp.MustCompile(`^[@＠]([a-z][a-z0-9-]*\.[a-z][a-z0-9_-]*|[A-Za-z_][\p{L}\p{N}_-]*|\p{Han}+)(?:\s+(\S+))?\s*$`)
	reCasi   = regexp.MustCompile(`^[@＠]([A-Za-z_][\p{L}\p{N}_-]*)\s+\S+\s+\S`)
	reKV     = regexp.MustCompile(`^([a-z_][\p{L}\p{N}_-]*|\p{Han}+)[:：][ \t]?(.*)$`)
	reML     = regexp.MustCompile(`^([a-z_][\p{L}\p{N}_-]*|\p{Han}+)(?:::|：：)\s*$`)
	reEsc    = regexp.MustCompile(`^\.+(@|＠|---|::|//)`)
	reMayus  = regexp.MustCompile(`^[A-Z][\p{L}\p{N}_-]*:\s`)
)

func unesc(l string) string {
	if reEsc.MatchString(l) {
		return l[1:]
	}
	return l
}

// Parse lee el texto de un .lnd con las reglas 1.2/1.3 (sin borrador 1.4).
// Nunca falla: lo que no entiende queda como texto.
func Parse(src string) *Doc { return ParseCon(src, Opciones{}) }

// ParseCon es Parse con opciones.
func ParseCon(src string, op Opciones) *Doc {
	open := reOpen
	if op.Borrador14 {
		open = reOpen14
	}
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	src = reCtrl.ReplaceAllString(src, "")
	lines := strings.Split(src, "\n")
	d := &Doc{Lineas: lines}
	var cur, loose *Bloque
	mode := ""
	ml, mlbuf, mlstart := "", []string(nil), 0
	sec, sep := 0, false
	diag := func(n int, nivel, cod, msg string) {
		d.Diags = append(d.Diags, Diag{n, nivel, cod, msg})
	}
	avisarClave := func(n int, k string) {
		if !op.AvisarAlias {
			return
		}
		switch c, id := Lex.Campo(k); id {
		case IdiomaES, IdiomaZH:
			diag(n, "info", "LND-KEY-004", "«"+k+"»: alias "+id+"; la clave canónica es «"+c+"»")
		case IdiomaLegacy:
			diag(n, "info", "LND-KEY-003", "«"+k+"»: nombre anterior; la clave canónica es «"+c+"»")
		}
	}
	closeCur := func(fin int, implicito bool) {
		if cur != nil {
			cur.LineaFin = fin
			cur.Implicito = implicito
			d.Bloques = append(d.Bloques, *cur)
		}
		cur, mode = nil, ""
	}
	closeLoose := func(fin int) {
		if loose != nil {
			for _, x := range loose.Cuerpo {
				if strings.TrimSpace(x) != "" {
					loose.LineaFin = fin
					d.Bloques = append(d.Bloques, *loose)
					break
				}
			}
			loose = nil
		}
	}
	for idx, line := range lines {
		i := idx + 1
		if ml != "" {
			if t := strings.TrimSpace(line); t == "::" || t == "：：" {
				cur.Props = append(cur.Props, nuevaProp(ml, strings.Join(mlbuf, "\n"), true))
				cur.lineasClave = append(cur.lineasClave, mlstart)
				ml, mlbuf = "", nil
			} else {
				mlbuf = append(mlbuf, unesc(line))
				cur.lineasAncla = append(cur.lineasAncla, i)
			}
			continue
		}
		if line == "//" || strings.HasPrefix(line, "// ") {
			c := ""
			if len(line) > 3 {
				c = line[3:]
			}
			if cur != nil {
				cur.Comentarios = append(cur.Comentarios, c)
				cur.lineasAncla = append(cur.lineasAncla, i)
			} else {
				d.Comentarios = append(d.Comentarios, c)
			}
			continue
		}
		if strings.HasPrefix(line, "//") {
			diag(i, "aviso", "LND-SYN-005", "«//» sin espacio: no es comentario")
		}
		t := strings.TrimSpace(line)
		if t == "@@" || t == "＠＠" {
			if cur == nil {
				diag(i, "error", "LND-SYN-001", "«@@» sin bloque abierto")
			}
			closeCur(i, false)
			continue
		}
		if t == "---" {
			closeCur(i-1, cur != nil)
			closeLoose(i - 1)
			sec++
			sep = true
			continue
		}
		if m := open.FindStringSubmatch(line); m != nil {
			closeCur(i-1, cur != nil)
			closeLoose(i - 1)
			cur = &Bloque{Tipo: strings.ToLower(m[1]), TipoCrudo: m[1], Canon: TipoCanon(m[1]), ID: m[2], Linea: i, Sec: sec, lineasAncla: []int{i}}
			if op.AvisarAlias {
				switch _, id := Lex.Tipo(m[1]); id {
				case IdiomaES:
					diag(i, "info", "LND-TIP-001", "@"+m[1]+": alias español; el nombre canónico es @"+cur.Canon)
				case IdiomaZH:
					diag(i, "info", "LND-TIP-002", "@"+m[1]+": alias chino (borrador); el nombre canónico es @"+cur.Canon)
				case IdiomaLegacy:
					diag(i, "info", "LND-TIP-003", "@"+m[1]+": nombre anterior; el nombre canónico es @"+cur.Canon)
				}
			}
			mode = "props"
			continue
		}
		if reCasi.MatchString(line) {
			diag(i, "aviso", "LND-SYN-003", "Parece apertura de bloque con más de un token: se toma como texto")
		}
		if cur != nil {
			if t != "" {
				cur.lineasAncla = append(cur.lineasAncla, i)
			}
			if mode == "props" {
				if t == "" {
					mode = "body"
					continue
				}
				if mm := reML.FindStringSubmatch(line); mm != nil {
					ml, mlstart = mm[1], i
					avisarClave(i, mm[1])
					continue
				}
				if kv := reKV.FindStringSubmatch(line); kv != nil {
					cur.Props = append(cur.Props, nuevaProp(kv[1], strings.TrimSpace(kv[2]), false))
					cur.lineasClave = append(cur.lineasClave, i)
					avisarClave(i, kv[1])
					continue
				}
				if reMayus.MatchString(line) {
					diag(i, "aviso", "LND-ESQ-003", "Clave con mayúscula inicial: no se lee como propiedad")
				}
				mode = "body"
			}
			cur.Cuerpo = append(cur.Cuerpo, unesc(line))
		} else if !sep && len(d.Bloques) == 0 {
			d.Intro = append(d.Intro, unesc(line))
		} else {
			if loose == nil {
				loose = &Bloque{Tipo: "md", TipoCrudo: "md", Canon: "md", Linea: i, Sec: sec}
			}
			loose.Cuerpo = append(loose.Cuerpo, unesc(line))
		}
	}
	if ml != "" {
		diag(mlstart, "error", "LND-SYN-002", "Valor multilínea «"+ml+"::» sin cierre «::»")
		// como en lnd_check: la propiedad abierta se pierde
	}
	closeCur(len(lines), cur != nil)
	closeLoose(len(lines))
	return d
}

// Texto devuelve las líneas fuente exactas del bloque.
func (d *Doc) Texto(b *Bloque) string {
	a, z := b.Linea, b.LineaFin
	if a < 1 {
		a = 1
	}
	if z > len(d.Lineas) {
		z = len(d.Lineas)
	}
	if z < a {
		return ""
	}
	return strings.Join(d.Lineas[a-1:z], "\n")
}

// Get devuelve el primer valor de una clave (o ""). La clave se compara por su canónico:
// Get("nombre"), Get("name") y Get("名称") leen la misma propiedad, se haya escrito como se haya escrito.
func (b *Bloque) Get(k string) string {
	c := CampoCanon(k)
	for _, p := range b.Props {
		if p.K == k || p.canon() == c {
			return p.V
		}
	}
	return ""
}

// GetAll devuelve todos los valores de una clave (repetida = lista), comparando por canónico.
func (b *Bloque) GetAll(k string) []string {
	c := CampoCanon(k)
	var out []string
	for _, p := range b.Props {
		if p.K == k || p.canon() == c {
			out = append(out, p.V)
		}
	}
	return out
}

// canon: la clave canónica (también para Props construidas a mano, sin Canon).
func (p Prop) canon() string {
	if p.Canon != "" {
		return p.Canon
	}
	return CampoCanon(p.K)
}

// Titulo devuelve el título «# …» de la introducción.
func (d *Doc) Titulo() string {
	for _, l := range d.Intro {
		if strings.HasPrefix(l, "# ") {
			return strings.TrimSpace(l[2:])
		}
	}
	return ""
}

var reHeadID = regexp.MustCompile(`^\s*id[:：]\s*([\w.-]+)`)
var rePerfil = regexp.MustCompile(`(?:perfil|profile|规范版本|规范)[:：]\s*(lnd-1(?:\.\d+)?|cw-1)\b`)

// DocID devuelve «// id: x» si existe.
func (d *Doc) DocID() string {
	for _, c := range d.Comentarios {
		for _, seg := range regexp.MustCompile(`\s+·\s+`).Split(c, -1) {
			if m := reHeadID.FindStringSubmatch(seg); m != nil {
				return m[1]
			}
		}
	}
	return ""
}

// Perfil devuelve el perfil declarado (lnd-1.1, cw-1…) o "".
func (d *Doc) Perfil() string {
	for _, c := range d.Comentarios {
		if m := rePerfil.FindStringSubmatch(c); m != nil {
			return m[1]
		}
	}
	return ""
}

var reAmbitoSeg = regexp.MustCompile(`^\s*(?:ámbito|ambito|scope|范围)[:：]\s*(.+?)\s*$`)

// Ambito devuelve el ámbito del documento: el segmento «ámbito:»/«scope:» del comentario de
// cabecera (1.2 §14) o la línea «ambito: x» de la introducción (dialecto del kit). "" si no hay.
func (d *Doc) Ambito() string {
	for _, c := range d.Comentarios {
		for _, seg := range regexp.MustCompile(`\s+·\s+`).Split(c, -1) {
			if m := reAmbitoSeg.FindStringSubmatch(seg); m != nil {
				return m[1]
			}
		}
	}
	for _, l := range d.Intro {
		if m := reAmbitoSeg.FindStringSubmatch(l); m != nil {
			return m[1]
		}
	}
	return ""
}
