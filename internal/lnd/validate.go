package lnd

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// RichDiag es un diagnóstico de validación RFC-04 con línea, columna e id de bloque.
type RichDiag struct {
	Linea   int    `json:"linea"`
	Columna int    `json:"columna"`
	ID      string `json:"id"`
	Nivel   string `json:"nivel"`
	Codigo  string `json:"codigo"`
	Mensaje string `json:"mensaje"`
}

// ValidateOpts controla el validador de uso individual (Apache-2.0).
// Los controles corporativos (DLP vía lacuna, firmado institucional de cabecera
// Ed25519/HMAC y proyección RBAC/UCAN/Cerbos) viven en la edición comercial.
type ValidateOpts struct {
	Strict     bool
	HMACKey    []byte // opcional: verifica header_hmac_sha256 en @baul local
	SkipSchema bool
	// Congelado: el archivo está en .lnd-baseline con el mismo sha256 (deuda
	// heredada). Solo con Strict: sus avisos no cuentan como error; un error
	// nunca se perdona. Lo rellena el trinquete (--estricto-nuevo).
	Congelado bool
}

// ValidateResult resume la validación de un documento .lnd.
type ValidateResult struct {
	Archivo      string     `json:"archivo,omitempty"`
	Bloques      int        `json:"bloques"`
	Errores      int        `json:"errores"`
	Avisos       int        `json:"avisos"`
	Diagnosticos []RichDiag `json:"diagnosticos"`
}

var (
	reMCPTokenLine = regexp.MustCompile(`^(\s*)(mcp_token(?:_read)?)\s*[:：]\s*(.*)$`)
	reSafeMCPVal   = regexp.MustCompile(`^(sha256:[0-9a-fA-F]{64}|secret://\S+|vault://\S+)$`)
	reHTMLTagEnd   = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9-]*(?:\s[^<>]*)?>$`)
	reURLAngleEnd  = regexp.MustCompile(`<https?://[^>\s]+>$`)
	reBacktickEnd  = regexp.MustCompile("`[^`]*>$")
	reRefParens    = regexp.MustCompile(`^@\(([^)\s]+)\)`)
)

func refLocal(val string) string {
	v := strings.TrimSpace(val)
	if m := reRefParens.FindStringSubmatch(v); m != nil {
		v = m[1]
	}
	if v == "" || strings.Contains(v, ".lnd") || strings.Contains(v, "/") || strings.Contains(v, "#") {
		return ""
	}
	return v
}

func lineaTruncada(raw string) int {
	s := strings.TrimRight(raw, " \t\r")
	if !strings.HasSuffix(s, ">") {
		return 0
	}
	st := strings.TrimLeft(s, " \t")
	if strings.HasPrefix(st, ">") && !strings.HasPrefix(st, ">|") {
		return 0
	}
	if reURLAngleEnd.MatchString(s) || reHTMLTagEnd.MatchString(s) {
		return 0
	}
	if strings.HasPrefix(st, "|") {
		return len(s)
	}
	if strings.Count(s, "**")%2 == 1 {
		return len(s)
	}
	if strings.HasSuffix(s, "->") || strings.HasSuffix(s, "=>") || strings.HasSuffix(s, "-->") || strings.HasSuffix(s, "==>") {
		return 0
	}
	if reBacktickEnd.MatchString(s) {
		return 0
	}
	return len(s)
}

func isMCPTokenPlaintext(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	return !reSafeMCPVal.MatchString(v)
}

