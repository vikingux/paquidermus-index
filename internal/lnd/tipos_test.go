package lnd

import (
	"encoding/json"
	"os"
	"testing"
)

func TestTablaTiposSinChoques(t *testing.T) {
	visto := map[string]string{}
	for _, e := range TablaTipos {
		for _, n := range append([]string{e.EN, e.ES}, e.Alias...) {
			if o, ok := visto[n]; ok && o != e.EN {
				t.Fatalf("«%s» es de %s y de %s", n, o, e.EN)
			}
			visto[n] = e.EN
		}
	}
	if len(TablaTipos) < 70 {
		t.Fatalf("tabla corta: %d", len(TablaTipos))
	}
}

func TestTipoCanon(t *testing.T) {
	for in, want := range map[string]string{
		"tarea": "task", "task": "task", "Tarea": "task", "afirmacion": "claim", "nota": "note",
		"proceso": "process", "paso": "step", "fuente": "source", "accion": "action", "experiencia": "experience",
		"decision": "decision", "tablero": "board", "tumba": "tombstone", "retira": "retire", "tipo": "type",
		"codigo": "code", "x-org-fantasma": "x-org-fantasma", "receta": "receta", "legal.tarea": "legal.task",
		// decisiones q-t (2026-11-11)
		"carril": "lane", "lane": "lane", "perfil-persona": "persona", "persona": "persona", "profile": "persona",
		"meta": "goal", "paquete": "package", "historia": "historia", "repaso": "repaso", "producto": "producto",
		"cita": "cita", "quote": "quote",
	} {
		if got := TipoCanon(in); got != want {
			t.Errorf("TipoCanon(%q) = %q, quiero %q", in, got, want)
		}
	}
}

func TestParseCanonYAvisoAlias(t *testing.T) {
	src := "# x\n@tarea t-1\ntitulo: a\n@@\n@task t-2\ntitulo: b\n@@\n"
	d := Parse(src)
	if d.Bloques[0].Tipo != "tarea" || d.Bloques[0].Canon != "task" || d.Bloques[1].Canon != "task" {
		t.Fatalf("canon: %+v", d.Bloques)
	}
	for _, x := range d.Diags {
		if x.Codigo == "LND-TIP-001" {
			t.Fatal("el aviso de alias debe estar apagado por defecto")
		}
	}
	d = ParseCon(src, Opciones{AvisarAlias: true})
	n := 0
	for _, x := range d.Diags {
		if x.Codigo == "LND-TIP-001" {
			n++
			if x.Nivel != "info" || x.Linea != 2 {
				t.Fatalf("aviso: %+v", x)
			}
		}
	}
	if n != 1 {
		t.Fatalf("avisos de alias: %d, quiero 1 (solo @tarea)", n)
	}
}

func TestFixturesTipos(t *testing.T) {
	raw, err := os.ReadFile("testdata/conformance/fixtures-tipos.json")
	if err != nil {
		t.Fatal(err)
	}
	var f Fixtures
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.Cases {
		for _, estricto := range []bool{true, false} {
			if dif := Comparar(c, Observar(c, f.Profile), estricto); len(dif) > 0 {
				t.Errorf("%s (estricto=%v): %v", c.ID, estricto, dif)
			}
		}
	}
}

// q-t06: «cita» está reservada (cita/ancla de 1.4 §15.2) y no es alias de ningún tipo;
// q-t05: «profile» sigue aceptándose como nombre anterior de persona, pero no es español.
func TestReservadosYAliasAnteriores(t *testing.T) {
	if !EsReservado("cita") || !EsReservado("Cita") || EsReservado("quote") {
		t.Fatal("reservados")
	}
	if EsAliasES("profile") || !EsAliasES("perfil-persona") || EsAliasES("cita") {
		t.Fatal("EsAliasES")
	}
	d := ParseCon("# x\n@cita c-1\ntexto: a\n@@\n@profile p-1\nnombre: b\n@@\n", Opciones{AvisarAlias: true})
	if d.Bloques[0].Canon != "cita" || d.Bloques[1].Canon != "persona" {
		t.Fatalf("%+v", d.Bloques)
	}
	for _, x := range d.Diags {
		if x.Codigo == "LND-TIP-001" {
			t.Fatalf("ni cita ni profile son alias español: %+v", x)
		}
	}
}
