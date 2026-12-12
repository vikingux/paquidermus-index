package esquema

import (
	"reflect"
	"strings"
	"testing"
)

// Self-Improvement Memory fields on @schema-change (backlog): read in English and Spanish,
// kept by BloqueCambio, grouped by problem, and never part of the content id.
func TestCamposAutomejora(t *testing.T) {
	src := chg("c1", "op: rename\npack: logistics\ntarget: shipment\nnew: consignment\nproblem: Ambiguous shipment name\nrationale: Customers say consignment\npredicted_impact: 120 blocks renamed on fmt --canonical\n") +
		chg("c2", "op: add-alias\npack: logistics\ntarget: container\nnew: caja\nproblema: ambiguous   shipment name\njustificación: Spanish users\nimpacto_previsto: none\nimpacto_observado: 3 files used it in a week\n") +
		chg("c3", "op: add-alias\npack: logistics\ntarget: customs\nnew: despacho\n")
	l := LeerCambios(src)
	if len(l.Cambios) != 3 {
		t.Fatalf("%+v", l)
	}
	c2 := l.Cambios[1]
	if c2.Problem != "ambiguous   shipment name" || c2.Rationale != "Spanish users" || c2.PredictedImpact != "none" || c2.ObservedImpact != "3 files used it in a week" {
		t.Fatalf("spanish keys: %+v", c2)
	}
	want := []GrupoProblema{{Problem: "Ambiguous shipment name", Changes: []string{"c1", "c2"}}}
	if got := Problemas(l.Cambios); !reflect.DeepEqual(got, want) {
		t.Fatalf("groups: %+v", got)
	}
	sin := c2
	sin.Problem, sin.Rationale, sin.PredictedImpact, sin.ObservedImpact = "", "", "", ""
	if HuellaCambio(sin) != HuellaCambio(c2) {
		t.Fatal("the fields must not change the content id")
	}
	b := BloqueCambio(l.Cambios[0])
	for _, k := range []string{"problem: Ambiguous shipment name\n", "rationale: Customers say consignment\n", "predicted_impact: 120 blocks"} {
		if !strings.Contains(b, k) {
			t.Fatalf("BloqueCambio lost %q:\n%s", k, b)
		}
	}
	if back := LeerCambios(b).Cambios[0]; back.Problem != l.Cambios[0].Problem || back.PredictedImpact != l.Cambios[0].PredictedImpact {
		t.Fatalf("round trip: %+v", back)
	}
	for _, d := range l.Diags {
		if d.Level == "error" {
			t.Fatalf("the fields must not be errors: %+v", d)
		}
	}
}
