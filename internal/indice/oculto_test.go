package indice

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Unique tokens so a leak is obvious in excerpts, titles and bodies.
const (
	tokVis    = "VISIBLE_LOTUS_TOKEN"
	tokHid    = "HIDDEN_ZEBRA_TOKEN"
	tokTrue   = "HIDDEN_TRUE_TOKEN"
	tokYes    = "HIDDEN_YES_TOKEN"
	tokSi     = "HIDDEN_SI_ACUTE_TOKEN"
	tokNo     = "VISIBLE_OCULTO_NO_TOKEN"
	tokSecret = "HIDDEN_SECRET_BODY"
)

func conOculto(t *testing.T) *Workspace {
	t.Helper()
	raiz := t.TempDir()
	src := `# Notes

// profile: lnd-1.1 · scope: demo · id: notes

---

@task t-vis
title: Visible lotus ` + tokVis + `
status: pending
depends_on: t-hid
@@

@task t-hid
title: Hidden zebra ` + tokHid + `
oculto: si
status: pending
depends_on: t-vis

` + tokSecret + `
@@

@task t-hid-true
title: Hidden true ` + tokTrue + `
hidden: true
@@

@task t-hid-yes
title: Hidden yes ` + tokYes + `
hidden: yes
@@

@task t-hid-si
title: Hidden acute ` + tokSi + `
oculto: sí
@@

@task t-vis-no
title: Open with no ` + tokNo + `
oculto: no
@@

@task t-hid-back
title: Hidden backlink
oculto: si
depends_on: t-vis
@@
`
	escribir(t, raiz, "notes.lnd", src)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	mustScan(w)
	return w
}

func idsDe(res []Resultado) []string {
	var out []string
	for _, r := range res {
		out = append(out, r.ID)
	}
	return out
}

func contieneTok(res []Resultado, tok string) bool {
	for _, r := range res {
		if strings.Contains(r.ID, tok) || strings.Contains(r.Titulo, tok) || strings.Contains(r.Extracto, tok) || strings.Contains(r.Texto, tok) {
			return true
		}
	}
	return false
}

