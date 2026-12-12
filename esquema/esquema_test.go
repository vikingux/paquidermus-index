package esquema

import (
	"strings"
	"testing"

	"paquidermus/internal/lnd"
)

// El registro embebido está generado desde la tabla: nombre = canónico inglés y el nombre
// español es alias. Si alguien edita uno sin el otro, falla.
func TestRegistroIgualTabla(t *testing.T) {
	if out, _ := ReescribirTipos(Defecto); out != Defecto {
		t.Fatal("lnd-esquema.lnd no está al día con lexico.json: go run ./esquema/gentipos esquema/lnd-esquema.lnd")
	}
	e := Cargar(Defecto)
	for _, fila := range lnd.TablaTipos {
		if !strings.HasPrefix(fila.Origen, "spec") && !strings.HasPrefix(fila.Origen, "registro") {
			continue
		}
		if !e.Conocido(fila.EN) {
			t.Errorf("%s no está en el registro con su nombre inglés", fila.EN)
		}
		if got := e.TipoCanon(fila.ES); got != fila.EN {
			t.Errorf("TipoCanon(%s) = %s, quiero %s", fila.ES, got, fila.EN)
		}
	}
}

func TestCapaConAliasEspanolAmpliaElCanonico(t *testing.T) {
	e := Cargar(Defecto, "# capa\n\n@tipo b-tarea\nnombre: tarea\nfaceta: sprint\n@@\n")
	if e.Tipos["tarea"] != nil {
		t.Fatal("la capa creó un tipo «tarea» aparte del canónico «task»")
	}
	if !e.EsFaceta("task", "sprint") || e.Familia("task") != "productividad" {
		t.Fatalf("la capa no amplió task: %+v", e.Tipos["task"])
	}
	e2 := Cargar(Defecto, "# capa en inglés\n\n@type b-x\nnombre: receta\nfamilia: cocina\nalias: recipe\n@@\n")
	if e2.TipoCanon("recipe") != "receta" || e2.Familia("receta") != "cocina" {
		t.Fatalf("@type en una capa: %v %v", e2.TipoCanon("recipe"), e2.Familia("receta"))
	}
}

func TestRegistroQT(t *testing.T) {
	e := Cargar(Defecto)
	for in, want := range map[string]string{"profile": "persona", "perfil-persona": "persona", "cita": "cita", "quote": "quote", "carril": "lane"} {
		if g := e.TipoCanon(in); g != want {
			t.Errorf("%s → %s, quiero %s", in, g, want)
		}
	}
	if e.Conocido("cita") || !e.Conocido("persona") || e.Conocido("profile") {
		t.Fatal("conocidos")
	}
	// una capa que intente «alias: cita» no la convierte en alias
	e = Cargar(Defecto, "@tipo x\nnombre: quote\nalias: cita\n@@\n")
	if e.TipoCanon("cita") != "cita" {
		t.Fatal("cita reservada")
	}
}

// Cada @campo del registro (nombre y alias) resuelve en el léxico a una sola clave canónica,
// y los tipos y claves en chino del registro son los del léxico (sin una segunda tabla zh).
func TestRegistroCamposEnLexico(t *testing.T) {
	e := Cargar(Defecto)
	if len(e.Campos) < 70 {
		t.Fatalf("registro corto: %d campos", len(e.Campos))
	}
	for n := range e.Campos {
		c := lnd.CampoCanon(n)
		for a, dueno := range e.aCampo {
			if dueno == n && lnd.CampoCanon(a) != c {
				t.Errorf("@campo %s: alias %q → %q en el léxico, quiero %q", n, a, lnd.CampoCanon(a), c)
			}
		}
	}
	for _, f := range lnd.TablaTipos {
		for _, z := range f.ZH {
			if e.TipoCanon(z) != f.EN {
				t.Errorf("zh %q: registro %q, léxico %q", z, e.TipoCanon(z), f.EN)
			}
		}
	}
}

// relayed 2026-11-11, round 2: el registro (hash fijo) declara alias zh, pero mientras el
// léxico los tenga en pending-eval el esquema no los registra.
func TestRegistroSinZHPendiente(t *testing.T) {
	e := Cargar(Defecto)
	if e.TipoCanon("任务") != "任务" || e.TipoCanon("tarea") != "task" {
		t.Fatalf("tipo: %s %s", e.TipoCanon("任务"), e.TipoCanon("tarea"))
	}
	if _, ok := e.aCampo["标题"]; ok {
		t.Fatal("clave zh pendiente registrada como alias")
	}
	if _, ok := e.aCampo["titulo"]; !ok {
		t.Fatal("alias español perdido")
	}
}
