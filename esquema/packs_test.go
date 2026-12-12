package esquema

import (
	"slices"
	"strings"
	"testing"

	"paquidermus/internal/lnd"
)

// Each built-in pack carries its own «hash:» (draft 1.4 §6.1); a stale one would not load.
func TestPacksIncluidosHash(t *testing.T) {
	ps := PacksIncluidos()
	if len(ps) == 0 {
		t.Fatal("no built-in packs")
	}
	for _, p := range ps {
		var h string
		for _, b := range lnd.Parse(p.Source).Bloques {
			if b.Canon == "pack" {
				h = b.Get("hash")
			}
		}
		if want := lnd.HashPack(p.Source); h != want {
			t.Errorf("%s: hash: %s, want %s", p.ID, h, want)
		}
		if res := lnd.CargarPacks([]lnd.Pack{{Name: p.ID, Source: p.Source}}, true); len(res.Errores) > 0 {
			t.Errorf("%s: %+v", p.ID, res.Errores)
		}
	}
}

func TestPackLogistics(t *testing.T) {
	p, ok := PackIncluidoPor("logistica")
	if !ok || p.ID != "logistics" || p.Status != "experimental" || !strings.Contains(p.Spec, "1.4") {
		t.Fatalf("pack: %+v %v", p, ok)
	}
	e := Cargar(Defecto, p.Source)
	for es, en := range map[string]string{"embarque": "shipment", "contenedor": "container", "incoterm": "incoterm", "aduana": "customs", "hito": "milestone"} {
		if c := e.TipoCanon(es); c != en || !e.Conocido(c) {
			t.Errorf("type %s → %s (known %v), want %s", es, c, e.Conocido(c), en)
		}
	}
	for es, en := range map[string]string{"destino": "destination", "naviera": "carrier", "contenedores": "containers", "precinto": "seal", "codigo": "code", "evento": "event", "ubicacion": "location"} {
		if c := e.CampoCanon(es); c != en {
			t.Errorf("field %s → %s, want %s", es, c, en)
		}
	}
	// no pack name overrides a registry alias: the registry's own fields keep resolving
	base := Cargar(Defecto)
	for k, c := range base.aCampo {
		if e.aCampo[k] != c {
			t.Errorf("pack changed registry key %q: %s → %s", k, c, e.aCampo[k])
		}
	}
	for k, c := range base.aTipo {
		if e.aTipo[k] != c {
			t.Errorf("pack changed registry type %q: %s → %s", k, c, e.aTipo[k])
		}
	}
	codes := []string{"EXW", "FCA", "CPT", "CIP", "DAP", "DPU", "DDP", "FAS", "FOB", "CFR", "CIF"}
	for _, c := range codes {
		if ds := e.Validar("incoterm", []lnd.Prop{{K: "code", V: strings.ToLower(c)}}); len(ds) > 0 {
			t.Errorf("%s: %+v", c, ds)
		}
	}
	ds := e.Validar("shipment", []lnd.Prop{{K: "incoterm", V: "FOB Port A"}, {K: "incoterm", V: "XYZ Port A"}, {K: "colour", V: "red"}, {K: "titulo", V: "ok"}, {K: "estado", V: "pendiente"}})
	if len(ds) != 2 || ds[0].Code != DiagValor || ds[0].Field != "incoterm" || ds[1].Code != DiagCampo || ds[1].Field != "colour" {
		t.Fatalf("diags: %+v", ds)
	}
	if ds := e.Validar("incoterm", []lnd.Prop{{K: "codigo", V: "FOB Port A"}}); len(ds) != 1 || ds[0].Code != DiagValor {
		t.Fatalf("code is the whole value: %+v", ds)
	}
	if ds := e.Validar("task", []lnd.Prop{{K: "colour", V: "red"}}); ds != nil {
		t.Fatalf("types without fields: are not validated: %+v", ds)
	}
}

// A type the pack extends but does not own (milestone) is validated with the pack's fields only
// in the pack's scope: blocks that carry its scope field (shipment, alias embarque).
func TestPackScopeSharedType(t *testing.T) {
	p, _ := PackIncluidoPor("logistics")
	e := Cargar(Defecto, p.Source)
	if mt := e.Tipos["milestone"]; mt == nil || !slices.Equal(mt.Ambito, []string{"shipment"}) {
		t.Fatalf("milestone scope: %+v", mt)
	}
	if st := e.Tipos["shipment"]; len(st.Ambito) != 0 {
		t.Fatalf("owned type has a scope: %+v", st.Ambito)
	}
	project := []lnd.Prop{{K: "title", V: "Beta release"}, {K: "owner", V: "team"}, {K: "due", V: "2026-12-01"}}
	if ds := e.Validar("milestone", project); ds != nil {
		t.Fatalf("project milestone outside scope: %+v", ds)
	}
	for _, k := range []string{"shipment", "embarque"} {
		ds := e.Validar("milestone", []lnd.Prop{{K: k, V: "shp-1"}, {K: "owner", V: "team"}, {K: "event", V: "loaded"}})
		if len(ds) != 1 || ds[0].Code != DiagCampo || ds[0].Field != "owner" {
			t.Fatalf("%s: milestone in scope: %+v", k, ds)
		}
	}
	// owned types are validated everywhere, scope field or not
	if ds := e.Validar("container", []lnd.Prop{{K: "colour", V: "red"}}); len(ds) != 1 {
		t.Fatalf("owned type: %+v", ds)
	}
}
