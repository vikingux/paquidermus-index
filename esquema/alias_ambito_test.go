package esquema

import (
	"strings"
	"testing"

	"paquidermus/internal/lnd"
)

// Backlog «pack alias scoping»: a pack alias binds only names that are free or already mean
// the same thing; it never rebinds a registry type or field, or another pack's alias.
func TestAliasPackNoFiltra(t *testing.T) {
	acme := rehash("@pack acme\nid: acme\nversion: 1\nprecedence: 50\nhash: x\n@@\n\n@type parcel\nname: parcel\nalias: note\nalias: hito\nalias: bulto\nfields: weight, status\n@@\n\n@field weight\nname: weight\nalias: status\nalias: gross_kg\n@@\n")
	e := Cargar(Defecto, logistics(t), acme)
	for in, want := range map[string]string{"note": "note", "hito": "milestone", "bulto": "parcel", "nota": "note"} {
		if got := e.TipoCanon(in); got != want {
			t.Errorf("type %s → %s, want %s", in, got, want)
		}
	}
	for in, want := range map[string]string{"status": "estado", "gross_kg": "weight"} {
		if got := e.CampoCanon(in); got != want {
			t.Errorf("field %s → %s, want %s", in, got, want)
		}
	}
	var cs []string
	for _, c := range e.Colisiones {
		cs = append(cs, c.String())
	}
	got := strings.Join(cs, "\n")
	for _, w := range []string{`type alias "note" of parcel is already note in the registry`, `type alias "hito" of parcel is already milestone`, `field alias "status" of weight is already estado`} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in\n%s", w, got)
		}
	}
	// the registry keeps validating: a @note with status is not a parcel
	if ds := e.Validar("parcel", []lnd.Prop{{K: "weight"}, {K: "status"}}); len(ds) != 0 {
		t.Fatalf("parcel: %+v", ds)
	}
	// alone (without logistics), «hito» is still the registry's milestone
	if got := Cargar(Defecto, acme).TipoCanon("hito"); got != "milestone" {
		t.Fatalf("hito → %s", got)
	}
}

// Two packs with the same alias for different things: the same precedence keeps the first
// and records the collision; a higher precedence wins.
func TestAliasEntrePacks(t *testing.T) {
	pk := func(id, prec, tipo string) string {
		return rehash("@pack " + id + "\nid: " + id + "\nversion: 1\nprecedence: " + prec + "\nhash: x\n@@\n\n@type " + tipo + "\nname: " + tipo + "\nalias: caja\nfields: peso\n@@\n")
	}
	e := Cargar(Defecto, pk("a", "50", "crate"), pk("b", "50", "box"))
	if e.TipoCanon("caja") != "crate" || len(e.Colisiones) != 1 || e.Colisiones[0].Pack != "b" || e.Colisiones[0].OwnerPack != "a" {
		t.Fatalf("same precedence: %s %+v", e.TipoCanon("caja"), e.Colisiones)
	}
	e = Cargar(Defecto, pk("a", "50", "crate"), pk("b", "60", "box"))
	if e.TipoCanon("caja") != "box" || len(e.Colisiones) != 0 {
		t.Fatalf("higher precedence: %s %+v", e.TipoCanon("caja"), e.Colisiones)
	}
}

// Scope written under an alias or a former name (b02 matrix): @hito with embarque:, and
// shipment: after the field and type renames, are all in the logistics scope.
func TestAmbitoAliasYNombreViejo(t *testing.T) {
	e := Cargar(Defecto, logistics(t))
	for _, k := range []string{"shipment", "embarque"} {
		if ds := e.Validar(e.TipoCanon("hito"), []lnd.Prop{{K: k, V: "s-1"}, {K: "owner", V: "x"}}); len(ds) != 1 || ds[0].Field != "owner" {
			t.Errorf("%s: %+v", k, ds)
		}
	}
	if ds := e.Validar("milestone", []lnd.Prop{{K: "owner", V: "x"}}); len(ds) != 0 {
		t.Errorf("out of scope must not be validated: %+v", ds)
	}
}
