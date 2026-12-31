package lnd

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	reScoreDecision = regexp.MustCompile(`^\d+([.,]\d+)?(\s*/\s*\d+)?$`)
	reRefEnSource   = regexp.MustCompile(`@\(([^\s)]+)\)`)
)

// opcionesDecision separa las opciones de @decision: por « · » (forma
// preferida) o por «|».
func opcionesDecision(v string) []string {
	var partes []string
	if strings.Contains(v, "|") {
		partes = strings.Split(v, "|")
	} else {
		partes = regexp.MustCompile(`\s+·\s+`).Split(v, -1)
	}
	out := make([]string, 0, len(partes))
	for _, o := range partes {
		if s := strings.TrimSpace(o); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// validarDecision aplica las reglas del bloque @decision (LND-DEC-001..008),
// las mismas que el validador de referencia: sin ellas el validador Go
// aprobaba en silencio 255 avisos que el de Python sí ve.
func validarDecision(b *Bloque, propLine func(string) int, add func(linea, col int, id, nivel, cod, msg string)) {
	ops := opcionesDecision(b.Get("options"))
	if b.Get("question") == "" {
		add(b.Linea, 1, b.ID, "aviso", "LND-DEC-001", "@decision sin «question»")
	}
	if len(ops) < 2 {
		add(b.Linea, 1, b.ID, "aviso", "LND-DEC-002", "@decision con menos de dos «options» (sepáralas con « · » o «|»)")
	}
	enOpciones := func(x string) bool {
		for _, o := range ops {
			if o == x {
				return true
			}
		}
		return false
	}

	// criterion: «nombre | peso | nota opción 1 | …», una nota por opción
	reCriterion := regexp.MustCompile(`^\s*([^|]+)\|\s*([^|]+)\|`)
	for _, c := range b.GetAll("criterion") {
		x := strings.Split(c, "|")
		for i := range x {
			x[i] = strings.TrimSpace(x[i])
		}
		ok := false
		if m := reCriterion.FindStringSubmatch(c); m != nil && len(x) >= 2 {
			if _, err := strconv.ParseFloat(strings.ReplaceAll(x[1], ",", "."), 64); err == nil {
				ok = len(x)-2 == len(ops)
			}
		}
		if !ok {
			q := c
			if len(q) > 50 {
				q = q[:50]
			}
			add(propLine("criterion"), 1, b.ID, "aviso", "LND-DEC-003",
				fmt.Sprintf("criterion mal formado «%s» (forma: «nombre | peso | nota opción 1 | nota opción 2 …», una nota por opción)", q))
		}
	}

	// chosen tiene que estar entre las opciones
	el := b.Get("chosen")
	if el != "" && !enOpciones(el) {
		add(b.Linea, 1, b.ID, "aviso", "LND-DEC-004", fmt.Sprintf("«chosen: %s» no está en «options»", el))
	}

	estCrudo := strings.ToLower(strings.TrimSpace(b.Get("status")))
	if estCrudo == "" {
		estCrudo = "open"
	}
	est, conocido := valorStatus(estCrudo)
	if !conocido {
		add(b.Linea, 1, b.ID, "aviso", "LND-DEC-005",
			fmt.Sprintf("«status: %s» de @decision: usa «open» o «decided»", estCrudo))
	}
	if (est == "decided" || est == "closed") && (el == "" || b.Get("date") == "") {
		add(b.Linea, 1, b.ID, "aviso", "LND-DEC-005", "@decision en «decided» sin «chosen» o sin «date»")
	}
	if est == "abstained" {
		if el != "" {
			add(b.Linea, 1, b.ID, "aviso", "LND-DEC-005", "@decision en «abstained» con «chosen»: quítala o usa «decided»")
		}
		if b.Get("reopen_if") == "" {
			add(b.Linea, 1, b.ID, "aviso", "LND-DEC-005", "@decision en «abstained» sin «reopen_if» (di qué evidencia falta para decidir)")
		}
	}

	// confidence: número entre 0 y 1
	for _, v := range b.GetAll("confidence") {
		f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(v), ",", "."), 64)
		if err != nil || f < 0 || f > 1 {
			q := v
			if len(q) > 20 {
				q = q[:20]
			}
			add(propLine("confidence"), 1, b.ID, "aviso", "LND-DEC-008",
				fmt.Sprintf("confidence «%s»: usa un número entre 0 y 1 (probabilidad de que la opción elegida sea la correcta)", q))
		}
	}
	// candidates: cada uno tiene que estar entre las opciones
	if cand := b.Get("candidates"); cand != "" {
		for _, x := range opcionesDecision(cand) {
			if !enOpciones(x) {
				add(propLine("candidates"), 1, b.ID, "aviso", "LND-DEC-007",
					fmt.Sprintf("«candidates»: «%s» no está en «options»", x))
			}
		}
	}
	// score: número o «N/M» (lo pone una persona)
	if pj := strings.TrimSpace(b.Get("score")); pj != "" && !reScoreDecision.MatchString(pj) {
		q := pj
		if len(q) > 20 {
			q = q[:20]
		}
		add(propLine("score"), 1, b.ID, "aviso", "LND-DEC-006",
			fmt.Sprintf("score «%s»: usa un número o «N/M» (lo pone una persona)", q))
	}
}

// valorStatus canoniza «status» en los tres idiomas del léxico (tabla
// keywords.json: open/abierta/待定, decided/decidida/已定, closed/cerrada/已关闭,
// abstained/abstenida/弃权).
func valorStatus(v string) (canon string, conocido bool) {
	switch v {
	case "open", "abierta", "abierto", "待定":
		return "open", true
	case "decided", "decidida", "decidido", "已定":
		return "decided", true
	case "closed", "cerrada", "cerrado", "已关闭":
		return "closed", true
	case "abstained", "abstenida", "abstenido", "弃权":
		return "abstained", true
	}
	return v, false
}
