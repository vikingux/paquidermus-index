package lnd

import (
	"testing"
)

// TestDecisionParidadConReferencia fija las reglas de @decision del validador
// de referencia (lnd_check_v12.py): LND-DEC-001 sin pregunta, -002 menos de dos
// opciones, -003 criterio mal formado, -004 elegida fuera de las opciones y
// -005 estado decidida sin elegida o sin fecha.
//
// Sin estas reglas el validador Go aprobaba en silencio 255 avisos sobre
// ejemplos/montecristi-lean/interpretaciones.lnd que el validador Python sí da
// (medido el 31-dic-2026: 65 DEC-001, 65 DEC-002, 65 DEC-004, 60 DEC-005).
func TestDecisionReglasDeReferencia(t *testing.T) {
	casos := []struct {
		nombre string
		lnd    string
		codigo string
	}{
		{
			"sin pregunta",
			"# T\n\n---\n\n@decision d1\nopciones: a · b\n@@\n",
			"LND-DEC-001",
		},
		{
			"una sola opcion",
			"# T\n\n---\n\n@decision d1\npregunta: ¿?\nopciones: a\n@@\n",
			"LND-DEC-002",
		},
		{
			"criterio con una nota por opcion",
			// 3 opciones y solo 2 notas: falta una
			"# T\n\n---\n\n@decision d1\npregunta: ¿?\nopciones: a · b · c\ncriterio: peso | 5 | 4 | 4\n@@\n",
			"LND-DEC-003",
		},
		{
			"elegida fuera de las opciones",
			"# T\n\n---\n\n@decision d1\npregunta: ¿?\nopciones: a · b\nelegida: z\n@@\n",
			"LND-DEC-004",
		},
		{
			"decidida sin fecha",
			"# T\n\n---\n\n@decision d1\npregunta: ¿?\nopciones: a · b\nelegida: a\nestado: decidida\n@@\n",
			"LND-DEC-005",
		},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			r := Validate(c.lnd, ValidateOpts{SkipSchema: true})
			encontrado := false
			for _, d := range r.Diagnosticos {
				if d.Codigo == c.codigo {
					encontrado = true
				}
			}
			if !encontrado {
				t.Fatalf("esperaba %s y no salió; diagnósticos: %+v", c.codigo, r.Diagnosticos)
			}
		})
	}
}

// TestDecisionBienFormadaNoAvisa: una decisión completa no debe generar avisos
// de las reglas nuevas (evita que el trinquete muerda documentos correctos).
func TestDecisionBienFormadaNoAvisa(t *testing.T) {
	src := "# T\n\n---\n\n@decision d1\npregunta: ¿qué registro?\n" +
		"opciones: a · b\ncriterio: peso | 5 | 4 | 4\nelegida: a\n" +
		"confianza: 0.9\nestado: decidida\nfecha: 2026-12-31\n@@\n"
	r := Validate(src, ValidateOpts{SkipSchema: true})
	for _, d := range r.Diagnosticos {
		if len(d.Codigo) >= 8 && d.Codigo[:8] == "LND-DEC-" {
			t.Fatalf("documento bien formado con aviso %s: %s", d.Codigo, d.Mensaje)
		}
	}
}
