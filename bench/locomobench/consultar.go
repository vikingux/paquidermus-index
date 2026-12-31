package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// binarioPQ es el paquidermus que se interroga. Se puede cambiar con PQ_BIN.
func binarioPQ() string {
	if b := os.Getenv("PQ_BIN"); b != "" {
		return b
	}
	if p, err := exec.LookPath("paquidermus"); err == nil {
		return p
	}
	return "paquidermus"
}

var ahora = time.Now

func desde(t time.Time) time.Duration { return time.Since(t) }

type resultadoQuery struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Excerpt string `json:"excerpt"`
}

// consultar ejecuta `pq query --format json` y devuelve los resultados.
func consultar(ws, texto string, k int, keyword bool) []resultadoQuery {
	args := []string{"-C", ws, "query", texto, "--max", strconv.Itoa(k), "--format", "json"}
	if keyword {
		args = append(args, "--keyword")
	}
	cmd := exec.Command(binarioPQ(), args...)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var d struct {
		Resultados []resultadoQuery `json:"resultados"`
		Results    []resultadoQuery `json:"results"`
	}
	if err := json.Unmarshal(out, &d); err != nil {
		return nil
	}
	if len(d.Resultados) > 0 {
		return d.Resultados
	}
	return d.Results
}

func buscarIDs(ws, texto string, k int) []string {
	rs := consultar(ws, texto, k, true)
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

// ---- coste: cuánto texto se le entrega al agente por pregunta ----

// tamañosBloque lee el corpus y devuelve el tamaño real de cada bloque: es lo
// que el agente acaba leyendo, no el extracto de la salida de query.
func tamañosBloque(ws string) map[string]int {
	tam := map[string]int{}
	fs, _ := os.ReadDir(ws)
	for _, f := range fs {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".lnd") {
			continue
		}
		raw, err := os.ReadFile(ws + "/" + f.Name())
		if err != nil {
			continue
		}
		id, buf, dentro := "", 0, false
		for _, linea := range strings.Split(string(raw), "\n") {
			tr := strings.TrimSpace(linea)
			if strings.HasPrefix(tr, "@nota ") || strings.HasPrefix(tr, "@note ") {
				if id != "" {
					tam[id] = buf
				}
				campos := strings.Fields(tr)
				id, buf, dentro = "", 0, true
				if len(campos) > 1 {
					id = campos[1]
				}
				continue
			}
			if !dentro {
				continue
			}
			if tr == "@@" {
				if id != "" {
					tam[id] = buf
				}
				id, dentro = "", false
				continue
			}
			// como §locomo_coste.py: se cuenta el texto del bloque, sin el
			// salto de línea que separa cada línea
			if buf > 0 {
				buf++
			}
			buf += len(linea)
		}
		if id != "" && dentro {
			tam[id] = buf
		}
	}
	return tam
}

func cmdCoste(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("uso: locomobench coste locomo10.json WORKSPACE [-k 5] [-muestra N]")
	}
	k, muestra := 5, 0
	for i := 2; i < len(args); i++ {
		switch args[i] {
		case "-k", "--k":
			i++
			k, _ = strconv.Atoi(args[i])
		case "-muestra", "--muestra":
			i++
			muestra, _ = strconv.Atoi(args[i])
		}
	}
	datos, err := leerDataset(args[0])
	if err != nil {
		return err
	}
	var preguntas []qa
	for _, c := range datos {
		for _, q := range c.QA {
			if _, _, ok := turnoCitado(q); ok {
				preguntas = append(preguntas, q)
			}
		}
	}
	if muestra > 0 && muestra < len(preguntas) {
		preguntas = preguntas[:muestra]
	}
	tam := tamañosBloque(args[1])
	total := 0
	for _, q := range preguntas {
		for _, r := range consultar(args[1], q.Question, k, true) {
			id := r.ID
			if j := strings.LastIndex(id, "#"); j >= 0 {
				id = id[j+1:]
			}
			if n, ok := tam[id]; ok {
				total += n
			} else {
				total += len(r.Excerpt)
			}
		}
	}
	n := len(preguntas)
	if n == 0 {
		return fmt.Errorf("sin preguntas")
	}
	imprimirJSON(map[string]interface{}{
		"workspace": args[1], "k": k, "preguntas": n,
		"chars_por_pregunta": total / n,
		"tokens_aprox":       total / n / 4,
	})
	return nil
}

