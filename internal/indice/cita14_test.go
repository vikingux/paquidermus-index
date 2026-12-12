package indice

import (
	"strings"
	"testing"
)

// Draft 1.4 §15.2 citation form «doc · @type id · h:12hex» in resolve and in citations export.
func TestResolveCita14(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "docs/plan.lnd", "# Plan\n\n@tarea t-1\ntitulo: Primera\nestado: abierto\n@@\n\n@nota n-1\ntitulo: Otra\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	mustScan(w)
	ok := w.Resolve("docs/plan.lnd#t-1@000000000000", false).CurrentAnchor
	h := ok[len(ok)-12:]
	casos := []struct{ cita, status, warn string }{
		{"docs/plan.lnd · @task t-1 · h:" + h, AnchorOK, ""},
		{"docs/plan.lnd · @tarea t-1 · h:" + strings.ToUpper(h), AnchorOK, ""}, // type alias, hex case
		{"docs/plan.lnd·@task t-1·h:" + h, AnchorOK, ""},
		{"docs/plan.lnd · @task t-1 · h:0123456789ab", AnchorStale, "anchor-stale"},
		{"docs/plan.lnd · @task t-1", AnchorStale, WarnSinHash},
		{"docs/plan.lnd · @note t-1 · h:" + h, AnchorMissing, ""},
		{"docs/plan.lnd · @task t-9 · h:" + h, AnchorMissing, ""},
		{"docs/plan.lnd · @task t-1 · h:abc", AnchorInvalid, ""},
	}
	for _, c := range casos {
		r := w.Resolve(c.cita, false)
		if r.Status != c.status || r.Warning != c.warn || r.Verified != (c.status == AnchorOK) {
			t.Errorf("%q: %s %q verified=%v (%s)", c.cita, r.Status, r.Warning, r.Verified, r.Error)
		}
		if c.status == AnchorOK && r.CurrentAnchor != ok {
			t.Errorf("%q: current anchor %s", c.cita, r.CurrentAnchor)
		}
	}
	if !LooksLikeAnchor("docs/plan.lnd · @task t-1 · h:"+h) || LooksLikeAnchor("docs/plan.lnd · @task t-1") {
		t.Fatal("LooksLikeAnchor")
	}
	// in a file: «cita:» relative to the citing file, and inline in prose
	escribir(t, raiz, "docs/informe.lnd", "# Informe\n\n@nota i-1\ntitulo: Cita\ncita: plan.lnd · @tarea t-1 · h:"+h+"\nfuente: docs/plan.lnd · @nota n-1\n\nVer docs/plan.lnd · @task t-1 · h:"+h+" y docs/plan.lnd#t-1@"+h+".\n@@\n")
	mustScan(w)
	f, err := w.Citations("docs/informe.lnd", "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for i, c := range f.Citations {
		got = append(got, c.Status+"@"+string(rune('0'+f.Positions[i].Line)))
	}
	// cita: (line 5, relative doc), inline 1.4 and canonical (line 8); «fuente:» without h: in a
	// non-cita key is prose, not taken
	if strings.Join(got, " ") != "ok@5 ok@8 ok@8" || f.Positions[1].Column >= f.Positions[2].Column {
		t.Fatalf("citations: %v %+v", got, f.Positions)
	}
	if f.Citations[0].Anchor != "plan.lnd · @tarea t-1 · h:"+h {
		t.Fatalf("anchor as written: %q", f.Citations[0].Anchor)
	}
}
