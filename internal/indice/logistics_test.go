package indice

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paquidermus/internal/lnd"
)

// copiarLogistics copia testdata/logistics (datos sintéticos) a un workspace nuevo.
func copiarLogistics(t *testing.T) string {
	t.Helper()
	raiz := t.TempDir()
	ents, err := os.ReadDir("testdata/logistics")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join("testdata/logistics", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		escribir(t, raiz, e.Name(), string(b))
	}
	return raiz
}

func conLogistics(t *testing.T) (string, *Workspace) {
	t.Helper()
	raiz := copiarLogistics(t)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	w.Cerrar()
	if _, cambio, err := InstalarPack(raiz, "logistica"); err != nil || !cambio {
		t.Fatalf("install: %v %v", cambio, err)
	}
	if ls, _, err := EscribirLock(raiz); err != nil || len(ls) != 1 || !strings.HasPrefix(ls[0], "logistics@0.1.0  sha256:") {
		t.Fatalf("lock: %v %v", ls, err)
	}
	w, err = Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	mustScan(w)
	return raiz, w
}

func TestLogisticsPack(t *testing.T) {
	raiz, w := conLogistics(t)
	p := packDe(w, "logistics")
	if p == nil || !p.Carga || !p.Validable || p.Lock != LockOK || len(p.Tipos) != 5 {
		t.Fatalf("pack: %+v", w.Packs)
	}
	src, _ := os.ReadFile(filepath.Join(raiz, Dir, PacksDir, "logistics.lnd"))
	lock, _ := os.ReadFile(filepath.Join(raiz, Dir, PacksDir, LockPack))
	if !strings.Contains(string(lock), "logistics@0.1.0  sha256:"+lnd.HashPack(string(src))) {
		t.Fatalf("lock: %s", lock)
	}
	// Spanish aliases resolve to the English canonical type, in the pack's family
	for id, want := range map[string]string{"shp-001": "shipment", "shp-003": "shipment", "cnt-004": "container", "adu-003": "customs", "hit-001": "milestone", "inc-001": "incoterm"} {
		if tp, fam := tipoFamilia(t, w, id); tp != want || (want != "milestone" && fam != "logistics") {
			t.Errorf("%s: %s %s, want %s", id, tp, fam, want)
		}
	}
	// es keys and values: «embarque:» is the shipment relation, «transporte: maritimo» the facet sea
	var dest string
	w.DB.QueryRow("SELECT r.destino FROM rel r JOIN bloque b ON b.n=r.n WHERE b.id='cnt-004' AND r.tipo='shipment'").Scan(&dest)
	var tr string
	w.DB.QueryRow("SELECT f.valor FROM faceta f JOIN bloque b ON b.n=f.n WHERE b.id='shp-003' AND f.clave='transport'").Scan(&tr)
	if dest != "shp-003" || tr != "sea" {
		t.Fatalf("alias keys: rel %q facet %q", dest, tr)
	}
	s := w.Stats()
	for _, c := range s.Desconocidos {
		if slices.Contains(p.Tipos, c.Nombre) || c.Nombre == "embarque" || c.Nombre == "contenedor" || c.Nombre == "aduana" {
			t.Errorf("pack type outside the schema: %+v", c)
		}
	}
	if ds, _ := w.SchemaDiags(); len(ds) != 0 || s.SchemaDiags != 0 {
		t.Fatalf("clean fixtures have diagnostics: %+v", ds)
	}

	// invalid incoterm and an undeclared field: diagnostics, still indexed
	escribir(t, raiz, "bad.lnd", "# Bad\n\n@shipment shp-009\ntitle: Bad\nincoterm: XYZ Port A\ncolour: red\n@@\n\n@incoterm inc-009\ncodigo: ABC\n@@\n")
	ws := w.Refresh()
	ds, _ := w.SchemaDiags()
	var got []string
	for _, d := range ds {
		got = append(got, d.ID+" "+d.Code+" "+d.Field)
	}
	if want := []string{"shp-009 LND-ESQ-020 colour", "shp-009 LND-ESQ-021 incoterm", "inc-009 LND-ESQ-021 codigo"}; !slices.Equal(got, want) {
		t.Fatalf("diags %v, want %v", got, want)
	}
	n := 0
	for _, x := range ws {
		if strings.HasPrefix(x.Code, "LND-ESQ-02") {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("refresh warnings: %+v", ws)
	}
	if r, _ := w.Get("shp-009"); len(r) != 1 {
		t.Fatal("invalid block must still be indexed")
	}
}

func TestLogisticsPackTamper(t *testing.T) {
	raiz, w := conLogistics(t)
	escribir(t, raiz, "bad.lnd", "# Bad\n\n@shipment shp-009\ntitle: Bad\nincoterm: XYZ\n@@\n")
	w.Refresh()
	if ds, _ := w.SchemaDiags(); len(ds) != 1 {
		t.Fatalf("before tamper: %+v", ds)
	}
	w.Cerrar()
	ruta := filepath.Join(raiz, Dir, PacksDir, "logistics.lnd")
	b, _ := os.ReadFile(ruta)
	// 1. edited, own «hash:» recomputed (a careful tamper): pack.lock catches it
	alt := strings.Replace(string(b), "value: FOB\n", "value: FOB\nvalue: XYZ\n", 1)
	alt = reHashLinea(alt)
	os.WriteFile(ruta, []byte(alt), 0o644)
	w2, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	p := packDe(w2, "logistics")
	if p == nil || !p.Carga || p.Validable || p.Lock != LockDistinto || !slices.Contains(p.Codigos, "LND-PACK-002") {
		t.Fatalf("lock mismatch: %+v", p)
	}
	mustScan(w2)
	if tp, _ := tipoFamilia(t, w2, "shp-009"); tp != "shipment" || w2.Esq.Validable("shipment") {
		t.Fatalf("indexed, not validated: %s", tp)
	}
	if ds, _ := w2.SchemaDiags(); len(ds) != 0 {
		t.Fatalf("an unverified pack must not validate: %+v", ds)
	}
	w2.Cerrar()
	// 2. edited without fixing its «hash:»: does not load at all
	os.WriteFile(ruta, []byte(strings.Replace(string(b), "value: FOB\n", "value: FOB\nvalue: XYZ\n", 1)), 0o644)
	w3, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w3.Cerrar()
	if p := packDe(w3, "logistics"); p == nil || p.Carga || !slices.Contains(p.Codigos, "LND-PACK-002") {
		t.Fatalf("own hash mismatch: %+v", p)
	}
}

func reHashLinea(src string) string {
	h := lnd.HashPack(src)
	ls := strings.Split(src, "\n")
	for i, l := range ls {
		if strings.HasPrefix(l, "hash:") {
			ls[i] = "hash: " + h
		}
	}
	return strings.Join(ls, "\n")
}

func TestTimeline(t *testing.T) {
	raiz, w := conLogistics(t)
	linea := func(e TimelineEntry) string {
		return strings.TrimSpace(e.Date + " " + e.Kind + " " + e.Event + " " + e.Text + " @" + e.Location + " " + e.ID)
	}
	tl := func(id string, ch bool) []string {
		t.Helper()
		r, ok, err := w.Timeline(id, ch)
		if err != nil || !ok {
			t.Fatalf("%s: %v %v", id, ok, err)
		}
		var out []string
		for _, e := range r.Entries {
			out = append(out, linea(e))
		}
		return out
	}
	want := []string{
		"2026-10-25 milestone booked Booking confirmed @Warehouse C ms-001",
		"2026-10-30 milestone gate_in Gate in at origin @Port A ms-002",
		"2026-10-31 customs  Export declaration for shp-001 @ cus-001",
		"2026-11-02 field etd  @ shp-001",
		"2026-11-02 milestone loaded Loaded on vessel @Port A ms-003",
		"2026-12-04 field eta  @ shp-001",
		"container  Container 1 of shp-001 @ cnt-001",
		"container  Container 2 of shp-001 @ cnt-002",
		"incoterm  Terms of shp-001 @ inc-001",
	}
	if got := tl("shp-001", false); !slices.Equal(got, want) {
		t.Fatalf("shp-001:\n%s", strings.Join(got, "\n"))
	}
	// «event: DATE — text» lines of a @timeline, sorted with everything else; es keys too
	if got := tl("shp-002", false); len(got) < 4 || got[0] != "2026-10-28 milestone booked Booking confirmed @Warehouse C ms-004" ||
		got[1] != "2026-10-30 event  Gate in at Port A @ tl-002" || got[3] != "2026-11-06 event  Departed Port A @ tl-002" {
		t.Fatalf("shp-002:\n%s", strings.Join(got, "\n"))
	}
	if got := tl("shp-003", false); !slices.Contains(got, "2026-11-03 milestone booked Reserva confirmada @Bodega D hit-001") ||
		!slices.Contains(got, "2026-11-12 event  Transbordo en Puerto C @ cro-003") {
		t.Fatalf("shp-003:\n%s", strings.Join(got, "\n"))
	}
	// an edit shows up as a change event of the shipment's timeline
	b, _ := os.ReadFile(filepath.Join(raiz, "milestones.lnd"))
	escribir(t, raiz, "milestones.lnd", strings.Replace(string(b), "date: 2026-11-02\nlocation: Port A", "date: 2026-11-03\nlocation: Port A", 1))
	w.Refresh()
	got := tl("shp-001", true)
	if !slices.Contains(got, "2026-11-03 milestone loaded Loaded on vessel @Port A ms-003") {
		t.Fatalf("edited milestone:\n%s", strings.Join(got, "\n"))
	}
	n := 0
	for _, l := range got {
		if strings.Contains(l, " change changed ") && strings.HasSuffix(l, "ms-003") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("change event:\n%s", strings.Join(got, "\n"))
	}
	if _, ok, _ := w.Timeline("nope", false); ok {
		t.Fatal("missing block")
	}
}

// Ordinary project milestones elsewhere in the workspace get no pack diagnostics; a milestone
// tied to a shipment is validated against the pack's fields.
func TestLogisticsScopeMilestone(t *testing.T) {
	raiz, w := conLogistics(t)
	escribir(t, raiz, "project.lnd", "# Project\n\n@milestone m-beta\ntitle: Beta release\nowner: team\ndue: 2026-12-01\nstatus: pending\n@@\n")
	w.Refresh()
	if ds, _ := w.SchemaDiags(); len(ds) != 0 {
		t.Fatalf("project milestone outside scope: %+v", ds)
	}
	escribir(t, raiz, "late.lnd", "# Late\n\n@hito hit-009\ntitle: Held at port\nembarque: shp-001\nevent: held\nowner: team\n@@\n")
	w.Refresh()
	ds, _ := w.SchemaDiags()
	if len(ds) != 1 || ds[0].ID != "hit-009" || ds[0].Code != "LND-ESQ-020" || ds[0].Field != "owner" {
		t.Fatalf("milestone in scope: %+v", ds)
	}
}
