package esquema

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"paquidermus/internal/lnd"
)

func logistics(t *testing.T) string {
	p, ok := PackIncluidoPor("logistics")
	if !ok {
		t.Fatal("no logistics pack")
	}
	return p.Source
}

func aplicar(t *testing.T, packs map[string]string, lote string) *Plan {
	t.Helper()
	return Aplicar(packs, []string{Defecto}, LeerCambios(lote), "2026-11-18")
}

func cargaPack(t *testing.T, id, src string) {
	t.Helper()
	if r := lnd.CargarPacks([]lnd.Pack{{Name: id, Source: src}}, true); len(r.Errores) > 0 {
		t.Fatalf("pack %s does not load after apply: %+v", id, r.Errores)
	}
}

func TestAplicarRenameAliasRetireRelation(t *testing.T) {
	src := logistics(t)
	lote := chg("r1", "op: rename\npack: logistics\ntarget: shipment\nnew: consignment\nstatus: approved\n") +
		chg("r2", "op: add-alias\npack: logistics\ntarget: consignment\nnew: envio\nstatus: approved\n") + // chain: applies after r1
		chg("r3", "op: rename\nkind: field\npack: logistics\ntarget: carrier\nnew: shipping_line\nstatus: approved\n") +
		chg("r4", "op: retire\npack: logistics\ntarget: customs\nreplaced_by: consignment\nstatus: approved\n") +
		chg("r5", "op: change-relation\nkind: field\npack: logistics\ntarget: evidence\nnew: proof\nmode: lista\nstatus: approved\n") +
		chg("r6", "op: retire\npack: logistics\ntarget: container\nstatus: proposed\n") +
		chg("r7", "op: retire\npack: logistics\ntarget: incoterm\nstatus: rejected\n")
	p := aplicar(t, map[string]string{"logistics": src}, lote)
	if p.Errores() {
		t.Fatalf("errors: %+v", p.Diags)
	}
	var res []string
	for _, r := range p.Results {
		res = append(res, r.Result)
	}
	if strings.Join(res, ",") != "applied,applied,applied,applied,applied,pending,ignored" {
		t.Fatalf("results: %v", res)
	}
	out := p.Packs["logistics"]
	cargaPack(t, "logistics", out)
	e := Cargar(Defecto, out)
	if e.TipoCanon("shipment") != "consignment" || e.TipoCanon("envio") != "consignment" || e.TipoCanon("customs") != "consignment" {
		t.Fatalf("redirects: %s %s %s", e.TipoCanon("shipment"), e.TipoCanon("envio"), e.TipoCanon("customs"))
	}
	if e.CampoCanon("carrier") != "shipping_line" || e.CampoCanon("naviera") != "shipping_line" || e.Campos["evidence"].Rel != "proof" {
		t.Fatalf("fields: %s %s %+v", e.CampoCanon("carrier"), e.CampoCanon("naviera"), e.Campos["evidence"])
	}
	if !slices.Contains(e.Tipos["consignment"].Campos, "shipping_line") || !e.Conocido("container") || !e.Conocido("incoterm") {
		t.Fatalf("fields list / pending: %+v", e.Tipos["consignment"].Campos)
	}
	if ds := e.Avisos("shipment", []lnd.Prop{{K: "carrier"}}); len(ds) != 2 {
		t.Fatalf("old names must warn LND-CHG-101: %+v", ds)
	}
	p3 := aplicar(t, map[string]string{"logistics": src}, chg("q", "op: retire\npack: logistics\ntarget: container\nstatus: approved\n")+
		chg("q2", "op: retire\nkind: field\npack: logistics\ntarget: seal\nstatus: approved\n"))
	e3 := Cargar(Defecto, p3.Packs["logistics"])
	if ds := e3.Avisos("container", []lnd.Prop{{K: "seal"}}); len(ds) != 2 || ds[0].Code != DiagRetirado || ds[1].Code != DiagRetirado || e3.RetiradoEn["container"] != "2026-11-18" {
		t.Fatalf("retire without replacement must warn LND-CHG-102: %+v", ds)
	}
	if len(p.Migrations) != 3 {
		t.Fatalf("migrations: %+v", p.Migrations)
	}
	// idempotent: applying the same file to the result changes nothing
	p2 := aplicar(t, map[string]string{"logistics": out}, lote)
	if p2.Errores() || len(p2.Changed) != 0 || p2.Results[0].Result != ResAlreadyApplied {
		t.Fatalf("second apply: %+v %+v", p2.Changed, p2.Results)
	}
}

