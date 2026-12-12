package lnd

import (
	"strings"
	"testing"
)

const docES = "# Plan\n// perfil: lnd-1.1 · ámbito: x\n@tarea t-1\ntitulo: Uno\nestado: hecho\n@@\n@nota n-1\ntexto:: a\nb\n::\n@@\n"
const docEN = "# Plan\n@task t-1\ntitle: One\nstatus: done\n@@\n"
const docZH = "# 计划\n@任务 t-1\n标题：一\n状态：完成\n@@\n"

func TestDominantLanguage(t *testing.T) {
	conZHEvaluado(t)
	for _, c := range []struct{ src, want string }{
		{docES, IdiomaES}, {docEN, IdiomaEN}, {docZH, IdiomaZH},
		{"# x\n@config c\nid: 1\nhash: h\n@@\n", IdiomaEN}, // nothing telling: en
		{"# x\n@tarea t\ntitle: a\n@@\n", IdiomaEN},        // tie: en
		{"# x\n@tarea t\ntitulo: a\nstatus: b\n@@\n", IdiomaES},
		{"plain markdown, no blocks\n", IdiomaEN},
	} {
		if g := DominantLanguage(c.src); g != c.want {
			t.Errorf("DominantLanguage(%q) = %s, want %s", c.src, g, c.want)
		}
	}
}

// d-a24-respuestas-1111: a block written into an existing file takes the file's language.
func TestLocalizeForFile(t *testing.T) {
	conZHEvaluado(t)
	blk := "@task t-9\ntitle: New\nstatus: open\ndepends_on: t-1\nx-own: 1\n@@"
	for _, c := range []struct{ file, lang, want string }{
		{docES, IdiomaES, "@tarea t-9\ntitulo: New\nestado: open\ndepende: t-1\nx-own: 1\n@@"},
		{docEN, IdiomaEN, blk},
		{docZH, IdiomaZH, "@任务 t-9\n标题: New\n状态: open\n依赖: t-1\nx-own: 1\n@@"},
	} {
		got, lang := LocalizeForFile(c.file, blk)
		if lang != c.lang || got != c.want {
			t.Errorf("lang %s (want %s):\n%s\nwant:\n%s", lang, c.lang, got, c.want)
		}
		// whatever the language, the reader sees the same block
		a, b := Parse(got).Bloques[0], Parse(blk).Bloques[0]
		if a.Canon != b.Canon || a.Get("depends_on") != "t-1" || a.Get("title") != "New" {
			t.Errorf("%s: block reads differently: %+v", lang, a)
		}
	}
	// a Spanish block into an English file goes canonical
	if got, _ := LocalizeForFile(docEN, "@tarea t\ntitulo: a\n@@"); got != "@task t\ntitle: a\n@@" {
		t.Errorf("es into en file: %q", got)
	}
}

func TestRewriteKeepsEverythingButNames(t *testing.T) {
	src := "\ufeff# Título\r\n// perfil: lnd-1.1\r\n@Tarea t-1\r\ntitulo: a: b  \r\n// comentario\r\nestado：hecho\r\ndescripcion::\r\ntitulo: no es clave\r\n..@@\r\n::\r\n\r\ntitulo: cuerpo, no clave\r\n@@\r\n＠nota n-2\r\nx-propia: 1\r\n@@\r\n"
	got, diags, err := Rewrite(src, IdiomaEN)
	if err != nil || len(diags) != 0 {
		t.Fatalf("%v %v", err, diags)
	}
	want := "\ufeff# Título\r\n// profile: lnd-1.1\r\n@task t-1\r\ntitle: a: b  \r\n// comentario\r\nstatus：hecho\r\ndescripcion::\r\ntitulo: no es clave\r\n..@@\r\n::\r\n\r\ntitulo: cuerpo, no clave\r\n@@\r\n＠note n-2\r\nx-propia: 1\r\n@@\r\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestRewriteReservedAndDuplicates(t *testing.T) {
	src := "# x\n@cita c-1\ntexto: a\n@@\n@tarea t\ntitulo: a\ntitle: b\n@@\n"
	got, diags, _ := Rewrite(src, IdiomaEN)
	if !strings.Contains(got, "@cita c-1\ntext: a") || !strings.Contains(got, "@task t\ntitle: a\ntitle: b") {
		t.Fatalf("%q", got)
	}
	codes := map[string]int{}
	for _, d := range diags {
		codes[d.Codigo] = d.Linea
	}
	if codes[FmtReserved] != 2 || codes[FmtDuplicate] != 7 {
		t.Fatalf("diags: %+v", diags)
	}
	if _, _, err := Rewrite("# x\r@task t\r@@\r", IdiomaEN); err != ErrLoneCR {
		t.Fatalf("lone CR: %v", err)
	}
}

func TestRewriteHeaderComment(t *testing.T) {
	src := "# x\n// perfil: lnd-1.1 · ámbito: spec/x · vistas sugeridas: web, tablero,Carta · claves: es\n// nota: tema: libre · idioma del texto\n@tarea t\n// perfil: dentro del bloque\ntitulo: a\n@@\n"
	got, _, _ := Rewrite(src, IdiomaEN)
	want := "# x\n// profile: lnd-1.1 · scope: spec/x · suggested_views: web, board,map · keys: en\n// nota: tema: libre · idioma del texto\n@task t\n// perfil: dentro del bloque\ntitle: a\n@@\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	es, _, _ := Rewrite(got, IdiomaES)
	if !strings.HasPrefix(es, "# x\n// perfil: lnd-1.1 · ámbito: spec/x · vistas sugeridas: web, tablero,carta · claves: es\n") {
		t.Fatalf("es: %q", es)
	}
	if d := Parse(got); d.Perfil() != "lnd-1.1" || d.Ambito() != "spec/x" {
		t.Fatalf("header still readable: %q %q", d.Perfil(), d.Ambito())
	}
}
