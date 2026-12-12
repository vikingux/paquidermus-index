package indice

import "testing"

func TestImpactProblemas(t *testing.T) {
	w := nuevo(t)
	src := "@schema-change a1\nop: add-alias\npack: logistics\ntarget: container\nnew: caja\nproblem: p-1\nobserved_impact: ok\n@@\n\n@schema-change a2\nop: add-alias\npack: logistics\ntarget: customs\nnew: despacho\nproblem: p-1\n@@\n"
	rep, err := w.Impact(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Problems) != 1 || len(rep.Problems[0].Changes) != 2 {
		t.Fatalf("problems: %+v", rep.Problems)
	}
	for _, c := range rep.Changes {
		if c.ID == "a1" && c.ObservedImpact != "ok" {
			t.Fatalf("impact lost the field: %+v", c.Cambio)
		}
	}
}