func TestAplicarColisiones(t *testing.T) {
	src := logistics(t)
	for _, nuevo := range []string{"container", "contenedor", "cita", "task", "tarea", "milestone", "线框图", "shipment"} {
		p := aplicar(t, map[string]string{"logistics": src}, chg("x", "op: rename\npack: logistics\ntarget: shipment\nnew: "+nuevo+"\nstatus: approved\n"))
		if !slices.Contains(codigos(p.Diags), ChgColision) || len(p.Changed) != 0 {
			t.Errorf("rename to %s: %v", nuevo, codigos(p.Diags))
		}
	}
	p := aplicar(t, map[string]string{"logistics": src}, chg("y", "op: add-alias\nkind: field\npack: logistics\ntarget: seal\nnew: ruta\nstatus: approved\n"))
	if !slices.Contains(codigos(p.Diags), ChgColision) {
		t.Errorf("field alias collision: %v", codigos(p.Diags))
	}
	// atomic: a good change before a bad one is not applied either
	p = aplicar(t, map[string]string{"logistics": src}, chg("ok", "op: add-alias\npack: logistics\ntarget: shipment\nnew: envio\nstatus: approved\n")+
		chg("bad", "op: rename\npack: logistics\ntarget: nothing\nnew: other\nstatus: approved\n"))
	if !slices.Contains(codigos(p.Diags), ChgNoEncontrado) || len(p.Changed) != 0 || len(p.Packs) != 0 {
		t.Fatalf("atomic: %+v", p)
	}
	// a deprecated name is not a target
	once := aplicar(t, map[string]string{"logistics": src}, chg("r", "op: rename\npack: logistics\ntarget: shipment\nnew: consignment\nstatus: approved\n")).Packs["logistics"]
	p = aplicar(t, map[string]string{"logistics": once}, chg("r2", "op: retire\npack: logistics\ntarget: shipment\nstatus: approved\n"))
	if !slices.Contains(codigos(p.Diags), ChgNoEncontrado) || !strings.Contains(p.Diags[0].Message, "deprecated name") {
		t.Fatalf("deprecated target: %+v", p.Diags)
	}
}

const packOtro = "@pack other\nid: other\nversion: 0.1.0\nprecedence: 40\nhash: x\n@@\n\n@type parcel\nname: parcel\nfamily: other\n@@\n"

func TestAplicarMove(t *testing.T) {
	src := logistics(t)
	otro := rehash(packOtro)
	packs := map[string]string{"logistics": src, "other": otro}
	p := aplicar(t, packs, chg("m1", "op: move\npack: logistics\ntarget: customs\nnew: other\nfamily: trade\nstatus: approved\n"))
	if p.Errores() || len(p.Changed) != 2 {
		t.Fatalf("move: %+v", p.Diags)
	}
	cargaPack(t, "logistics", p.Packs["logistics"])
	cargaPack(t, "other", p.Packs["other"])
	if bloqueTipo(p.Packs["logistics"], "customs") != nil || bloqueTipo(p.Packs["other"], "customs") == nil {
		t.Fatal("type not moved")
	}
	if e := Cargar(Defecto, p.Packs["logistics"], p.Packs["other"]); e.Familia("customs") != "trade" {
		t.Fatalf("family: %s", e.Familia("customs"))
	}
	for lote, code := range map[string]string{
		chg("m2", "op: move\npack: logistics\ntarget: customs\nnew: nowhere\nstatus: approved\n"):   ChgNoEncontrado,
		chg("m3", "op: move\npack: logistics\ntarget: customs\nnew: logistics\nstatus: approved\n"): ChgCiclo,
		chg("m4", "op: move\npack: logistics\ntarget: customs\nnew: other\nstatus: approved\n") +
			chg("m5", "op: move\npack: other\ntarget: customs\nnew: logistics\nstatus: approved\n"): ChgCiclo,
	} {
		if p := aplicar(t, packs, lote); !slices.Contains(codigos(p.Diags), code) {
			t.Errorf("%s: want %s, got %v", lote, code, codigos(p.Diags))
		}
	}
	dup := map[string]string{"logistics": src, "other": anexar(otro, "@type customs\nname: customs\n@@\n")}
	if p := aplicar(t, dup, chg("m6", "op: move\npack: logistics\ntarget: customs\nnew: other\nstatus: approved\n")); !slices.Contains(codigos(p.Diags), ChgColision) {
		t.Errorf("duplicate owner: %v", codigos(p.Diags))
	}
}