func TestConsultaOculta(t *testing.T) {
	w := conOculto(t)
	res, _, err := w.Consulta(Filtro{Texto: "TOKEN", Max: 50, ConTexto: true})
	if err != nil {
		t.Fatal(err)
	}
	if contieneTok(res, tokHid) || contieneTok(res, tokTrue) || contieneTok(res, tokYes) || contieneTok(res, tokSi) || contieneTok(res, tokSecret) {
		t.Fatalf("query leaked a hidden token: %+v", idsDe(res))
	}
	if !contieneTok(res, tokVis) || !contieneTok(res, tokNo) {
		t.Fatalf("query missed a visible token: %+v", idsDe(res))
	}

	// A term that lives only in a hidden body must not even yield a snippet.
	res, _, err = w.Consulta(Filtro{Texto: "HIDDEN_SECRET_BODY", Max: 20, ConTexto: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 0 {
		t.Fatalf("query of a hidden-only term: %+v", res)
	}

	res, _, err = w.Consulta(Filtro{Texto: "HIDDEN_ZEBRA_TOKEN", Max: 20, IncludeHidden: true, ConTexto: true})
	if err != nil || !contieneTok(res, tokHid) {
		t.Fatalf("query --include-hidden: %v %+v", err, idsDe(res))
	}
}

func TestGetOculto(t *testing.T) {
	w := conOculto(t)
	// Hidden id without the flag: same as not found (do not reveal existence).
	for _, id := range []string{"t-hid", "t-hid-true", "t-hid-yes", "t-hid-si"} {
		rs, err := w.Get(id)
		if err != nil {
			t.Fatalf("get %s: %v", id, err)
		}
		if len(rs) != 0 {
			t.Fatalf("get %s without flag must look missing, got %+v", id, rs)
		}
		rs, err = w.GetOpts(id, ReadOpts{IncludeHidden: true})
		if err != nil || len(rs) != 1 || rs[0].ID != id {
			t.Fatalf("get %s with flag: %v %+v", id, err, rs)
		}
	}
	rs, err := w.Get("t-vis")
	if err != nil || len(rs) != 1 {
		t.Fatalf("get visible: %v %+v", err, rs)
	}
	rs, err = w.Get("t-vis-no")
	if err != nil || len(rs) != 1 {
		t.Fatalf("get oculto:no should be visible: %v %+v", err, rs)
	}
	rs, err = w.Get("no-such-id")
	if err != nil || len(rs) != 0 {
		t.Fatalf("missing id: %v %+v", err, rs)
	}
}

func TestContextOculto(t *testing.T) {
	w := conOculto(t)
	r, err := w.Context(context.Background(), nil, tokVis, 2000, true)
	if err != nil {
		t.Fatal(err)
	}
	blob := r.Text()
	for _, tok := range []string{tokHid, tokTrue, tokYes, tokSi, tokSecret, "t-hid-back"} {
		if strings.Contains(blob, tok) {
			t.Fatalf("context leaked %q:\n%s", tok, blob)
		}
	}
	if !strings.Contains(blob, tokVis) {
		t.Fatalf("context missed visible token:\n%s", blob)
	}

	r, err = w.ContextOpts(context.Background(), nil, tokHid, 2000, true, ReadOpts{IncludeHidden: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text(), tokHid) {
		t.Fatalf("context --include-hidden missed hidden token:\n%s", r.Text())
	}
	r, err = w.Context(context.Background(), nil, tokHid, 2000, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Blocks) != 0 {
		t.Fatalf("context of a hidden-only term leaked blocks: %+v", r.Blocks)
	}
}

func TestRelsOculto(t *testing.T) {
	w := conOculto(t)
	// rel of a hidden id looks like a missing one (empty).
	es, err := w.Rels("t-hid")
	if err != nil || len(es) != 0 {
		t.Fatalf("rel hidden without flag: %v %+v", err, es)
	}
	es, err = w.RelsOpts("t-hid", ReadOpts{IncludeHidden: true})
	if err != nil || len(es) == 0 {
		t.Fatalf("rel hidden with flag: %v %+v", err, es)
	}

	es, err = w.Rels("t-vis")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if e.Otro == "t-hid" && e.Existe {
			t.Fatalf("outgoing to hidden must look missing: %+v", e)
		}
		if e.Otro == "t-hid-back" {
			t.Fatalf("incoming from a hidden block leaked: %+v", e)
		}
	}
	es, err = w.RelsOpts("t-vis", ReadOpts{IncludeHidden: true})
	if err != nil {
		t.Fatal(err)
	}
	var sawOut, sawIn bool
	for _, e := range es {
		if e.Otro == "t-hid" && e.Sentido == DirOut && e.Existe {
			sawOut = true
		}
		if e.Otro == "t-hid-back" && e.Sentido == DirIn {
			sawIn = true
		}
	}
	if !sawOut || !sawIn {
		t.Fatalf("rel --include-hidden missing links: %+v", es)
	}
}

func TestResolveOculto(t *testing.T) {
	w := conOculto(t)
	rs, _ := w.GetOpts("t-hid", ReadOpts{IncludeHidden: true})
	if len(rs) != 1 || rs[0].Anchor == "" {
		t.Fatalf("need hidden anchor: %+v", rs)
	}
	a := rs[0].Anchor
	r := w.Resolve(a, true)
	if r.Status != AnchorMissing || r.Block != nil || r.Error == "" {
		t.Fatalf("resolve hidden without flag must look missing: %+v", r)
	}
	if strings.Contains(r.Error, tokHid) || strings.Contains(r.Error, tokSecret) || (r.Block != nil) {
		t.Fatalf("resolve missing leaked content: %+v", r)
	}
	r = w.ResolveOpts(a, true, ReadOpts{IncludeHidden: true})
	if r.Status != AnchorOK || r.Block == nil || !strings.Contains(r.Block.Texto, tokSecret) {
		t.Fatalf("resolve --include-hidden: %+v", r)
	}
}

func TestChangesOculto(t *testing.T) {
	w := conOculto(t)
	// First scan only records file_added. Adding a block to an existing file
	// produces a per-block «added» event on the next scan.
	src, err := os.ReadFile(filepath.Join(w.Raiz, "notes.lnd"))
	if err != nil {
		t.Fatal(err)
	}
	escribir(t, w.Raiz, "notes.lnd", string(src)+"\n@task t-hid-new\ntitle: Later hidden\noculto: si\n@@\n")
	mustScan(w)

	c, err := w.ChangesSince("", 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range c.Changes {
		if e.ID == "t-hid" || e.ID == "t-hid-true" || e.ID == "t-hid-yes" || e.ID == "t-hid-si" || e.ID == "t-hid-back" || e.ID == "t-hid-new" {
			t.Fatalf("changes leaked hidden id: %+v", e)
		}
	}
	c, err = w.ChangesSinceOpts("", 200, ReadOpts{IncludeHidden: true})
	if err != nil {
		t.Fatal(err)
	}
	var saw bool
	for _, e := range c.Changes {
		if e.ID == "t-hid-new" {
			saw = true
		}
	}
	if !saw {
		t.Fatalf("changes --include-hidden missed t-hid-new: %+v", c.Changes)
	}
}

func TestLane0Oculto(t *testing.T) {
	w := conOculto(t)
	r, err := w.Lane0(Lane0Opts{Scope: []string{"*"}, Query: "TOKEN", Limit: 20, AsOf: "2026-11-18"})
	if err != nil {
		t.Fatal(err)
	}
	blob := r.Text(true)
	for _, tok := range []string{tokHid, tokTrue, tokYes, tokSi, tokSecret} {
		if strings.Contains(blob, tok) {
			t.Fatalf("lane 0 leaked %q:\n%s", tok, blob)
		}
	}
	if !strings.Contains(blob, tokVis) {
		t.Fatalf("lane 0 missed visible token:\n%s", blob)
	}
	r, err = w.Lane0(Lane0Opts{Scope: []string{"*"}, Query: tokHid, Limit: 20, AsOf: "2026-11-18", IncludeHidden: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text(true), tokHid) {
		t.Fatalf("lane 0 --include-hidden missed hidden token")
	}
}

func TestOcultoLogistics(t *testing.T) {
	raiz, w := conLogistics(t)
	escribir(t, raiz, "hidden-shp.lnd", `# Hidden shipment (synthetic)

// profile: lnd-1.1 · scope: demo/logistics · id: hidden-shp

---

@shipment shp-hid
title: Covert crate HIDDEN_LOGISTICS_TOKEN
origin: Port A
destination: Port B
etd: 2026-11-20
estado: pendiente
oculto: si
@@

@milestone ms-hid
title: Hidden gate-in
shipment: shp-hid
event: gate_in
date: 2026-11-21
location: Port A
oculto: si
@@
`)
	mustScan(w)

	res, _, err := w.Consulta(Filtro{Texto: "HIDDEN_LOGISTICS_TOKEN", Tipo: []string{"shipment"}, Max: 20, ConTexto: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 0 {
		t.Fatalf("logistics query leaked hidden shipment: %+v", res)
	}
	res, _, err = w.Consulta(Filtro{Texto: "HIDDEN_LOGISTICS_TOKEN", IncludeHidden: true, ConTexto: true})
	if err != nil || len(res) != 1 || res[0].ID != "shp-hid" {
		t.Fatalf("logistics query --include-hidden: %v %+v", err, res)
	}

	if rs, _ := w.Get("shp-hid"); len(rs) != 0 {
		t.Fatalf("logistics get without flag: %+v", rs)
	}
	if rs, _ := w.GetOpts("shp-hid", ReadOpts{IncludeHidden: true}); len(rs) != 1 {
		t.Fatalf("logistics get with flag: %+v", rs)
	}

	// Visible logistics block still loads; its timeline must not pull the hidden sibling by token.
	if rs, _ := w.Get("shp-001"); len(rs) != 1 {
		t.Fatalf("visible logistics shipment missing")
	}
	tl, ok, err := w.Timeline("shp-hid", false)
	if err != nil || ok {
		t.Fatalf("timeline of hidden shipment without flag must look missing: ok=%v err=%v %+v", ok, err, tl)
	}
	tl, ok, err = w.TimelineOpts("shp-hid", false, ReadOpts{IncludeHidden: true})
	if err != nil || !ok || tl.Subject.ID != "shp-hid" {
		t.Fatalf("timeline --include-hidden: ok=%v err=%v %+v", ok, err, tl)
	}
}

func TestOcultoMigracion(t *testing.T) {
	w := conOculto(t)
	raiz := w.Raiz
	w.Cerrar()
	dbpath := filepath.Join(raiz, Dir, "index.db")
	db, err := abrirDB(dbpath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("ALTER TABLE bloque DROP COLUMN oculto"); err != nil {
		db.Close()
		t.Skip("sqlite cannot DROP COLUMN oculto:", err)
	}
	// Confirm the column is gone and the hidden row still has its props.
	if tieneColumna(db, "bloque", "oculto") {
		db.Close()
		t.Fatal("DROP COLUMN did not remove oculto")
	}
	db.Close()

	w2, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Cerrar()
	if rs, _ := w2.Get("t-hid"); len(rs) != 0 {
		t.Fatalf("after migration get leaked hidden: %+v", rs)
	}
	if rs, _ := w2.GetOpts("t-hid", ReadOpts{IncludeHidden: true}); len(rs) != 1 {
		t.Fatalf("after migration include-hidden failed: %+v", rs)
	}
}

func TestEsOcultoFormas(t *testing.T) {
	raiz := t.TempDir()
	// Forms the codebase already treats as truthy (esSi), plus a falsey one.
	escribir(t, raiz, "forms.lnd", "# F\n\n"+
		"@note a\noculto: SI\n@@\n\n"+
		"@note b\nhidden: Yes\n@@\n\n"+
		"@note c\nhidden: True\n@@\n\n"+
		"@note d\noculto: no\n@@\n\n"+
		"@note e\noculto: false\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	mustScan(w)
	for _, id := range []string{"a", "b", "c"} {
		if rs, _ := w.Get(id); len(rs) != 0 {
			t.Fatalf("%s should be hidden, got %+v", id, rs)
		}
	}
	for _, id := range []string{"d", "e"} {
		if rs, _ := w.Get(id); len(rs) != 1 {
			t.Fatalf("%s should be visible, got %+v", id, rs)
		}
	}
}
