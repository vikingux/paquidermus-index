package lnd

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// AttrType define el tipo de dato validado por el registro de atributos (RFC-05).
type AttrType string

const (
	TypeText     AttrType = "text"
	TypeBool     AttrType = "bool"
	TypeInt      AttrType = "int"
	TypeFloat01  AttrType = "float01"
	TypeDate     AttrType = "date"
	TypeHTTPS    AttrType = "url_https"
	TypeHex64    AttrType = "hex64"
	TypeSHA256   AttrType = "sha256"
	TypeVaultURI AttrType = "vault_uri"
	TypeEnum     AttrType = "enum"
)

// AttrSpec describe una propiedad oficial en el registro tipado (RFC-05).
type AttrSpec struct {
	Canon      string
	Type       AttrType
	EnumValues []string
	Repeatable bool
	Blocks     []string
	Ext        string
}

// KnownExtensions lista las extensiones aditivas oficiales del perfil lnd-1.2.
var KnownExtensions = map[string]bool{
	"paquidermus/v1": true,
	"ontologia/v1":   true,
	"forense/v1":     true,
	"seguridad/v1":   true,
	"skills/v1":      true,
}

// AttributeRegistry contiene las definiciones tipadas del perfil base lnd-1.2 (Apache-2.0).
var AttributeRegistry = []AttrSpec{
	// RFC-01 (@baul interoperable)
	{Canon: "handle_id", Type: TypeVaultURI, Repeatable: false, Blocks: []string{"baul", "vault"}},
	{Canon: "formato", Type: TypeEnum, EnumValues: []string{"age-v1-armor"}, Repeatable: false, Blocks: []string{"baul", "vault"}},
	{Canon: "desbloqueo", Type: TypeEnum, EnumValues: []string{"yubikey_piv", "cli_tty", "fd_socket"}, Repeatable: false, Blocks: []string{"baul", "vault"}},
	{Canon: "politica_aad", Type: TypeText, Repeatable: false, Blocks: []string{"baul", "vault"}},
	{Canon: "header_hmac_sha256", Type: TypeHex64, Repeatable: false, Blocks: []string{"baul", "vault"}},
	{Canon: "destinatarios", Type: TypeText, Repeatable: true, Blocks: []string{"baul", "vault"}},
	// Agilidad criptográfica (fase 2 del plan): sin estos metadatos no se puede
	// rotar el algoritmo ni rechazar un downgrade silencioso.
	{Canon: "perfil_cripto", Type: TypeEnum, EnumValues: []string{"age-x25519-v1", "age-hybrid-x25519mlkem-v1"}, Repeatable: false, Blocks: []string{"baul", "vault"}},
	{Canon: "kid", Type: TypeText, Repeatable: false, Blocks: []string{"baul", "vault"}},
	{Canon: "rot_epoch", Type: TypeInt, Repeatable: false, Blocks: []string{"baul", "vault"}},
	{Canon: "aad_binding", Type: TypeText, Repeatable: false, Blocks: []string{"baul", "vault"}},
	// Núcleo lnd-1.1 / lnd-1.2
	{Canon: "confidence", Type: TypeFloat01, Repeatable: false},
	{Canon: "uses", Type: TypeInt, Repeatable: false, Blocks: []string{"experience", "experiencia"}},
	{Canon: "level", Type: TypeInt, Repeatable: false, Blocks: []string{"heading", "encabezado"}},
	{Canon: "date", Type: TypeDate, Repeatable: false},
	{Canon: "src", Type: TypeHTTPS, Repeatable: false, Blocks: []string{"iframe", "image", "imagen", "embed"}},
	{Canon: "hash", Type: TypeSHA256, Repeatable: false},
	// Extensiones aditivas declaradas con ext:
	{Canon: "capa_mdl", Type: TypeEnum, EnumValues: []string{"Structural", "Semantic", "Business", "Operational", "Behavioral"}, Repeatable: false, Ext: "ontologia/v1"},
	{Canon: "nodo_evo", Type: TypeEnum, EnumValues: []string{"Term", "Mapping", "Constraint", "Evidence"}, Repeatable: false, Ext: "ontologia/v1"},
	{Canon: "evo_modo", Type: TypeEnum, EnumValues: []string{"rolling_trajectory", "fixed_split"}, Repeatable: false, Ext: "ontologia/v1"},
	{Canon: "ambito_temporal", Type: TypeEnum, EnumValues: []string{"efimero_sesion", "permanente"}, Repeatable: false, Ext: "ontologia/v1"},
	{Canon: "sha256_original", Type: TypeHex64, Repeatable: false, Blocks: []string{"source", "fuente"}, Ext: "forense/v1"},
	{Canon: "pagina", Type: TypeInt, Repeatable: false, Ext: "forense/v1"},
	{Canon: "puro", Type: TypeBool, Repeatable: false, Blocks: []string{"code", "codigo"}, Ext: "skills/v1"},
	{Canon: "timeout_ms", Type: TypeInt, Repeatable: false, Blocks: []string{"code", "codigo"}, Ext: "skills/v1"},
}