// diff and apply agree: the diff of a pack and its applied version proposes the same changes.
func TestDiffCuadraConApply(t *testing.T) {
	src := logistics(t)
	lote := chg("r1", "op: rename\npack: logistics\ntarget: shipment\nnew: consignment\nstatus: approved\n") +
		chg("r2", "op: add-alias\npack: logistics\ntarget: container\nnew: caja\nstatus: approved\n") +
		chg("r3", "op: retire\npack: logistics\ntarget: customs\nreplaced_by: consignment\nstatus: approved\n") +
		chg("r4", "op: change-relation\nkind: field\npack: logistics\ntarget: evidence\nnew: proof\nstatus: approved\n") +
		chg("r5", "op: move\npack: logistics\ntarget: incoterm\nfamily: trade\nstatus: approved\n") +
		chg("r6", "op: rename\nkind: field\npack: logistics\ntarget: seal\nnew: seal_number\nstatus: approved\n")
	p := aplicar(t, map[string]string{"logistics": src}, lote)
	if p.Errores() {
		t.Fatal(p.Diags)
	}
	d, err := Diff(src, p.Packs["logistics"])
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range d.Changes {
		got = append(got, c.Op+" "+c.Kind+" "+c.Target+" "+c.New+c.ReplacedBy+c.Family)
		if c.Status != StatusProposed || c.Pack != "logistics" || c.ID != IDContenido(c) {
			t.Errorf("change %+v", c)
		}
	}
	want := []string{"rename type shipment consignment", "retire type customs consignment", "add-alias type container caja", "move type incoterm trade",
		"rename field seal seal_number", "change-relation field evidence proof"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("diff:\n got %v\nwant %v\nnotes %v", got, want, d.Notes)
	}
	// the .lnd output parses back to the same changes, and approving them reproduces the pack
	txt := FormatoCambios("Schema changes", "", "x", d.Changes)
	l := LeerCambios(strings.ReplaceAll(txt, "status: proposed", "status: approved"))
	if len(l.Cambios) != len(d.Changes) || l.Errores() {
		t.Fatalf("roundtrip: %+v", l.Diags)
	}
	p2 := Aplicar(map[string]string{"logistics": src}, []string{Defecto}, l, "2026-11-18")
	if p2.Errores() {
		t.Fatal(p2.Diags)
	}
	if again, _ := Diff(p.Packs["logistics"], p2.Packs["logistics"]); len(again.Changes) != 0 {
		t.Fatalf("applied diff differs from the original apply: %+v", again.Changes)
	}
}

// docs/examples/schema_change_min.lnd stays a valid, applicable change file.
func TestEjemploMinimo(t *testing.T) {
	b, err := os.ReadFile("../docs/examples/schema_change_min.lnd")
	if err != nil {
		t.Fatal(err)
	}
	l := LeerCambios(string(b))
	if l.Errores() || len(l.Cambios) != 1 {
		t.Fatalf("example: %+v", l)
	}
	if p := Aplicar(map[string]string{"logistics": logistics(t)}, []string{Defecto}, l, "2026-11-18"); p.Errores() || len(p.Changed) != 1 {
		t.Fatalf("example apply: %+v", p.Diags)
	}
}

