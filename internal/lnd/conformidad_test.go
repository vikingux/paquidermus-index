package lnd

import (
	"encoding/json"
	"os"
	"testing"
)

// TestConformidad corre los 13 fixtures L0–L4 del kit (copia en testdata/, ver README).
// Modo equivalente: pasa todo salvo L0-03, que exige «#id» y clave sintética de «lnd: 2»
// (descartado): ese fallo es esperado y se registra. Modo estricto: se registra.
func TestConformidad(t *testing.T) {
	raw, err := os.ReadFile("testdata/conformance/fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx Fixtures
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Cases) != 13 {
		t.Fatalf("casos: %d", len(fx.Cases))
	}
	estrictos := 0
	for _, c := range fx.Cases {
		o := Observar(c, fx.Profile)
		if f := Comparar(c, o, false); len(f) > 0 && Rechazados[c.ID] == "" {
			t.Errorf("%s (equivalente): %v", c.ID, f)
		}
		if f := Comparar(c, o, true); len(f) == 0 {
			estrictos++
		} else {
			t.Logf("%s (estricto): %v", c.ID, f)
		}
		if Rechazados[c.ID] != "" && len(Comparar(c, o, false)) == 0 {
			t.Errorf("%s pasa: ¿se coló %s?", c.ID, Rechazados[c.ID])
		}
	}
	t.Logf("conformidad: %d/%d estricto", estrictos, len(fx.Cases))
}

// El valor cero de Opciones es el parser 1.2: «@legal.contrato» no abre bloque. «#id» nunca se quita.
func TestBorrador14SoloConOpcion(t *testing.T) {
	src := "# T\n@legal.contrato c-1\n@@\n@receta #r1\n@@\n@receta\n@@\n"
	d := Parse(src)
	// en 1.2 «@legal.contrato c-1» es texto de la intro y su «@@» da LND-SYN-001
	if len(d.Bloques) != 2 || d.Bloques[0].ID != "#r1" || d.Bloques[1].ID != "" || len(d.Diags) != 1 {
		t.Fatalf("1.2: %+v", d.Bloques)
	}
	d = ParseCon(src, Opciones{Borrador14: true})
	if d.Bloques[0].Tipo != "legal.contrato" || d.Bloques[1].ID != "#r1" || d.Bloques[2].ID != "" {
		t.Fatalf("1.4: %+v", d.Bloques)
	}
}

func TestResolverAncla13(t *testing.T) {
	d := Parse("# T\n// perfil: lnd-1.3\n@nota n-1\ntitulo: Uno\n\nCuerpo.\n@@\n@nota\nsin id\n@@\n")
	h := d.HashAncla(&d.Bloques[0])
	casos := map[string]string{
		"a.lnd#n-1@" + h:                         CitaOK,
		"a.lnd#n-1@000000000000":                 CitaStale,
		"a.lnd#n-9@" + h:                         CitaMissing,
		"b.lnd#n-1@" + h:                         CitaMissing,
		"a.lnd#~1@" + d.HashAncla(&d.Bloques[1]): CitaOK,
		"a.lnd#~7@" + h:                          CitaMissing,
		"basura":                                 CitaInvalid,
	}
	for c, want := range casos {
		if got := ResolverCita(d, "a.lnd", c); got != want {
			t.Errorf("%s: %s ≠ %s", c, got, want)
		}
	}
	if len(d.Estructura()) != 0 {
		t.Fatalf("estructura: %+v", d.Estructura())
	}
	if ds := Parse("# T\n// perfil: lnd-1.4\n").Estructura(); len(ds) != 1 || ds[0].Codigo != "LND-VER-003" {
		t.Fatalf("VER-003: %+v", ds)
	}
}
