package lnd

// lnd-1.3: perfil del lector, diagnósticos de estructura (§2, §9), hash de ancla (§15)
// y resolución de citas. Las piezas marcadas «borrador 1.4» solo existen para correr los
// fixtures de conformidad del kit (tests/conformance/fixtures.json); no son lnd-1.3.

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
)

// Lector es el perfil más nuevo que este parser conoce.
const Lector = "lnd-1.3"

var rePerfilNum = regexp.MustCompile(`^lnd-(\d+)(?:\.(\d+))?$`)

// PerfilNum: «lnd-1.3» → (1,3,true); «lnd-1» y «cw-1» → (1,0,true); otro → (0,0,false).
func PerfilNum(p string) (int, int, bool) {
	if p == "cw-1" {
		return 1, 0, true
	}
	m := rePerfilNum.FindStringSubmatch(p)
	if m == nil {
		return 0, 0, false
	}
	a, _ := strconv.Atoi(m[1])
	b := 0
	if m[2] != "" {
		b, _ = strconv.Atoi(m[2])
	}
	return a, b, true
}

// Estructura devuelve los diagnósticos de estructura que no salen del parseo línea a línea:
// LND-ESQ-001 id duplicado, LND-ESQ-004 sin «# Título» y
// LND-VER-003 (info) si el perfil declarado es más nuevo que Lector.
func (d *Doc) Estructura() []Diag {
	var out []Diag
	if d.Titulo() == "" {
		out = append(out, Diag{1, "aviso", "LND-ESQ-004", "Falta el título «# …» en la introducción"})
	}
	if a, b, ok := PerfilNum(d.Perfil()); ok && (a > 1 || (a == 1 && b > 3)) {
		out = append(out, Diag{1, "info", "LND-VER-003", "Perfil «" + d.Perfil() + "» más nuevo que este lector (" + Lector + "): se parsea igual"})
	}
	visto := map[string]int{}
	for i := range d.Bloques {
		b := &d.Bloques[i]
		k := b.ID
		if b.Tipo == "md" || k == "" {
			continue
		}
		if l, ok := visto[k]; ok {
			out = append(out, Diag{b.Linea, "error", "LND-ESQ-001", "id duplicado «" + k + "» (también en la línea " + strconv.Itoa(l) + ")"})
			continue
		}
		visto[k] = b.Linea
	}
	return out
}

// HashAncla: 12 hex del sha256 del texto fuente del bloque, con la definición que fijan los
// fixtures L3 (y el parser del kit): líneas del bloque sin espacios finales, sin líneas en
// blanco fuera de valores «::», sin «@@» y sin el «::» de cierre. OJO: no es el hash que hoy
// guarda el índice (bloque.hash = sha256 de Texto(b), que incluye «@@» y líneas en blanco);
// cambiar el índice a esta definición deja «stale» las anclas ya emitidas. Ver NOTAS_crimeo_1111.
func (d *Doc) HashAncla(b *Bloque) string {
	ls := make([]string, 0, len(b.lineasAncla))
	for _, n := range b.lineasAncla {
		if n >= 1 && n <= len(d.Lineas) {
			ls = append(ls, strings.TrimRight(d.Lineas[n-1], " \t"))
		}
	}
	h := sha256.Sum256([]byte(strings.Join(ls, "\n")))
	return hex.EncodeToString(h[:])[:12]
}

// Estados de una cita.
const (
	CitaOK        = "ok"
	CitaStale     = "stale"
	CitaMissing   = "missing"
	CitaInvalid   = "invalid"
	CitaAddress   = "address"   // borrador 1.4 / fixture L3-02: cita sin h:, dirección y no ancla
	CitaTombstone = "tombstone" // borrador 1.4 §15.4
)

var (
	reCita14  = regexp.MustCompile(`^(?:(\S+)\s*·\s*)?@([a-z0-9._-]+)\s+([a-z0-9._-]+)(?:\s*·\s*h:([0-9a-f]{12}))?$`)
	reAncla13 = regexp.MustCompile(`^([^#@]+)#([^#@]+)@([0-9a-fA-F]{12})$`)
	rePct     = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)
)

// ResolverCita resuelve una cita contra un documento ya parseado. Acepta el ancla 1.3
// «RUTA#ID@HASH» (RUTA debe ser docNombre si se da) y la cita del borrador 1.4
// «[doc ·] @tipo id [· h:12hex]». El tipo de la cita no se compara (igual que el kit).
func ResolverCita(d *Doc, docNombre, cita string) string {
	var bloques []*Bloque
	for i := range d.Bloques {
		if d.Bloques[i].Tipo != "md" {
			bloques = append(bloques, &d.Bloques[i])
		}
	}
	c := strings.TrimSpace(cita)
	var id, h string
	if m := reCita14.FindStringSubmatch(c); m != nil {
		if m[1] != "" && docNombre != "" && m[1] != docNombre {
			return CitaMissing
		}
		id, h = m[3], m[4]
	} else if a := reAncla13.FindStringSubmatch(c); a != nil {
		if docNombre != "" && a[1] != docNombre {
			return CitaMissing
		}
		h = strings.ToLower(a[3])
		if strings.HasPrefix(a[2], "~") {
			n, err := strconv.Atoi(a[2][1:])
			if err != nil {
				return CitaInvalid
			}
			if n < 0 || n >= len(bloques) {
				return CitaMissing
			}
			if d.HashAncla(bloques[n]) == h {
				return CitaOK
			}
			return CitaStale
		}
		id = rePct.ReplaceAllStringFunc(a[2], func(x string) string {
			v, _ := strconv.ParseUint(x[1:], 16, 8)
			return string([]byte{byte(v)})
		})
	} else {
		return CitaInvalid
	}
	for _, b := range bloques {
		if b.ID == id && b.Canon != "tombstone" {
			if h == "" {
				return CitaAddress
			}
			if d.HashAncla(b) == h {
				return CitaOK
			}
			return CitaStale
		}
	}
	for _, b := range bloques {
		if b.Canon == "tombstone" && b.ID == id {
			if th := b.Get("hash"); h != "" && th != "" && th != h {
				return CitaMissing // tumba de otra versión
			}
			return CitaTombstone
		}
	}
	return CitaMissing
}