func codigosAviso(ds []Diag) string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Code+":"+d.Field)
	}
	return strings.Join(out, ",")
}

// QA b01: retire keeps every name of the retired type or field resolving: with replaced_by they
// redirect (LND-CHG-101), without it they warn LND-CHG-102; never generic in silence, never
// LND-ESQ-020 on a retired key.
func TestRetireConservaNombres(t *testing.T) {
	src := logistics(t)
	lote := chg("t1", "op: retire\npack: logistics\ntarget: customs\nreplaced_by: milestone\nstatus: approved\n") +
		chg("t2", "op: retire\nkind: field\npack: logistics\ntarget: seal\nreplaced_by: number\nstatus: approved\n") +
		chg("t3", "op: rename\npack: logistics\ntarget: incoterm\nnew: trade_term\nstatus: approved\n") +
		chg("t4", "op: retire\npack: logistics\ntarget: trade_term\nstatus: approved\n") +
		chg("t5", "op: retire\nkind: field\npack: logistics\ntarget: broker\nstatus: approved\n")
	p := aplicar(t, map[string]string{"logistics": src}, lote)
	if p.Errores() {
		t.Fatal(p.Diags)
	}
	out := p.Packs["logistics"]
	cargaPack(t, "logistics", out)
	e := Cargar(Defecto, out)
	if e.TipoCanon("aduana") != "milestone" || e.CampoCanon("precinto") != "number" || e.CampoCanon("sello") != "number" {
		t.Fatalf("redirects: %s %s %s", e.TipoCanon("aduana"), e.CampoCanon("precinto"), e.CampoCanon("sello"))
	}
	if got := codigosAviso(e.Avisos("aduana", nil)); got != DiagObsoleto+":" {
		t.Fatalf("@aduana: %s", got)
	}
	cont := []lnd.Prop{{K: "precinto", V: "S1"}, {K: "sello", V: "S2"}, {K: "number", V: "1"}}
	if ds := e.Validar("container", cont); len(ds) != 0 {
		t.Fatalf("redirected keys must not give LND-ESQ-020: %+v", ds)
	}
	for _, n := range []string{"incoterm", "trade_term"} {
		if got := codigosAviso(e.Avisos(n, nil)); got != DiagRetirado+":" {
			t.Fatalf("@%s after rename+retire: %q", n, got)
		}
	}
	if got := codigosAviso(e.Avisos("customs", []lnd.Prop{{K: "agente"}, {K: "broker"}})); got != DiagObsoleto+":,"+DiagRetirado+":agente,"+DiagRetirado+":broker" {
		t.Fatalf("retired field aliases: %s", got)
	}
	if ds := e.Validar("milestone", []lnd.Prop{{K: "shipment", V: "s"}, {K: "agente", V: "x"}}); len(ds) != 0 {
		t.Fatalf("retired key must not give LND-ESQ-020: %+v", ds)
	}
	// a retired name is not reusable
	if p := aplicar(t, map[string]string{"logistics": out}, chg("t6", "op: add-alias\npack: logistics\ntarget: container\nnew: aduana\nstatus: approved\n")); !slices.Contains(codigos(p.Diags), ChgColision) {
		t.Fatalf("alias to a redirected name: %v", codigos(p.Diags))
	}
}

// QA b02: the scope of a shared type (milestone) follows the owned type's identity: after a
// rename of shipment, a milestone with shipment: is still validated against the pack.
func TestAmbitoTrasRename(t *testing.T) {
	src := logistics(t)
	ms := []lnd.Prop{{K: "shipment", V: "s-1"}, {K: "owner", V: "x"}}
	if ds := Cargar(Defecto, src).Validar("milestone", ms); len(ds) != 1 {
		t.Fatalf("before: %+v", ds)
	}
	for _, lote := range []string{
		chg("r1", "op: rename\npack: logistics\ntarget: shipment\nnew: consignment\nstatus: approved\n"),
		chg("r1", "op: rename\npack: logistics\ntarget: shipment\nnew: consignment\nstatus: approved\n") +
			chg("r2", "op: rename\nkind: field\npack: logistics\ntarget: shipment\nnew: consignment_ref\nstatus: approved\n"),
	} {
		p := aplicar(t, map[string]string{"logistics": src}, lote)
		if p.Errores() {
			t.Fatal(p.Diags)
		}
		if ds := Cargar(Defecto, p.Packs["logistics"]).Validar("milestone", ms); len(ds) != 1 || ds[0].Field != "owner" {
			t.Fatalf("after rename: %+v", ds)
		}
	}
}

