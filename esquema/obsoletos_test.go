package esquema

import (
	"testing"

	"paquidermus/internal/lnd"
)

const packBase = "@pack p\nid: p\nversion: 1\n@@\n\n@type a\nname: widget\nfamily: f\nfields: size, colour\n@@\n\n@type b\nname: gadget\nfields: size\n@@\n\n@field colour\nname: colour\n@@\n"

// rename leaves «deprecated: OLD»: the old name resolves to the new one and warns (LND-CHG-101).
func TestDeprecatedTypeAndField(t *testing.T) {
	src := "@pack p\nid: p\n@@\n\n@type a\nname: gizmo\nalias: widget\ndeprecated: widget\nfields: size, color\n@@\n\n@field c\nname: color\nalias: colour\ndeprecated: colour\n@@\n"
	e := Cargar(Defecto, src)
	if e.TipoCanon("widget") != "gizmo" || e.CampoCanon("colour") != "color" {
		t.Fatalf("redirects: %s %s", e.TipoCanon("widget"), e.CampoCanon("colour"))
	}
	ds := e.Avisos("widget", []lnd.Prop{{K: "colour", V: "red"}, {K: "size", V: "1"}})
	if len(ds) != 2 || ds[0].Code != DiagObsoleto || ds[1].Field != "colour" {
		t.Fatalf("avisos: %+v", ds)
	}
	if ds := e.Avisos("gizmo", []lnd.Prop{{K: "color"}}); len(ds) != 0 {
		t.Fatalf("canonical names warn: %+v", ds)
	}
	ty, fi := e.PackNames()
	if ty["widget"] != "gizmo" || fi["colour"] != "color" {
		t.Fatal("fmt --canonical would not migrate deprecated names")
	}
}

// retire with replaced_by redirects (never breaks a reference); without, the name parses as
// generic and warns LND-CHG-102. A redirect does not make the tombstone hit the replacement.
func TestRetireRedirect(t *testing.T) {
	e := Cargar(Defecto, packBase+"\n@retire widget\nreplaced_by: gadget\ndate: 2026-11-18\n@@\n\n@retire colour\nkind: field\n@@\n")
	if e.Conocido("widget") || !e.Conocido("gadget") || e.TipoCanon("widget") != "gadget" {
		t.Fatalf("retire+redirect: %v %v %s", e.Conocido("widget"), e.Conocido("gadget"), e.TipoCanon("widget"))
	}
	if e.RetiradoEn["widget"] != "2026-11-18" {
		t.Fatalf("date: %v", e.RetiradoEn)
	}
	ds := e.Avisos("widget", []lnd.Prop{{K: "colour"}})
	if len(ds) != 2 || ds[0].Code != DiagObsoleto || ds[1].Code != DiagRetirado {
		t.Fatalf("avisos: %+v", ds)
	}
	e2 := Cargar(Defecto, packBase+"\n@retira widget\n@@\n")
	if ds := e2.Avisos("widget", nil); len(ds) != 1 || ds[0].Code != DiagRetirado {
		t.Fatalf("retire without replacement: %+v", ds)
	}
}
