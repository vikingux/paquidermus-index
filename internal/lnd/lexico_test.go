package lnd

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// conZHEvaluado instala, mientras dura la prueba, el léxico embebido con todos sus nombres zh
// en «eval-passed» (el embebido los tiene en «pending-eval» y no los carga).
func conZHEvaluado(t *testing.T) {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal(LexicoJSON, &raw); err != nil {
		t.Fatal(err)
	}
	for _, sec := range []string{"types", "fields", "header", "views"} {
		for _, e := range raw[sec].([]any) {
			for _, z := range e.(map[string]any)["zh"].([]any) {
				z.(map[string]any)["review"] = ReviewEvalPassed
			}
		}
	}
	b, _ := json.Marshal(raw)
	l, err := CargarLexico(b)
	if err != nil {
		t.Fatal(err)
	}
	orig := Lex
	usarLexico(l)
	t.Cleanup(func() { usarLexico(orig) })
}

// d-idiomas-1111: en canónico, es alias, zh alias (borrador), para tipos y claves.
// zh solo con el eval pasado (relayed 2026-11-11, round 2).
func TestLexicoTresIdiomas(t *testing.T) {
	conZHEvaluado(t)
	for _, c := range []struct{ in, canon, idioma string }{
		{"task", "task", IdiomaEN}, {"tarea", "task", IdiomaES}, {"任务", "task", IdiomaZH},
		{"Tarea", "task", IdiomaES}, {"profile", "persona", IdiomaLegacy}, {"注释", "note", IdiomaLegacy},
		{"legal.任务", "legal.task", IdiomaZH}, {"receta", "receta", ""}, {"cita", "cita", ""},
	} {
		if g, id := Lex.Tipo(c.in); g != c.canon || id != c.idioma {
			t.Errorf("Tipo(%q) = %q %q, quiero %q %q", c.in, g, id, c.canon, c.idioma)
		}
	}
	for _, c := range []struct{ in, canon, idioma string }{
		{"title", "title", IdiomaEN}, {"titulo", "title", IdiomaES}, {"标题", "title", IdiomaZH},
		{"estado", "status", IdiomaES}, {"状态", "status", IdiomaZH}, {"depende_de", "depends_on", IdiomaES},
		{"elegida", "chosen", IdiomaES}, {"规范", "profile", IdiomaLegacy}, {"carril", "lane", IdiomaES},
		{"nombre", "name", IdiomaES}, {"familia", "family", IdiomaES}, {"hash", "hash", IdiomaEN},
		{"Titulo", "Titulo", ""}, {"x-propia", "x-propia", ""}, {"泳道", "lane", IdiomaZH}, // candidato, ya evaluado
	} {
		if g, id := Lex.Campo(c.in); g != c.canon || id != c.idioma {
			t.Errorf("Campo(%q) = %q %q, quiero %q %q", c.in, g, id, c.canon, c.idioma)
		}
	}
	if TipoES("task") != "tarea" || CampoES("status") != "estado" || CampoES("hash") != "hash" {
		t.Fatal("es preferido")
	}
}

// El lector normaliza al canónico y conserva la clave cruda; Get lee por canónico.
func TestParserClavesCanonYCrudas(t *testing.T) {
	conZHEvaluado(t)
	src := "# x\n@tarea t-1\ntitulo: es\nestado: hecho\n@@\n@任务 t-2\n标题：zh\n@@\n@task t-3\ntitle: en\nx-propia: 1\n@@\n"
	d := Parse(src)
	for i, want := range []string{"es", "zh", "en"} {
		b := &d.Bloques[i]
		if b.Canon != "task" || b.Get("title") != want || b.Get("titulo") != want || b.Get("标题") != want {
			t.Fatalf("bloque %d: %+v", i, b)
		}
		if b.Props[0].Canon != "title" {
			t.Fatalf("Canon de la clave: %+v", b.Props[0])
		}
	}
	if d.Bloques[0].Props[0].K != "titulo" || d.Bloques[1].Props[0].K != "标题" || d.Bloques[1].TipoCrudo != "任务" {
		t.Fatal("la clave y el tipo crudos se conservan")
	}
	if d.Bloques[2].Get("x-propia") != "1" || d.Bloques[2].Props[1].Canon != "x-propia" {
		t.Fatal("clave fuera del léxico")
	}
	if d.Texto(&d.Bloques[0]) != "@tarea t-1\ntitulo: es\nestado: hecho\n@@" {
		t.Fatal("leer no reescribe el texto")
	}
}