// QA b04: «fields::» multiline lists load, and a field rename or retire rewrites them.
func TestCamposMultilinea(t *testing.T) {
	src := rehash("@pack trade\nid: trade\nversion: 1\nhash: x\n@@\n\n@type invoice\nname: invoice\nfields::\namount\ncurrency, vat\n::\n@@\n\n@field amount\nname: amount\n@@\n")
	if ds := Cargar(Defecto, src).Validar("invoice", []lnd.Prop{{K: "amount"}, {K: "vat"}, {K: "currency"}}); len(ds) != 0 {
		t.Fatalf("multiline fields not read: %+v", ds)
	}
	p := aplicar(t, map[string]string{"trade": src}, chg("x1", "op: rename\nkind: field\npack: trade\ntarget: amount\nnew: total\nstatus: approved\n")+
		chg("x2", "op: retire\nkind: field\npack: trade\ntarget: vat\nstatus: approved\n"))
	if p.Errores() {
		t.Fatal(p.Diags)
	}
	out := p.Packs["trade"]
	cargaPack(t, "trade", out)
	if !strings.Contains(out, "fields::\ntotal\ncurrency\n::") {
		t.Fatalf("multiline list not rewritten:\n%s", out)
	}
	if ds := Cargar(Defecto, out).Validar("invoice", []lnd.Prop{{K: "total"}, {K: "amount"}}); len(ds) != 0 {
		t.Fatalf("after rename: %+v", ds)
	}
}

// QA b05, b16, b12: applied ids carry a content hash and the reason; a reused id with other
// content is LND-CHG-006; an applied change that is no longer approved is LND-CHG-013.
func TestAplicadosHuellaYRevertir(t *testing.T) {
	src := logistics(t)
	r1 := chg("r1", "op: rename\npack: logistics\ntarget: container\nnew: box\nreason: the yard calls it box\nstatus: approved\n")
	out := aplicar(t, map[string]string{"logistics": src}, r1).Packs["logistics"]
	c := LeerCambios(r1).Cambios[0]
	if !strings.Contains(out, "applied: r1 "+HuellaCambio(c)+" · the yard calls it box\n") {
		t.Fatalf("applied line:\n%s", out)
	}
	p := aplicar(t, map[string]string{"logistics": out}, chg("r1", "op: add-alias\npack: logistics\ntarget: box\nnew: crate\nstatus: approved\n"))
	if !slices.Contains(codigos(p.Diags), ChgIDDuplicado) || len(p.Changed) != 0 {
		t.Fatalf("reused id: %+v", p.Diags)
	}
	for _, st := range []string{"rejected", "proposed"} {
		p = aplicar(t, map[string]string{"logistics": out}, strings.Replace(r1, "approved", st, 1))
		if !slices.Contains(codigos(p.Diags), ChgRevertir) || p.Results[0].Result != ResError {
			t.Fatalf("%s after applied: %+v %+v", st, p.Diags, p.Results)
		}
	}
	// a line without hash (written by 4946181) still counts as applied
	legacy := strings.Replace(out, "applied: r1 "+HuellaCambio(c)+" · the yard calls it box", "applied: r1", 1)
	if p = aplicar(t, map[string]string{"logistics": legacy}, r1); p.Errores() || p.Results[0].Result != ResAlreadyApplied {
		t.Fatalf("legacy applied: %+v", p.Results)
	}
}

