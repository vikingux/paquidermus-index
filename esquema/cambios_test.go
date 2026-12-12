package esquema

import (
	"slices"
	"strings"
	"testing"
)

func codigos(ds []DiagCambio) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Code)
	}
	return out
}

func chg(id, cuerpo string) string { return "@schema-change " + id + "\n" + cuerpo + "@@\n\n" }

func TestLeerCambiosValidacion(t *testing.T) {
	src := "# lote\n\n" +
		chg("c1", "op: explode\npack: p\ntarget: a\nstatus: approved\n") +
		chg("c2", "op: rename\npack: p\ntarget: a\nstatus: approved\n") +
		chg("c3", "op: add-alias\npack: p\ntarget: a\nnew: b\nstatus: maybe\n") +
		chg("c3", "op: retire\npack: p\ntarget: z\n") +
		chg("c5", "op: retire\nkind: edge\npack: p\ntarget: z\n") +
		chg("c6", "op: move\nkind: field\npack: p\ntarget: f\nnew: q\n") +
		chg("c7", "op: rename\npack: p\ntarget: w\nnew: Bad Name\nstatus: approved\n")
	l := LeerCambios(src)
	got := codigos(l.Diags)
	for _, want := range []string{ChgOpDesconocida, ChgFaltaArg, ChgEstado, ChgIDDuplicado, ChgClase, ChgNombre} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	if l.Cambios[3].Status != StatusProposed {
		t.Errorf("default status: %q", l.Cambios[3].Status)
	}
}

func TestLeerCambiosConflictosYReemplaza(t *testing.T) {
	src := chg("a1", "op: rename\npack: p\ntarget: a\nnew: b\nstatus: approved\n") +
		chg("a2", "op: retire\npack: p\ntarget: a\nstatus: approved\n") +
		chg("a3", "op: rename\npack: p\ntarget: x\nnew: b\nstatus: approved\n")
	if got := codigos(LeerCambios(src).Diags); strings.Count(strings.Join(got, ","), ChgConflicto) != 2 {
		t.Fatalf("conflicts: %v", got)
	}
	// a later change that «replaces:» the earlier one supersedes it: no conflict
	src2 := chg("a1", "op: rename\npack: p\ntarget: a\nnew: b\nstatus: approved\n") +
		chg("a2", "op: rename\npack: p\ntarget: a\nnew: c\nstatus: approved\nreplaces: a1\n") +
		chg("a3", "op: rename\npack: p\ntarget: c\nnew: d\nstatus: approved\nreplaces: nope\n")
	l := LeerCambios(src2)
	if l.Errores() || !slices.Equal(l.Superseded, []string{"a1"}) || !slices.Contains(codigos(l.Diags), ChgReemplazaNada) {
		t.Fatalf("replaces: %+v", l)
	}
	// Spanish alias and keys read the same
	es := LeerCambios("@cambio-esquema e1\noperacion: rename\nclase: campo\npack: p\nobjetivo: ruta\nnuevo: path\nestado: aprobado\nmotivo: x\n@@\n")
	if len(es.Cambios) != 1 || es.Cambios[0].Kind != "field" || es.Cambios[0].Status != StatusApproved || es.Cambios[0].New != "path" || es.Errores() {
		t.Fatalf("es: %+v", es)
	}
}