// Validate valida un documento .lnd (edición individual Apache-2.0).
func Validate(src string, opts ValidateOpts) ValidateResult {
	doc := Parse(src)
	res := ValidateResult{
		Diagnosticos: []RichDiag{},
	}
	add := func(linea, col int, id, nivel, cod, msg string) {
		if col < 1 {
			col = 1
		}
		res.Diagnosticos = append(res.Diagnosticos, RichDiag{
			Linea:   linea,
			Columna: col,
			ID:      id,
			Nivel:   nivel,
			Codigo:  cod,
			Mensaje: msg,
		})
	}

	for _, d := range doc.Diags {
		add(d.Linea, 1, "", d.Nivel, d.Codigo, d.Msg)
	}
	for _, d := range doc.Estructura() {
		id := ""
		if d.Codigo == "LND-ESQ-001" {
			if m := regexp.MustCompile(`«([^»]+)»`).FindStringSubmatch(d.Msg); m != nil {
				id = m[1]
			}
		}
		add(d.Linea, 1, id, d.Nivel, d.Codigo, d.Msg)
	}

	idx := map[string]*Bloque{}
	for i := range doc.Bloques {
		b := &doc.Bloques[i]
		if b.Tipo == "md" {
			continue
		}
		res.Bloques++
		if b.Implicito {
			label := "@" + b.TipoCrudo
			if b.ID != "" {
				label += " " + b.ID
			}
			add(b.Linea, 1, b.ID, "aviso", "LND-SYN-004", fmt.Sprintf("%s se cierra sin «@@» (obligatorio en --strict)", label))
		}
		if b.ID != "" {
			if _, ok := idx[b.ID]; !ok {
				idx[b.ID] = b
			}
		}
	}

	enFence := false
	for i, raw := range doc.Lineas {
		ln := i + 1
		st := strings.TrimLeft(raw, " \t")
		if strings.HasPrefix(st, "```") {
			enFence = !enFence
			continue
		}
		if enFence || raw == "//" || strings.HasPrefix(raw, "// ") {
			continue
		}
		if col := lineaTruncada(raw); col > 0 {
			add(ln, col, "", "aviso", "LND-SYN-006", "Línea truncada terminada en «>» (posible copia de terminal sin cerrar «|» o «**»)")
		}
		if m := reMCPTokenLine.FindStringSubmatch(raw); m != nil {
			col := len(m[1]) + 1
			if isMCPTokenPlaintext(m[3]) {
				add(ln, col, "", "error", "LND-SEC-005", fmt.Sprintf("«%s:» en texto plano está prohibido (usa @baul con handle_id: vault://…)", m[2]))
			} else {
				add(ln, col, "", "info", "LND-DEP-001", fmt.Sprintf("«%s:» está deprecado en lnd-1.2; migra a un bloque @baul cifrado", m[2]))
			}
		}
	}

	// LND-VER-001: sin comentario de perfil en la cabecera. Se busca «profile:»
	// (o su nombre en es/zh) con un valor lnd-1.x o cw-1. Mismo criterio que el
	// validador de referencia; es un aviso «info».
	rePerfil := regexp.MustCompile(`(?i)(profile|perfil|规范)[:：]\s*(lnd-1(?:\.\d+)?|cw-1)\b`)
	perfil := false
	for _, c := range doc.Comentarios {
		if rePerfil.MatchString(c) {
			perfil = true
			break
		}
	}
	if !perfil {
		add(1, 1, "", "info", "LND-VER-001", "Sin comentario de perfil «// profile: lnd-1.2 · scope: … · suggested_views: …»")
	}

	reemp := map[string][]string{}
	reRel := regexp.MustCompile(`^(\S+)\s+@\(([^\s)]+)`)
	for i := range doc.Bloques {
		b := &doc.Bloques[i]
		if b.Tipo == "md" {
			continue
		}
		propLine := func(key string) int {
			c := CampoCanon(key)
			for j, p := range b.Props {
				if p.K == key || p.canon() == c {
					if j < len(b.lineasClave) {
						return b.lineasClave[j]
					}
					break
				}
			}
			return b.Linea
		}
		for _, r := range b.GetAll("rel") {
			m := reRel.FindStringSubmatch(r)
			if m == nil {
				add(propLine("rel"), 1, b.ID, "aviso", "LND-REF-004", fmt.Sprintf("rel mal formado «%s»", r))
			} else if (m[1] == "next" || m[1] == "siguiente") && idx[m[2]] == nil {
				add(propLine("rel"), 1, b.ID, "aviso", "LND-REF-001", fmt.Sprintf("rel «%s» apunta a «%s», que no existe en el documento", m[1], m[2]))
			}
		}
		for _, dv := range b.GetAll("depends_on") {
			for _, tok := range strings.FieldsFunc(dv, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
				tok = strings.TrimSuffix(strings.TrimPrefix(tok, "@("), ")")
				if tok != "" && idx[tok] == nil {
					add(propLine("depends_on"), 1, b.ID, "aviso", "LND-REF-002", fmt.Sprintf("depende apunta a «%s», que no existe en el documento", tok))
				}
			}
		}
		if b.Canon == "claim" || b.Tipo == "afirmacion" {
			for _, sv := range b.GetAll("source") {
				if ref := refLocal(sv); ref != "" && idx[ref] == nil {
					add(propLine("source"), 1, b.ID, "aviso", "LND-REF-003", fmt.Sprintf("fuente «%s» sin bloque @fuente en el documento", sv))
				}
			}
		}
		for _, fk := range []string{"fuente_ref", "source_ref"} {
			for _, sv := range b.GetAll(fk) {
				if ref := refLocal(sv); ref != "" && idx[ref] == nil {
					add(propLine(fk), 1, b.ID, "aviso", "LND-REF-011", fmt.Sprintf("«%s» apunta a «%s», que no existe en el documento", fk, sv))
				}
			}
		}
		for _, ak := range []string{"enmienda_sobre", "amends"} {
			for _, sv := range b.GetAll(ak) {
				if ref := refLocal(sv); ref != "" && idx[ref] == nil {
					add(propLine(ak), 1, b.ID, "aviso", "LND-REF-012", fmt.Sprintf("«%s» apunta a «%s», que no existe en el documento", ak, sv))
				}
			}
		}
		for _, rv := range b.GetAll("replaces") {
			for _, m := range regexp.MustCompile(`@\(([^\s)#]+)\)`).FindAllStringSubmatch(rv, -1) {
				ref := m[1]
				if idx[ref] == nil {
					add(propLine("replaces"), 1, b.ID, "aviso", "LND-REF-006", fmt.Sprintf("reemplaza apunta a «@(%s)», que no existe en el documento", ref))
				} else if b.ID != "" {
					reemp[b.ID] = append(reemp[b.ID], ref)
				}
			}
		}
		if b.Canon == "secret" || b.Tipo == "secret" {
			if b.Get("value") != "" || b.Get("valor") != "" {
				add(b.Linea, 1, b.ID, "error", "LND-SEC-002", "@secret con valor literal: guarda solo la referencia secret://… o usa @baul")
			}
		}
		if b.Tipo == "baul" || b.Tipo == "vault" {
			validateBaulBlock(b, opts.HMACKey, add)
		}
		if b.Canon == "decision" || b.Tipo == "decision" {
			validarDecision(b, propLine, add)
		}
	}

	done := map[string]bool{}
	for ini := range reemp {
		var path []string
		pos := map[string]int{}
		x := ini
		for len(reemp[x]) > 0 {
			if _, seen := pos[x]; seen {
				if !done[x] {
					ciclo := append(path[pos[x]:], x)
					for _, c := range ciclo {
						done[c] = true
					}
					ln := 1
					if blk := idx[x]; blk != nil {
						ln = blk.Linea
					}
					add(ln, 1, x, "error", "LND-REF-010", fmt.Sprintf("Ciclo en «reemplaza»: %s", strings.Join(ciclo, " → ")))
				}
				break
			}
			pos[x] = len(path)
			path = append(path, x)
			x = reemp[x][0]
		}
	}

	if !opts.SkipSchema {
		validateSchemaRFC05(doc, add)
	}

	sort.Slice(res.Diagnosticos, func(i, j int) bool {
		if res.Diagnosticos[i].Linea != res.Diagnosticos[j].Linea {
			return res.Diagnosticos[i].Linea < res.Diagnosticos[j].Linea
		}
		if res.Diagnosticos[i].Columna != res.Diagnosticos[j].Columna {
			return res.Diagnosticos[i].Columna < res.Diagnosticos[j].Columna
		}
		return res.Diagnosticos[i].Codigo < res.Diagnosticos[j].Codigo
	})

	errs := 0
	avisos := 0
	for _, d := range res.Diagnosticos {
		if d.Nivel == "aviso" || d.Nivel == "info" {
			avisos++
		}
		// Un error nunca se perdona. Con --estricto, un aviso cuenta como error
		// salvo que el archivo esté congelado en el baseline (trinquete).
		if d.Nivel == "error" || (opts.Strict && !opts.Congelado && (d.Nivel == "aviso" || d.Codigo == "LND-SYN-004")) {
			errs++
		}
	}
	res.Errores = errs
	res.Avisos = avisos
	return res
}