var (
	reExtSeg   = regexp.MustCompile(`^\s*(?:ext|extensiones|extensions)[:：]\s*(.+?)\s*$`)
	reDateISO  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2})?(?:Z|[+-]\d{2}:\d{2})?)?$`)
	reSHA256V  = regexp.MustCompile(`^(?:sha256[:-])?[0-9a-fA-F]{64}$|^sha256-[A-Za-z0-9+/]{43}=$`)
	reSplitSep = regexp.MustCompile(`\s+·\s+`)
)

// Extensiones devuelve las extensiones declaradas en los comentarios de cabecera `// ... · ext: a, b`.
func (d *Doc) Extensiones() []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range d.Comentarios {
		for _, seg := range reSplitSep.Split(c, -1) {
			if m := reExtSeg.FindStringSubmatch(seg); m != nil {
				for _, part := range strings.FieldsFunc(m[1], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '·' }) {
					e := strings.TrimSpace(part)
					if e != "" && !seen[e] {
						seen[e] = true
						out = append(out, e)
					}
				}
			}
		}
	}
	return out
}

func lookupAttrSpec(key string) *AttrSpec {
	ck := CampoCanon(key)
	for i := range AttributeRegistry {
		s := &AttributeRegistry[i]
		if s.Canon == key || s.Canon == ck {
			return s
		}
	}
	return nil
}

func blockAllowed(spec *AttrSpec, b *Bloque) bool {
	if len(spec.Blocks) == 0 {
		return true
	}
	for _, allowed := range spec.Blocks {
		if b.Tipo == allowed || b.Canon == allowed {
			return true
		}
	}
	return false
}

func checkAttrValue(spec *AttrSpec, val string) (bool, string) {
	v := strings.TrimSpace(val)
	if v == "" {
		return true, ""
	}
	switch spec.Type {
	case TypeText:
		return true, ""
	case TypeBool:
		low := strings.ToLower(v)
		if low == "true" || low == "false" || low == "si" || low == "sí" || low == "no" {
			return true, ""
		}
		return false, "se esperaba booleano (true|false|si|no)"
	case TypeInt:
		if _, err := strconv.Atoi(v); err == nil {
			return true, ""
		}
		return false, "se esperaba entero"
	case TypeFloat01:
		f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64)
		if err == nil && f >= 0 && f <= 1 {
			return true, ""
		}
		return false, "se esperaba número entre 0 y 1"
	case TypeDate:
		if reDateISO.MatchString(v) {
			return true, ""
		}
		return false, "se esperaba fecha ISO YYYY-MM-DD"
	case TypeHTTPS:
		u, err := url.Parse(v)
		if err == nil && u.Scheme == "https" && u.Host != "" {
			return true, ""
		}
		return false, "se esperaba URL https://"
	case TypeHex64:
		if reHex64.MatchString(v) {
			return true, ""
		}
		return false, "se esperaba cadena hexadecimal de 64 caracteres"
	case TypeSHA256:
		if reSHA256V.MatchString(v) {
			return true, ""
		}
		return false, "se esperaba sha256 válido"
	case TypeVaultURI:
		if reVaultHandle.MatchString(v) {
			return true, ""
		}
		return false, "se esperaba URI opaca vault://..."
	case TypeEnum:
		for _, allowed := range spec.EnumValues {
			if v == allowed {
				return true, ""
			}
		}
		return false, fmt.Sprintf("valor permitido: %s", strings.Join(spec.EnumValues, " | "))
	}
	return true, ""
}

func validateSchemaRFC05(doc *Doc, add func(linea, col int, id, nivel, cod, msg string)) {
	exts := map[string]bool{}
	for _, e := range doc.Extensiones() {
		exts[e] = true
		if !KnownExtensions[e] {
			add(1, 1, "", "info", "LND-EXT-001", fmt.Sprintf("Extensión desconocida «%s»: se conserva sin validar sus atributos propios", e))
		}
	}
	for i := range doc.Bloques {
		b := &doc.Bloques[i]
		if b.Tipo == "md" {
			continue
		}
		counts := map[string]int{}
		for j, p := range b.Props {
			spec := lookupAttrSpec(p.K)
			if spec == nil {
				continue
			}
			if spec.Ext != "" && !exts[spec.Ext] {
				continue
			}
			ln := b.Linea
			if j < len(b.lineasClave) {
				ln = b.lineasClave[j]
			}
			if !blockAllowed(spec, b) {
				add(ln, 1, b.ID, "aviso", "LND-ATTR-001", fmt.Sprintf("Atributo «%s» no permitido en @%s (permitido en: %s)", p.K, b.TipoCrudo, strings.Join(spec.Blocks, ", ")))
			}
			if ok, hint := checkAttrValue(spec, p.V); !ok {
				add(ln, 1, b.ID, "aviso", "LND-ATTR-002", fmt.Sprintf("Atributo «%s» con valor inválido %q (%s)", p.K, p.V, hint))
			}
			counts[spec.Canon]++
			if !spec.Repeatable && counts[spec.Canon] > 1 {
				add(ln, 1, b.ID, "aviso", "LND-ATTR-003", fmt.Sprintf("Atributo «%s» repetido pero no es repetible según el registro", p.K))
			}
		}
	}
}