// QA b06 (decision q-mismo-target) and b13.
func TestConflictosMismoTarget(t *testing.T) {
	src := chg("a1", "op: add-alias\npack: p\ntarget: customs\nnew: despacho\nstatus: approved\n") +
		chg("t2", "op: retire\npack: p\ntarget: customs\nstatus: approved\n")
	if got := codigos(LeerCambios(src).Diags); !slices.Contains(got, ChgConflicto) {
		t.Fatalf("add-alias + retire: %v", got)
	}
	src = chg("a1", "op: add-alias\npack: p\ntarget: container\nnew: caja\nstatus: approved\n") +
		chg("a2", "op: add-alias\npack: p\ntarget: container\nnew: cajon\nstatus: approved\n")
	if l := LeerCambios(src); l.Errores() {
		t.Fatalf("two add-alias: %+v", l.Diags)
	}
	src = chg("c1", "op: change-relation\nkind: field\npack: p\ntarget: f\nnew: a\nstatus: approved\n") +
		chg("c2", "op: change-relation\nkind: field\npack: p\ntarget: f\nnew: b\nstatus: approved\n")
	if got := codigos(LeerCambios(src).Diags); !slices.Contains(got, ChgConflicto) {
		t.Fatalf("two change-relation: %v", got)
	}
	l := LeerCambios(chg("e1", "operacion: renombrar\npack: p\nobjetivo: a\nnuevo: b\nestado: aprobado\n") + chg("e2", "operacion: añadir-alias\npack: p\nobjetivo: c\nnuevo: d\n"))
	if l.Errores() || l.Cambios[0].Op != OpRename || l.Cambios[1].Op != OpAddAlias {
		t.Fatalf("es op values: %+v", l)
	}
}

// QA b07 (decision q-move-familia): move takes the type's own @field blocks and a family that
// named the source pack; shared fields stay, and a later field retire reaches the moved type.
func TestMoveLlevaCamposYFamilia(t *testing.T) {
	lg := "@pack lg\nid: lg\nversion: 0.1.0\n@@\n\n@type crate\nname: crate\nfamily: lg\nfields: number, size, seal\n@@\n\n@type pallet\nname: pallet\nfields: seal\n@@\n\n" +
		"@field number\nname: number\n@@\n\n@field size\nname: size\nalias: tamano\n@@\n\n@field seal\nname: seal\n@@\n"
	tr := "@pack tr\nid: tr\nversion: 0.1.0\n@@\n\n@type invoice\nname: invoice\nfields: amount\n@@\n"
	p := aplicar(t, map[string]string{"lg": lg, "tr": tr}, chg("m1", "op: move\npack: lg\ntarget: crate\nnew: tr\nstatus: approved\n"))
	if p.Errores() {
		t.Fatalf("%+v", p.Diags)
	}
	lg2, tr2 := p.Packs["lg"], p.Packs["tr"]
	for _, w := range []string{"family: tr\n", "@field number\n", "@field size\n", "alias: tamano\n"} {
		if !strings.Contains(tr2, w) {
			t.Fatalf("trade lacks %q:\n%s", w, tr2)
		}
	}
	if strings.Contains(lg2, "@field number") || !strings.Contains(lg2, "@field seal") || strings.Contains(tr2, "@field seal") {
		t.Fatalf("fields left:\n%s\n---\n%s", lg2, tr2)
	}
	if !slices.Contains(codigos(p.Diags), ChgFamilia) {
		t.Fatalf("shared field warning: %+v", p.Diags)
	}
	// explicit family wins; a family naming something else is kept
	q := aplicar(t, map[string]string{"lg": lg, "tr": tr}, chg("m2", "op: move\npack: lg\ntarget: crate\nnew: tr\nfamily: cargo\nstatus: approved\n"))
	if !strings.Contains(q.Packs["tr"], "family: cargo\n") {
		t.Fatalf("explicit family:\n%s", q.Packs["tr"])
	}
	// retire of the shared field in lg also drops it from the moved type's list in tr
	r := aplicar(t, map[string]string{"lg": lg2, "tr": tr2}, chg("y1", "op: retire\nkind: field\npack: lg\ntarget: seal\nstatus: approved\n"))
	if r.Errores() || !slices.Equal(r.Changed, []string{"lg", "tr"}) || !strings.Contains(r.Packs["tr"], "fields: number, size\n") {
		t.Fatalf("propagation: %+v %v\n%s", r.Diags, r.Changed, r.Packs["tr"])
	}
}