func TestAvisosDeAlias(t *testing.T) {
	conZHEvaluado(t)
	src := "# x\n@tarea t-1\ntitulo: a\n@@\n@任务 t-2\n标题: b\n@@\n@profile p-1\n规范: lnd-1.3\n@@\n@task t-3\ntitle: c\n@@\n"
	if n := len(Parse(src).Diags); n != 0 {
		t.Fatalf("apagado por defecto: %d avisos", n)
	}
	got := map[string][]int{}
	for _, x := range ParseCon(src, Opciones{AvisarAlias: true}).Diags {
		if x.Nivel != "info" {
			t.Fatalf("nivel: %+v", x)
		}
		got[x.Codigo] = append(got[x.Codigo], x.Linea)
	}
	want := map[string][]int{"LND-TIP-001": {2}, "LND-TIP-002": {5}, "LND-TIP-003": {8}, "LND-KEY-004": {3, 6}, "LND-KEY-003": {9}}
	for k, v := range want {
		if len(got[k]) != len(v) || got[k][0] != v[0] || got[k][len(v)-1] != v[len(v)-1] {
			t.Errorf("%s: %v, quiero %v", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("avisos: %v", got)
	}
}

func lexicoMin(tipos, campos, reservados string) []byte {
	return []byte(`{"version":3,"reserved":{` + reservados + `},"types":[` + tipos + `],"fields":[` + campos + `]}`)
}

func TestLexicoChoquesSonError(t *testing.T) {
	ok := `{"en":"task","es":["tarea"],"zh":[{"name":"任务","review":"eval-passed","kind":"inherited"}]}`
	if _, err := CargarLexico(lexicoMin(ok, `{"en":"title","es":["titulo"],"zh":[{"name":"标题","review":"eval-passed","kind":"inherited"}]}`, "")); err != nil {
		t.Fatalf("léxico válido: %v", err)
	}
	for nombre, raw := range map[string][]byte{
		"es repetido entre tipos":             lexicoMin(ok+`,{"en":"todo","es":["tarea"],"zh":[]}`, "", ""),
		"zh de uno = es de otro":              lexicoMin(ok+`,{"en":"todo","es":["任务"],"zh":[]}`, "", ""),
		"alias = canónico de otro":            lexicoMin(ok+`,{"en":"todo","es":["task"],"zh":[]}`, "", ""),
		"zh repetido entre claves":            lexicoMin("", `{"en":"title","es":[],"zh":[{"name":"标题","review":"eval-passed","kind":"inherited"}]},{"en":"heading","es":[],"zh":[{"name":"标题","review":"eval-passed","kind":"inherited"}]}`, ""),
		"legacy choca":                        lexicoMin("", `{"en":"title","es":[],"zh":[],"former":["name"]},{"en":"name","es":[],"zh":[]}`, ""),
		"canónico repetido":                   lexicoMin(ok+`,{"en":"task","es":[],"zh":[]}`, "", ""),
		"reservado como tipo":                 lexicoMin(`{"en":"quote","es":["cita"],"zh":[]}`, "", `"cita":"ancla 1.4"`),
		"candidato zh choca con alias":        lexicoMin("", `{"en":"title","es":[],"zh":[{"name":"标题","review":"eval-passed","kind":"inherited"}]},{"en":"text","es":[],"zh":[{"name":"标题","review":"pending-eval","kind":"candidate"}]}`, ""),
		"candidato zh repetido":               lexicoMin("", `{"en":"a","es":[],"zh":[{"name":"甲","review":"pending-eval","kind":"inherited"}]},{"en":"b","es":[],"zh":[{"name":"甲","review":"pending-eval","kind":"candidate"}]}`, ""),
		"candidato aprobado choca":            lexicoMin("", `{"en":"a","es":[],"zh":[{"name":"甲","review":"eval-passed","kind":"inherited"}]},{"en":"b","es":[],"zh":[{"name":"甲","review":"eval-passed","kind":"candidate"}]}`, ""),
		"review desconocido":                  lexicoMin("", `{"en":"a","es":[],"zh":[{"name":"甲","review":"approved","kind":"inherited"}]}`, ""),
		"kind desconocido":                    lexicoMin("", `{"en":"a","es":[],"zh":[{"name":"甲","review":"eval-passed","kind":"mt"}]}`, ""),
		"zh como lista de cadenas (v3 viejo)": lexicoMin("", `{"en":"a","es":[],"zh":["甲"]}`, ""),
		"review vacío":                        lexicoMin("", `{"en":"a","es":[],"zh":[{"name":"甲","kind":"inherited"}]}`, ""),
		"canónico de tipo en mayúsculas":      lexicoMin(`{"en":"Task","es":[],"zh":[]}`, "", ""),
		"versión vieja":                       []byte(`{"version":2,"tipos":[]}`),
	} {
		if _, err := CargarLexico(raw); err == nil {
			t.Errorf("%s: se esperaba error", nombre)
		}
	}
	// tipos y claves son espacios distintos: «lane» es tipo y clave a la vez.
	if _, err := CargarLexico(lexicoMin(`{"en":"lane","es":["carril"],"zh":[]}`, `{"en":"lane","es":["carril"],"zh":[]}`, "")); err != nil {
		t.Fatalf("tipo y clave homónimos: %v", err)
	}
}

// tipos-es-en.json (v2) es una exportación derivada para lnd_check v13 y el kit: debe decir
// lo mismo que el léxico (mismos tipos, mismo es, familia, alias y reservados).
func TestExportacionV2AlDia(t *testing.T) {
	raw, err := os.ReadFile("tipos-es-en.json")
	if err != nil {
		t.Fatal(err)
	}
	var v2 struct {
		Version    int               `json:"version"`
		Reservados map[string]string `json:"reservados"`
		Tipos      []struct {
			EN, ES, Familia, Origen string
			Alias                   []string
		} `json:"tipos"`
	}
	if err := json.Unmarshal(raw, &v2); err != nil {
		t.Fatal(err)
	}
	if len(v2.Tipos) != len(TablaTipos) || len(v2.Reservados) != len(Reservados) {
		t.Fatalf("v2 %d tipos, léxico %d", len(v2.Tipos), len(TablaTipos))
	}
	for i, e := range v2.Tipos {
		x := TablaTipos[i]
		if e.EN != x.EN || e.ES != x.ES || e.Familia != x.Familia || e.Origen != x.Origen || strings.Join(e.Alias, ",") != strings.Join(x.Alias, ",") {
			t.Errorf("fila %d: v2 %+v, léxico %+v", i, e, x)
		}
	}
}

// lexico.json: claves internas en inglés y variante zh explícita (zh-Hans).
func TestLexicoMetadatosEnIngles(t *testing.T) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(LexicoJSON, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"version", "registry", "description", "languages", "review_states", "reserved", "types", "fields", "header", "views", "kit_proposed"} {
		if _, ok := m[k]; !ok {
			t.Errorf("falta la clave %q", k)
		}
	}
	for _, viejo := range []string{"registro", "reservados", "tipos", "campos", "idiomas", "propuestos_kit", "zh_propuesta", "zh_candidates", "familia", "origen", "legacy"} {
		if strings.Contains(string(LexicoJSON), `"`+viejo+`":`) {
			t.Errorf("clave vieja %q en lexico.json", viejo)
		}
	}
	var langs map[string]map[string]string
	json.Unmarshal(m["languages"], &langs)
	if langs["zh"]["variant"] != "zh-Hans" || langs["en"]["role"] != "canonical" {
		t.Fatalf("languages: %v", langs)
	}
}

// relayed 2026-11-11, round 2: todo nombre zh (heredado, candidato o anterior) espera el eval.
// En el léxico embebido ninguno resuelve; con el eval pasado, todos.
func TestZHPendienteNoSeReconoce(t *testing.T) {
	n := map[string]int{}
	for _, grupo := range [][]EntradaLexico{Lex.Tipos, Lex.Campos, Lex.Cabecera, Lex.Vistas} {
		for _, e := range grupo {
			for _, z := range e.ZH {
				n[z.Kind]++
				if z.Review != ReviewPendingEval {
					t.Errorf("%s: zh %s en %s sin eval registrado", e.EN, z.Name, z.Review)
				}
			}
		}
	}
	if n[ZHInherited] == 0 || n[ZHCandidate] == 0 || n[ZHFormer] == 0 {
		t.Fatalf("procedencias: %v", n)
	}
	for _, x := range []string{"任务", "注释", "字符画"} {
		if c, id := Lex.Tipo(x); id != "" || c != x || !Lex.ZHPendiente(x, true) {
			t.Errorf("tipo zh pendiente %s resuelve a %s (%s)", x, c, id)
		}
	}
	for _, x := range []string{"标题", "状态", "规范", "泳道"} {
		if c, id := Lex.Campo(x); id != "" || c != x || !Lex.ZHPendiente(x, false) {
			t.Errorf("clave zh pendiente %s resuelve a %s (%s)", x, c, id)
		}
	}
	d := Parse("# x\n@任务 t-1\n标题: a\n@@\n")
	if b := d.Bloques[0]; b.Canon != "任务" || b.Get("title") != "" || b.Get("标题") != "a" {
		t.Fatalf("pendiente: %+v", b)
	}
	if DominantLanguage("# x\n@任务 t-1\n标题: a\n@@\n") != IdiomaEN || Localize("@task t\ntitle: a\n@@", IdiomaZH) != "@task t\ntitle: a\n@@" {
		t.Fatal("sin zh cargado no se detecta ni se escribe zh")
	}

	conZHEvaluado(t)
	for _, c := range []struct {
		in, canon, id string
		tipo          bool
	}{{"任务", "task", IdiomaZH, true}, {"注释", "note", IdiomaLegacy, true}, {"标题", "title", IdiomaZH, false}, {"规范", "profile", IdiomaLegacy, false}, {"泳道", "lane", IdiomaZH, false}} {
		g, id := Lex.Campo(c.in)
		if c.tipo {
			g, id = Lex.Tipo(c.in)
		}
		if g != c.canon || id != c.id || Lex.ZHPendiente(c.in, c.tipo) {
			t.Errorf("evaluado %s = %s %s, quiero %s %s", c.in, g, id, c.canon, c.id)
		}
	}
	if b := Parse("# x\n@任务 t-1\n标题: a\n@@\n").Bloques[0]; b.Canon != "task" || b.Get("title") != "a" {
		t.Fatalf("evaluado: %+v", b)
	}
}

// Types and field keys are separate namespaces: the same word may be a type alias and a
// field key of a different canonical («@evento» the type, «evento:» a key of @timeline),
// in the loader, the parser, Get and fmt --canonical.
func TestLexicoEspaciosSeparados(t *testing.T) {
	viejo := Lex
	defer usarLexico(viejo)
	l, err := CargarLexico([]byte(`{"version":3,
		"types":[{"en":"event","es":["evento"],"zh":[]},{"en":"timeline","es":["cronologia"],"zh":[]}],
		"fields":[{"en":"milestone_line","es":["evento"],"zh":[]},{"en":"title","es":["titulo"],"zh":[]}]}`))
	if err != nil {
		t.Fatalf("a type alias and a field key with the same name must not collide: %v", err)
	}
	usarLexico(l)
	if c, id := Lex.Tipo("evento"); c != "event" || id != IdiomaES {
		t.Fatalf("type evento → %s %s", c, id)
	}
	if c, id := Lex.Campo("evento"); c != "milestone_line" || id != IdiomaES {
		t.Fatalf("key evento → %s %s", c, id)
	}
	src := "# T\n\n@cronologia c-1\ntitulo: Uno\nevento: 2026-01-01 — A\n@@\n\n@evento e-1\nevento: 2026-01-02 — B\n@@\n"
	d := Parse(src)
	if d.Bloques[0].Canon != "timeline" || d.Bloques[1].Canon != "event" {
		t.Fatalf("types: %s %s", d.Bloques[0].Canon, d.Bloques[1].Canon)
	}
	for _, b := range d.Bloques {
		if b.Get("milestone_line") == "" || b.Get("evento") != b.Get("milestone_line") || b.Get("event") != "" {
			t.Fatalf("%s: key resolved through the type namespace: %+v", b.ID, b.Props)
		}
	}
	out, _, err := Rewrite(src, IdiomaEN)
	if err != nil {
		t.Fatal(err)
	}
	if want := "# T\n\n@timeline c-1\ntitle: Uno\nmilestone_line: 2026-01-01 — A\n@@\n\n@event e-1\nmilestone_line: 2026-01-02 — B\n@@\n"; out != want {
		t.Fatalf("fmt --canonical:\n%s", out)
	}
}

// evento, oculto and pista (dataset keys) have English canonical names, es aliases, no zh.
func TestClavesEventoOcultoPista(t *testing.T) {
	for es, en := range map[string]string{"evento": "event", "oculto": "hidden", "pista": "hint"} {
		if c, id := Lex.Campo(es); c != en || id != IdiomaES {
			t.Errorf("%s → %s (%s), want %s", es, c, id, en)
		}
		if c, id := Lex.Campo(en); c != en || id != IdiomaEN {
			t.Errorf("%s → %s (%s)", en, c, id)
		}
	}
	b := Parse("# T\n\n@timeline t-1\nevento: 2026-01-01 — A\nevento: 2026-01-02 — B\n@@\n").Bloques[0]
	if b.Canon != "timeline" || len(b.GetAll("event")) != 2 {
		t.Fatalf("timeline events: %s %v", b.Canon, b.GetAll("event"))
	}
}