// ---- línea base: azar y BM25 ingenuo ----

var reToken = regexp.MustCompile(`[a-z0-9']+`)

func tokens(s string) []string {
	var out []string
	for _, w := range reToken.FindAllString(strings.ToLower(s), -1) {
		if len(w) > 2 {
			out = append(out, w)
		}
	}
	return out
}

// bm25Ingenuo: BM25 (k1=1.5, b=0.75) sobre los textos de sesión, sin índice,
// sin campos y sin vector. Es el suelo honesto contra el que se lee pq.
func bm25Ingenuo(corpus map[string]string, pregunta string, topk int) []string {
	docs := map[string][]string{}
	for k, v := range corpus {
		docs[k] = tokens(v)
	}
	n := len(docs)
	avg := 0.0
	for _, t := range docs {
		avg += float64(len(t))
	}
	avg /= float64(n)
	df := map[string]int{}
	for _, t := range docs {
		visto := map[string]bool{}
		for _, w := range t {
			if !visto[w] {
				visto[w] = true
				df[w]++
			}
		}
	}
	q := tokens(pregunta)
	type nota struct {
		k string
		s float64
	}
	var notas []nota
	for k, t := range docs {
		tf := map[string]int{}
		for _, w := range t {
			tf[w]++
		}
		s := 0.0
		for _, w := range q {
			f := tf[w]
			if f == 0 {
				continue
			}
			idf := math.Log(1 + (float64(n)-float64(df[w])+0.5)/(float64(df[w])+0.5))
			s += idf * float64(f) * 2.5 / (float64(f) + 1.5*(1-0.75+0.75*float64(len(t))/avg))
		}
		notas = append(notas, nota{k, s})
	}
	sort.Slice(notas, func(i, j int) bool {
		if notas[i].s != notas[j].s {
			return notas[i].s > notas[j].s
		}
		return notas[i].k < notas[j].k
	})
	var out []string
	for i := 0; i < len(notas) && i < topk; i++ {
		out = append(out, notas[i].k)
	}
	return out
}

func cmdLineaBase(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("uso: locomobench lineabase locomo10.json resultado-k5.json")
	}
	datos, err := leerDataset(args[0])
	if err != nil {
		return err
	}
	corpus := map[string]string{}
	for _, c := range datos {
		for _, s := range c.sesiones() {
			var partes []string
			for _, t := range s.Turnos {
				partes = append(partes, t.Text)
			}
			corpus[fmt.Sprintf("%s-s%d", c.SampleID, s.N)] = strings.Join(partes, " ")
		}
	}
	raw, err := os.ReadFile(args[1])
	if err != nil {
		return err
	}
	var res struct {
		K            int     `json:"k"`
		RecallAtK    float64 `json:"recall_at_k"`
		MsPorConsulta float64 `json:"ms_por_consulta"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return err
	}
	var preguntas []struct {
		cid string
		s   int
		q   qa
	}
	for _, c := range datos {
		for _, q := range c.QA {
			if s, ok := sesionCitada(q); ok {
				preguntas = append(preguntas, struct {
					cid string
					s   int
					q   qa
				}{c.SampleID, s, q})
			}
		}
	}
	n := len(corpus)
	aciertos := 0
	for _, p := range preguntas {
		top := bm25Ingenuo(corpus, p.q.Question, res.K)
		esperado := fmt.Sprintf("%s-s%d", p.cid, p.s)
		for _, t := range top {
			if t == esperado {
				aciertos++
				break
			}
		}
	}
	bm25 := 0.0
	if len(preguntas) > 0 {
		bm25 = float64(aciertos) / float64(len(preguntas))
	}
	imprimirJSON(map[string]interface{}{
		"corpus_bloques":              n,
		"bloques_leidos_en_top_k":     res.K,
		"porcentaje_del_corpus_leido": redondear(100 * float64(res.K) / float64(n)),
		"azar":                        redondear(float64(res.K) / float64(n)),
		"bm25_ingenuo_sin_indice":     redondear(bm25),
		"pq_recall_at_k":              res.RecallAtK,
		"ganancia_sobre_bm25":         redondear(100 * (res.RecallAtK/bm25 - 1)),
		"leer_todo_el_corpus":         1.0,
		"ms_por_consulta_pq":          res.MsPorConsulta,
	})
	return nil
}