// QA b09, b10: diff refuses inputs that are not two versions of one pack; a type that another
// given pack now defines is a move; a retire copies its tombstone's reason.
func TestDiffEntradasYMove(t *testing.T) {
	old := "@pack lg\nid: lg\n@@\n\n@type crate\nname: crate\nfamily: lg\nfields: size\n@@\n\n@type tariff\nname: tariff\n@@\n\n@field size\nname: size\n@@\n"
	for _, nuevo := range []string{"# data\n\n@crate c1\nsize: 2\n@@\n", "@pack tr\nid: tr\n@@\n", "@pack lg\nid: lg\n@@\n\n@pack lg2\nid: lg2\n@@\n"} {
		var e *ErrorDiff
		if _, err := Diff(old, nuevo); !errors.As(err, &e) || e.Code != ChgNoPack {
			t.Fatalf("%q: %v", nuevo, err)
		}
	}
	nuevo := "@pack lg\nid: lg\n@@\n\n@retire tariff\nname: tariff\nreason: duties live in the invoice\n@@\n"
	tr := "@pack tr\nid: tr\n@@\n\n@type crate\nname: crate\nfamily: tr\nfields: size\n@@\n\n@field size\nname: size\nalias: talla\n@@\n"
	d, err := Diff(old, nuevo, tr, nuevo)
	if err != nil {
		t.Fatal(err)
	}
	var ops []string
	for _, c := range d.Changes {
		ops = append(ops, c.Op+" "+c.Target+" "+c.New+c.Reason)
	}
	// QA b20: the alias added to the field that moved with crate is proposed in its new pack
	if !slices.Equal(ops, []string{"move crate tr", "retire tariff duties live in the invoice", "add-alias size talla"}) || d.Changes[2].Pack != "tr" || d.Changes[0].Family != "" {
		t.Fatalf("changes %q notes %q", ops, d.Notes)
	}
	if d, _ = Diff(old, nuevo); !strings.Contains(d.Changes[0].Reason, "no other pack given") {
		t.Fatalf("absent without others: %+v", d.Changes[0])
	}
}

// QA b17: the reverse of an applied rename (the old name is now a deprecated name of the same
// type) applies, alone or in one batch with the original; q-revertir is unchanged.
func TestRenameInverso(t *testing.T) {
	src := logistics(t)
	r1 := chg("r1", "op: rename\npack: logistics\ntarget: container\nnew: box\nstatus: approved\n")
	r2 := chg("r2", "op: rename\npack: logistics\ntarget: box\nnew: container\nstatus: approved\n")
	tras := aplicar(t, map[string]string{"logistics": src}, r1).Packs["logistics"]
	for _, c := range []struct {
		pack, lote string
	}{{tras, r1 + r2}, {src, r1 + r2}} {
		p := aplicar(t, map[string]string{"logistics": c.pack}, c.lote)
		if p.Errores() {
			t.Fatalf("reverse rename: %+v", p.Diags)
		}
		out := p.Packs["logistics"]
		b := bloqueTipo(out, "container")
		if b == nil || b.Get("name") != "container" || !slices.Contains(vals(b, "alias"), "box") || slices.Contains(vals(b, "alias"), "container") || slices.Contains(todos(b, "deprecated"), "container") {
			t.Fatalf("after reverse:\n%s", out)
		}
		e := Cargar(Defecto, out)
		if e.TipoCanon("box") != "container" || e.Obsoletos["box"] != "container" || e.Obsoletos["container"] != "" {
			t.Fatalf("names: box→%s", e.TipoCanon("box"))
		}
	}
	// a rename onto a name of another type, or a no-op rename, still collide
	for _, n := range []string{"shipment", "container"} {
		p := aplicar(t, map[string]string{"logistics": src}, chg("r3", "op: rename\npack: logistics\ntarget: container\nnew: "+n+"\nstatus: approved\n"))
		if !slices.Contains(codigos(p.Diags), ChgColision) {
			t.Fatalf("rename container → %s: %+v", n, p.Diags)
		}
	}
	// the same for a field
	f1 := chg("f1", "op: rename\nkind: field\npack: logistics\ntarget: seal\nnew: seal_no\nstatus: approved\n")
	f2 := chg("f2", "op: rename\nkind: field\npack: logistics\ntarget: seal_no\nnew: seal\nstatus: approved\n")
	if p := aplicar(t, map[string]string{"logistics": src}, f1+f2); p.Errores() || bloqueCampo(p.Packs["logistics"], "seal") == nil {
		t.Fatalf("field reverse: %+v", p.Diags)
	}
}

