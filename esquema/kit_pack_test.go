package esquema

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"paquidermus/internal/lnd"
)

// packKit builds packs/kit.lnd from lexico.json «kit_proposed» (the single source: a type added
// there is a test failure here until the pack is regenerated with PQ_GEN_KIT=1).
func packKit(t *testing.T) string {
	t.Helper()
	var m struct {
		Kit struct {
			Types []struct{ EN, ES, Family string } `json:"types"`
		} `json:"kit_proposed"`
	}
	if err := json.Unmarshal(lnd.LexicoJSON, &m); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("# Kit types pack\nTypes the kit renderer knows that are not in the registry (lexico.json «kit_proposed»; 1.3 §10 rule 1 keeps them out of it). Installing this pack makes them known types with their Spanish alias, opt-in per workspace: `paquidermus schema install kit`, then `paquidermus schema lock`. Generated from lexico.json by esquema/kit_pack_test.go (PQ_GEN_KIT=1); do not edit by hand.\n\n// profile: lnd-1.4 · scope: paquidermus/packs · id: pack-kit\n\n---\n\n")
	b.WriteString("@pack kit\nid: kit\nversion: 0.1.0\nprecedence: 10\nstatus: experimental\nspec: lnd-1.4-draft\nhash: x\n@@\n")
	for _, ty := range m.Kit.Types {
		fmt.Fprintf(&b, "\n@type %s\nname: %s\nfamily: %s\n", ty.EN, ty.EN, ty.Family)
		if ty.ES != "" && ty.ES != ty.EN {
			fmt.Fprintf(&b, "alias: %s\n", ty.ES)
		}
		b.WriteString("@@\n")
	}
	return rehash(b.String())
}

func TestPackKitDesdeLexico(t *testing.T) {
	want := packKit(t)
	if os.Getenv("PQ_GEN_KIT") != "" {
		if err := os.WriteFile("packs/kit.lnd", []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, ok := PackIncluidoPor("kit")
	if !ok || p.Source != want {
		t.Fatal("packs/kit.lnd is not the one generated from lexico.json kit_proposed: run PQ_GEN_KIT=1 go test ./esquema -run TestPackKitDesdeLexico")
	}
	cargaPack(t, "kit", p.Source)
	sin := Cargar(Defecto)
	con := Cargar(Defecto, p.Source)
	if len(con.Colisiones) != 0 {
		t.Fatalf("kit aliases collide: %+v", con.Colisiones)
	}
	if sin.Tipos["recipe"] != nil || sin.Familia(sin.TipoCanon("receta")) != "otro" {
		t.Fatal("without the pack, recipe must stay outside the registry")
	}
	for es, en := range map[string]string{"receta": "recipe", "viaje": "trip", "repaso": "review-session", "menu": "menu"} {
		if got := con.TipoCanon(es); got != en || con.Tipos[en] == nil {
			t.Errorf("%s → %s (known %v), want %s", es, got, con.Tipos[en] != nil, en)
		}
	}
	if len(p.Types) != 18 {
		t.Fatalf("types: %d", len(p.Types))
	}
}
