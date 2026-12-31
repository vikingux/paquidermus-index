// locomobench — el banco de pruebas de LoCoMo, en Go (antes 8 scripts Python).
//
// Mide RECUPERACIÓN, que es lo que Paquidermus hace: para cada pregunta el
// dataset trae «evidence: [D1:3, …]» (sesión 1, turno 3). Un índice humano
// cumple si el bloque que contiene ese turno está en el top-k. NO mide
// comprensión: eso lo miden otros con un LLM juez, y no es comparable.
//
// Subcomandos:
//
//	convertir   locomo10.json salida.lnd              un bloque por sesión
//	ventanas    locomo10.json salida.lnd -ventana 4 -solape 2
//	turnos      locomo10.json salida.lnd              un bloque por turno
//	medir       locomo10.json WORKSPACE [-k 5]         Recall@k por sesión
//	medir-turnos locomo10.json WORKSPACE [-k 5]        el turno exacto
//	coste       locomo10.json WORKSPACE [-k 5]         texto que lee el agente
//	lineabase   locomo10.json resultado.json           azar y BM25 ingenuo
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const uso = `locomobench — banco de pruebas de LoCoMo en Go

  locomobench convertir    locomo10.json salida.lnd
  locomobench ventanas     locomo10.json salida.lnd [-ventana 4] [-solape 2]
  locomobench turnos       locomo10.json salida.lnd
  locomobench medir        locomo10.json WORKSPACE [-k 5] [-muestra N] [-categoria N]
  locomobench medir-turnos locomo10.json WORKSPACE [-k 5] [-muestra N] [-corpus ARCHIVO]
  locomobench coste        locomo10.json WORKSPACE [-k 5] [-muestra N]
  locomobench lineabase    locomo10.json resultado-k5.json
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(uso)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "convertir":
		err = cmdConvertir(os.Args[2:])
	case "ventanas":
		err = cmdVentanas(os.Args[2:])
	case "turnos":
		err = cmdTurnos(os.Args[2:])
	case "medir":
		err = cmdMedir(os.Args[2:], modoSesion)
	case "medir-turnos":
		err = cmdMedir(os.Args[2:], modoTurno)
	case "coste":
		err = cmdCoste(os.Args[2:])
	case "lineabase":
		err = cmdLineaBase(os.Args[2:])
	default:
		fmt.Print(uso)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "locomobench:", err)
		os.Exit(1)
	}
}

// ---- el dataset ----

type turno struct {
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
}

type qa struct {
	Question string   `json:"question"`
	Answer   json.RawMessage `json:"answer"`
	Category *int     `json:"category"`
	Evidence []string `json:"evidence"`
}

// conversacion trae las claves session_N sin tipar: se leen al vuelo.
type conversacion struct {
	SampleID string                     `json:"sample_id"`
	Conv     map[string]json.RawMessage `json:"conversation"`
	QA       []qa                       `json:"qa"`
}

type sesion struct {
	N      int
	Fecha  string
	Turnos []turno
}

var reSesion = regexp.MustCompile(`^session_(\d+)$`)

func (c conversacion) sesiones() []sesion {
	var ns []int
	for k := range c.Conv {
		if m := reSesion.FindStringSubmatch(k); m != nil {
			n, _ := strconv.Atoi(m[1])
			ns = append(ns, n)
		}
	}
	sort.Ints(ns)
	out := make([]sesion, 0, len(ns))
	for _, n := range ns {
		var ts []turno
		raw := c.Conv[fmt.Sprintf("session_%d", n)]
		_ = json.Unmarshal(raw, &ts)
		fecha := ""
		if f, ok := c.Conv[fmt.Sprintf("session_%d_date_time", n)]; ok {
			_ = json.Unmarshal(f, &fecha)
		}
		out = append(out, sesion{N: n, Fecha: fecha, Turnos: ts})
	}
	return out
}

func leerDataset(ruta string) ([]conversacion, error) {
	raw, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	var d []conversacion
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", ruta, err)
	}
	return d, nil
}

// limpiar quita lo que el validador marca (LND-SEC-004): ancho cero y control.
// Un emoji con ZWJ es texto legítimo del dataset, pero el formato lo considera
// peligroso y el corpus tiene que validar limpio.
func limpiar(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r == ' ' || r == '\t':
			sb.WriteRune(r)
		case r < 0x20:
		case r >= 0x200B && r <= 0x200F:
		case r >= 0x202A && r <= 0x202E:
		case r >= 0xFE00 && r <= 0xFE0F:
		case r >= 0x2060 && r <= 0x206F:
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func espacios(s string) string { return strings.Join(strings.Fields(s), " ") }

// ---- convertir: un bloque por sesión ----

func cmdConvertir(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("uso: locomobench convertir locomo10.json salida.lnd")
	}
	datos, err := leerDataset(args[0])
	if err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("# LoCoMo · benchmark de recuperacion de memoria\n")
	sb.WriteString("Convertido del dataset publico snap-research/locomo (locomo10.json) para medir Recall@k de Paquidermus.\n\n")
	sb.WriteString("// perfil: lnd-1.2 · claves: es · ambito: bench/locomo\n\n---\n\n")
	for _, c := range datos {
		cid := c.SampleID
		fmt.Fprintf(&sb, "@heading h-%s\ntexto: %s\nnivel: 1\n@@\n\n", cid, cid)
		for _, s := range c.sesiones() {
			var lineas []string
			for i, t := range s.Turnos {
				lineas = append(lineas, fmt.Sprintf("%d. %s: %s", i+1, t.Speaker, espacios(limpiar(t.Text))))
			}
			fmt.Fprintf(&sb, "@nota %s-s%d\ntitulo: Sesion %d de %s (%s)\nsala: %s\nsesion: %d\n\n%s\n@@\n\n",
				cid, s.N, s.N, cid, s.Fecha, cid, s.N, strings.Join(lineas, "\n"))
		}
	}
	if err := os.WriteFile(args[1], []byte(sb.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("escrito %s\n", args[1])
	return nil
}

// ---- ventanas: N turnos con solape ----

func cmdVentanas(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("uso: locomobench ventanas locomo10.json salida.lnd [-ventana 4] [-solape 2]")
	}
	ventana, solape := 4, 2
	for i := 2; i < len(args); i++ {
		switch args[i] {
		case "-ventana", "--ventana":
			i++
			ventana, _ = strconv.Atoi(args[i])
		case "-solape", "--solape":
			i++
			solape, _ = strconv.Atoi(args[i])
		}
	}
	datos, err := leerDataset(args[0])
	if err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("# LoCoMo · ventanas de turnos\n")
	fmt.Fprintf(&sb, "Convertido del dataset publico snap-research/locomo (locomo10.json) con ventanas de %d turnos y solape %d.\n\n", ventana, solape)
	sb.WriteString("// perfil: lnd-1.2 · claves: es · ambito: bench/locomo-ventanas\n\n---\n\n")
	bloques, total := 0, 0
	for _, c := range datos {
		cid := c.SampleID
		for _, s := range c.sesiones() {
			step := ventana - solape
			if step < 1 {
				step = 1
			}
			for i := 0; i < len(s.Turnos); i += step {
				fin := i + ventana
				if fin > len(s.Turnos) {
					fin = len(s.Turnos)
				}
				trozo := s.Turnos[i:fin]
				var quien []string
				visto := map[string]bool{}
				var cuerpo []string
				for _, t := range trozo {
					if !visto[t.Speaker] {
						visto[t.Speaker] = true
						quien = append(quien, t.Speaker)
					}
					cuerpo = append(cuerpo, fmt.Sprintf("%s: %s", t.Speaker, espacios(limpiar(t.Text))))
				}
				fmt.Fprintf(&sb, "@nota %s-s%d-v%d\ntitulo: %s · sesion %d turnos %d-%d\nsala: %s\nsesion: %d\nturnos: %d-%d\nfecha: %s\n\n%s\n@@\n\n",
					cid, s.N, i+1, strings.Join(quien, " y "), s.N, i+1, fin,
					cid, s.N, i+1, fin, s.Fecha, strings.Join(cuerpo, "\n"))
				bloques++
				total += len(trozo)
				if fin >= len(s.Turnos) {
					break
				}
			}
		}
	}
	if err := os.WriteFile(args[1], []byte(sb.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("escrito %s · %d bloques · %d turnos en ventanas\n", args[1], bloques, total)
	return nil
}

// ---- turnos: un bloque por turno ----

func cmdTurnos(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("uso: locomobench turnos locomo10.json salida.lnd")
	}
	datos, err := leerDataset(args[0])
	if err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("# LoCoMo · un bloque por turno\n")
	sb.WriteString("Convertido del dataset publico snap-research/locomo (locomo10.json) para medir la recuperacion a granularidad de turno.\n\n")
	sb.WriteString("// perfil: lnd-1.2 · claves: es · ambito: bench/locomo-turnos\n\n---\n\n")
	total := 0
	for _, c := range datos {
		cid := c.SampleID
		for _, s := range c.sesiones() {
			for i, t := range s.Turnos {
				fmt.Fprintf(&sb, "@nota %s-s%d-t%d\ntitulo: %s · sesion %d turno %d\nsala: %s\nsesion: %d\nturno: %d\nponente: %s\n\n%s\n@@\n\n",
					cid, s.N, i+1, t.Speaker, s.N, i+1, cid, s.N, i+1, t.Speaker, espacios(limpiar(t.Text)))
				total++
			}
		}
	}
	if err := os.WriteFile(args[1], []byte(sb.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("escrito %s · %d bloques\n", args[1], total)
	return nil
}

// ---- medir: Recall@k ----

type modo int

const (
	modoSesion modo = iota
	modoTurno
)

var reEvidencia = regexp.MustCompile(`^D(\d+):(\d+)`)
var reEvidenciaSesion = regexp.MustCompile(`^D(\d+):`)

// sesionCitada es la sesión del primer «D<n>:<turno>» del evidence.
func sesionCitada(q qa) (int, bool) {
	for _, ev := range q.Evidence {
		if m := reEvidenciaSesion.FindStringSubmatch(strings.TrimSpace(ev)); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n, true
		}
	}
	return 0, false
}

// turnoCitado es (sesión, turno) del primer «D<n>:<turno>».
func turnoCitado(q qa) (int, int, bool) {
	for _, ev := range q.Evidence {
		if m := reEvidencia.FindStringSubmatch(strings.TrimSpace(ev)); m != nil {
			s, _ := strconv.Atoi(m[1])
			t, _ := strconv.Atoi(m[2])
			return s, t, true
		}
	}
	return 0, 0, false
}

func cmdMedir(args []string, m modo) error {
	if len(args) < 2 {
		return fmt.Errorf("uso: locomobench medir locomo10.json WORKSPACE [-k 5]")
	}
	k, muestra, categoria := 5, 0, -1
	for i := 2; i < len(args); i++ {
		switch args[i] {
		case "-k", "--k":
			i++
			k, _ = strconv.Atoi(args[i])
		case "-muestra", "--muestra":
			i++
			muestra, _ = strconv.Atoi(args[i])
		case "-categoria", "--categoria":
			i++
			categoria, _ = strconv.Atoi(args[i])
		}
	}
	datos, err := leerDataset(args[0])
	if err != nil {
		return err
	}
	type caso struct {
		cid string
		s   int
		t   int
		q   qa
	}
	var casos []caso
	for _, c := range datos {
		for _, q := range c.QA {
			if categoria >= 0 && (q.Category == nil || *q.Category != categoria) {
				continue
			}
			if m == modoSesion {
				s, ok := sesionCitada(q)
				if !ok {
					continue
				}
				casos = append(casos, caso{c.SampleID, s, 0, q})
			} else {
				s, t, ok := turnoCitado(q)
				if !ok {
					continue
				}
				casos = append(casos, caso{c.SampleID, s, t, q})
			}
		}
	}
	if muestra > 0 && muestra < len(casos) {
		casos = casos[:muestra]
	}
	aciertos := 0
	porCat := map[string][2]int{}
	inicio := ahora()
	for i, cs := range casos {
		ids := buscarIDs(args[1], cs.q.Question, k)
		esperado := fmt.Sprintf("%s-s%d", cs.cid, cs.s)
		ok := false
		for _, id := range ids {
			plano := id
			if j := strings.LastIndex(plano, "#"); j >= 0 {
				plano = plano[j+1:]
			}
			if m == modoSesion && plano == esperado {
				ok = true
			}
			if m == modoTurno && plano == fmt.Sprintf("%s-s%d-t%d", cs.cid, cs.s, cs.t) {
				ok = true
			}
		}
		if ok {
			aciertos++
		}
		cat := "?"
		if cs.q.Category != nil {
			cat = strconv.Itoa(*cs.q.Category)
		}
		v := porCat[cat]
		v[1]++
		if ok {
			v[0]++
		}
		porCat[cat] = v
		if (i+1)%200 == 0 {
			fmt.Fprintf(os.Stderr, "  %d/%d · recall=%.1f%%\n", i+1, len(casos), 100*float64(aciertos)/float64(i+1))
		}
	}
	dur := desde(inicio)
	n := len(casos)
	recall := 0.0
	if n > 0 {
		recall = float64(aciertos) / float64(n)
	}
	catOut := map[string]map[string]interface{}{}
	for c, v := range porCat {
		catOut[c] = map[string]interface{}{
			"n":      v[1],
			"recall": redondear(float64(v[0]) / float64(v[1])),
		}
	}
	clave := "recall_at_k"
	if m == modoTurno {
		clave = "recall_turno_at_k"
	}
	res := map[string]interface{}{
		"preguntas": n, "k": k, clave: redondear(recall),
		"por_categoria": catOut, "segundos": redondear(dur.Seconds()),
		"ms_por_consulta": redondear(1000 * dur.Seconds() / float64(max(1, n))),
	}
	imprimirJSON(res)
	return nil
}

func redondear(f float64) float64 {
	return float64(int(f*10000+0.5)) / 10000
}

func imprimirJSON(v interface{}) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", " ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