// QA b18, b22: a type retired with replaced_by keeps its fields in the tombstone; blocks written
// with its names validate against them too (with LND-CHG-101), blocks written with the
// replacement's name do not gain them.
func TestRetireReemplazoConservaCampos(t *testing.T) {
	src := logistics(t)
	p := aplicar(t, map[string]string{"logistics": src}, chg("x2", "op: retire\npack: logistics\ntarget: container\nreplaced_by: shipment\nstatus: approved\n"))
	out := p.Packs["logistics"]
	if p.Errores() || !strings.Contains(out, "fields: number, size, seal, shipment\n") {
		t.Fatalf("tombstone fields: %+v\n%s", p.Diags, out)
	}
	e := Cargar(Defecto, out)
	props := []lnd.Prop{{K: "number", V: "MSCU1"}, {K: "shipment", V: "emb-1"}}
	if ds := e.ValidarDesde("contenedor", "shipment", props); len(ds) != 0 {
		t.Fatalf("redirected block: %+v", ds)
	}
	if ds := e.ValidarDesde("shipment", "shipment", props); len(ds) == 0 {
		t.Fatal("a block written as shipment must not inherit container's fields")
	}
	if e.Reemplazos["container"] != "shipment" {
		t.Fatalf("Reemplazos: %v", e.Reemplazos)
	}
}

// QA b23: a path-less baseline entry becomes PATH#HASH only when its hash is in exactly one
// file; several files or none leave it as it is; entries with path stay; a second run is a no-op.
func TestMigrarLineaBase(t *testing.T) {
	src := "@pack p\nid: p\n@@\n\n@retire incoterm\nname: incoterm\nalias: inco\nbaseline: aaaaaaaaaaaa, bbbbbbbbbbbb, x.lnd#cccccccccccc\nbaseline: dddddddddddd\n@@\n"
	rutas := func(kind string, nombres []string, h string) []string {
		if kind != "type" || !slices.Equal(nombres, []string{"incoterm", "inco"}) {
			t.Fatalf("rutas(%s, %v)", kind, nombres)
		}
		return map[string][]string{"aaaaaaaaaaaa": {"a.lnd"}, "bbbbbbbbbbbb": {"b1.lnd", "b2.lnd"}}[h]
	}
	out, ms := migrarLineaBase(src, "p", rutas)
	if !strings.Contains(out, "baseline: a.lnd#aaaaaaaaaaaa, bbbbbbbbbbbb, x.lnd#cccccccccccc\nbaseline: dddddddddddd\n@@") {
		t.Fatalf("migrated:\n%s", out)
	}
	if len(ms) != 3 || !ms[0].Migrated || ms[1].Migrated || len(ms[1].Files) != 2 || ms[2].Migrated || len(ms[2].Files) != 0 {
		t.Fatalf("report: %+v", ms)
	}
	if again, _ := migrarLineaBase(out, "p", rutas); again != out {
		t.Fatalf("not idempotent:\n%s", again)
	}
	e := Cargar(Defecto, src)
	if l := e.BaseLegado(); len(l) != 3 || l[0].Hash != "aaaaaaaaaaaa" || l[0].Name != "incoterm" {
		t.Fatalf("BaseLegado: %+v", l)
	}
}
