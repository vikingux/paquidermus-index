package indice

import (
	"strings"
	"testing"
)

// Corpus sintético: un roadmap, un doc de producto, uno legal y uno sin ámbito.
func corpusLane0(t *testing.T) *Workspace {
	t.Helper()
	raiz := t.TempDir()
	escribir(t, raiz, "roadmap.lnd", `// id: plan.roadmap · ámbito: roadmap · perfil: lnd-1.3
# Plan

@task t-a
titulo: Motor
estado: hecho
entrega: build 12

@task t-b
titulo: Tablero
estado: en curso
prioridad: alta

@task t-c
title: Visor
status: done

@cta c-plan
texto: Cerrar el visor

@decision ad-013
pregunta: ¿Qué motor de render?
opcion: A · canvas
opcion: B · dom
opcion: C · híbrido
puntaje: 7.1
puntaje: 9.4
puntaje: 6.0
elegida: B · dom
estado: vigente
`)
	escribir(t, raiz, "producto.lnd", `// id: producto.indice · perfil: lnd-1.3
# Producto

ambito: producto

@tarea t-d
titulo: Precios
estado: pendiente

@cta c-prod
texto: Probar gratis

@decision producto.licencia
pregunta: ¿Licencia?
elegida: MIT

@decision d-motor-2
pregunta: ¿Que motor de render?
elegida: canvas

@decision d-vieja
pregunta: ¿Logo?
elegida: azul
estado: descartada

@stat s-1
valor: 42
unidad: %
etiqueta: retención
`)
	escribir(t, raiz, "legal.lnd", `// id: legal.indice · ámbito: legal
# Legal

@decision d-licencia-l
pregunta: ¿Licencia?
dominio: legal
elegida: CC-BY
`)
	escribir(t, raiz, "suelto.lnd", "# Suelto\n\n@task t-z\ntitulo: Fuera de ámbito\nestado: bloqueado\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	w.Scan(".", false)
	return w
}

func TestLane0(t *testing.T) {
	w := corpusLane0(t)
	r, err := w.Lane0(Lane0Opts{AsOf: "2026-11-11"})
	if err != nil {
		t.Fatal(err)
	}
	// 1. ámbito declarado: suelto.lnd queda fuera; --all lo incluye.
	if r.Corpus.Docs != 3 || r.Corpus.Of != 4 || r.Counts["bloqueado"] != 0 {
		t.Fatalf("ámbito: %+v %v", r.Corpus, r.Counts)
	}
	all, _ := w.Lane0(Lane0Opts{AsOf: "2026-11-11", Scope: []string{"*"}})
	if all.Corpus.Docs != 4 || all.Counts["bloqueado"] != 1 {
		t.Fatalf("--all: %+v %v", all.Corpus, all.Counts)
	}
	solo, _ := w.Lane0(Lane0Opts{AsOf: "2026-11-11", Scope: []string{"Legal"}})
	if solo.Corpus.Docs != 1 || len(solo.Decisions) != 1 || solo.Decisions[0].Domain != "legal" {
		t.Fatalf("--scope legal: %+v", solo)
	}
	// tipos en español e inglés cuentan igual; estado canónico («en curso», «done»).
	if r.Counts["hecho"] != 2 || r.Counts["en_curso"] != 1 || r.Counts["pendiente"] != 1 {
		t.Fatalf("conteos: %v", r.Counts)
	}
	// 3. estado ≠ entrega
	if len(r.WithoutEvidence) != 1 || r.WithoutEvidence[0].ID != "t-c" {
		t.Fatalf("sin evidencia: %+v", r.WithoutEvidence)
	}
	// 2. conflicto: misma pregunta (sin tildes ni mayúsculas) y distinta elegida, sin
	// dominio o del mismo; ¿Licencia? en «@decision producto.licencia» (id cualificado, 1.4 §23.2) y con
	// «dominio: legal» es homónimo.
	if len(r.Conflicts) != 1 || len(r.Conflicts[0].Respuestas) != 2 ||
		r.Conflicts[0].Respuestas[0].ID != "ad-013" || r.Conflicts[0].Respuestas[1].ID != "d-motor-2" {
		t.Fatalf("conflictos: %+v", r.Conflicts)
	}
	// 4. puntaje de la opción elegida (ad-013 → 9.4, no el primero ni el máximo)
	var ad *C0Decision
	for i := range r.Decisions {
		if r.Decisions[i].ID == "ad-013" {
			ad = &r.Decisions[i]
		}
		if r.Decisions[i].ID == "d-vieja" {
			t.Fatal("una decisión descartada no es vigente")
		}
	}
	if ad == nil || ad.Puntaje != "9.4" || r.Decisions[0].ID != "ad-013" {
		t.Fatalf("ad-013: %+v", r.Decisions)
	}
	// siguiente paso: el cta del roadmap antes que el de producto
	if r.Next == nil || r.Next.ID != "c-plan" || len(r.Metrics) != 1 {
		t.Fatalf("next/metrics: %+v %+v", r.Next, r.Metrics)
	}
	txt := r.Text(false)
	for _, s := range []string{"CONTEXT · 2026-11-11 · scope declared scope · 3/4 documents",
		"STATE  done 2 · in progress 1 · pending 1", "CONFLICT ¿Qué motor de render?",
		"          ad-013 → B · dom (9.4)", "DONE WITHOUT EVIDENCE t-c", "NEXT c-plan · Cerrar el visor",
		"METRICS  42% retención"} {
		if !strings.Contains(txt, s) {
			t.Fatalf("falta %q en:\n%s", s, txt)
		}
	}
	if strings.Index(txt, "CONFLICT") > strings.Index(txt, "DECISION") {
		t.Fatalf("los conflictos van primero:\n%s", txt)
	}
	// 5. mismo índice ⇒ misma salida byte a byte (también tras reabrir y reindexar)
	r2, _ := w.Lane0(Lane0Opts{AsOf: "2026-11-11"})
	w.Scan(".", true)
	r3, _ := w.Lane0(Lane0Opts{AsOf: "2026-11-11"})
	if r2.Text(false) != txt || r3.Text(false) != txt {
		t.Fatalf("no determinista:\n%s\n---\n%s", txt, r3.Text(false))
	}
	// coincidencias por palabra (FTS), solo del ámbito
	q, _ := w.Lane0(Lane0Opts{AsOf: "2026-11-11", Query: "visor"})
	if len(q.Matches) == 0 || q.MatchMode == "" {
		t.Fatalf("coincidencias: %+v", q.Matches)
	}
	for _, m := range q.Matches {
		if m.Doc == "suelto.lnd" {
			t.Fatal("coincidencia fuera de ámbito")
		}
	}
}

func TestPuntajeElegida(t *testing.T) {
	ops := []string{"A", "B", "C"}
	for _, c := range []struct {
		pts  []string
		eleg string
		want string
	}{{[]string{"1", "2", "3"}, "b", "2"}, {[]string{"5"}, "C", "5"}, {[]string{"1", "2"}, "B", ""}, {nil, "A", ""}, {[]string{"1", "2", "3"}, "Z", ""}} {
		if g := PuntajeElegida(ops, c.pts, c.eleg); g != c.want {
			t.Errorf("%v %s: %q != %q", c.pts, c.eleg, g, c.want)
		}
	}
	if g := OpcionesDecision(nil, "a · b | c"); len(g) != 2 {
		t.Errorf("«|» manda: %v", g)
	}
}

// Un índice anterior a archivo.ambito lee el ámbito del disco hasta reindexar.
func TestLane0IndiceSinAmbito(t *testing.T) {
	w := corpusLane0(t)
	if _, err := w.DB.Exec("UPDATE archivo SET ambito=NULL"); err != nil {
		t.Fatal(err)
	}
	r, err := w.Lane0(Lane0Opts{AsOf: "x"})
	if err != nil || r.Corpus.Docs != 3 {
		t.Fatalf("%v %+v", err, r.Corpus)
	}
}

// Open and pending decisions get their own section, with options, in a stable order.
func TestLane0DecisionesAbiertas(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "d.lnd", `// profile: lnd-1.1 · scope: ops
# D

@decision d-z
question: Which carrier for next month?
options: Carrier X · Carrier Y · Carrier Z
candidates: Carrier Z · Carrier X
status: open
@@

@decision d-a
pregunta: ¿Consolidar?
opciones: Consolidar | Seguir igual
estado: pendiente
@@

@decision d-b
question: Which route?
options: Direct · Transshipment
chosen: Direct
status: decided
@@

@decision d-c
question: Old idea
options: A · B
status: descartada
@@
`)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	mustScan(w)
	r, err := w.Lane0(Lane0Opts{AsOf: "2026-11-11", Scope: []string{"*"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Decisions) != 1 || r.Decisions[0].ID != "d-b" {
		t.Fatalf("decided: %+v open %+v", r.Decisions, r.OpenDecisions)
	}
	if len(r.OpenDecisions) != 2 || r.OpenDecisions[0].ID != "d-a" || r.OpenDecisions[1].ID != "d-z" {
		t.Fatalf("open: %+v", r.OpenDecisions)
	}
	z := r.OpenDecisions[1]
	if z.Estado != "abierta" || len(z.Opciones) != 3 || z.Opciones[2].Opcion != "Carrier Z" || strings.Join(z.Candidatas, ",") != "Carrier Z,Carrier X" {
		t.Fatalf("d-z: %+v", z)
	}
	txt := r.Text(false)
	want := "OPEN DECISION  d-a · ¿Consolidar? · pendiente · options: Consolidar | Seguir igual\nOPEN DECISION  d-z · Which carrier for next month? · abierta · options: Carrier X | Carrier Y | Carrier Z · candidates: Carrier Z | Carrier X\n"
	if !strings.Contains(txt, want) || !strings.Contains(txt, "DECISION  d-b · Which route? → Direct") {
		t.Fatalf("text:\n%s", txt)
	}
	r2, _ := w.Lane0(Lane0Opts{AsOf: "2026-11-11", Scope: []string{"*"}})
	if r2.Text(false) != txt {
		t.Fatal("not deterministic")
	}
}
