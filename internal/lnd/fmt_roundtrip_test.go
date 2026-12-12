package lnd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// what a reader sees, minus the spelling of names
type vista struct {
	Canon, ID        string
	Props            [][3]string
	Cuerpo, Comments []string
}

func vistaDe(src string) []vista {
	var out []vista
	for _, b := range Parse(src).Bloques {
		v := vista{Canon: b.Canon, ID: b.ID, Cuerpo: b.Cuerpo, Comments: b.Comentarios}
		for _, p := range b.Props {
			v.Props = append(v.Props, [3]string{p.canon(), p.V, map[bool]string{true: "m"}[p.Multi]})
		}
		out = append(out, v)
	}
	return out
}

// Real sources: conformance fixtures and the repo's own .lnd files.
func fuentesReales(t *testing.T) map[string]string {
	m := map[string]string{}
	for _, f := range []string{"testdata/conformance/fixtures.json", "testdata/conformance/fixtures-tipos.json"} {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var fx Fixtures
		if err := json.Unmarshal(raw, &fx); err != nil {
			t.Fatal(err)
		}
		for _, c := range fx.Cases {
			m[f+"#"+c.ID] = c.Source
		}
	}
	for _, g := range []string{"../../*.lnd", "../../docs/*.lnd", "../../esquema/*.lnd"} {
		ps, _ := filepath.Glob(g)
		for _, p := range ps {
			b, _ := os.ReadFile(p)
			m[p] = string(b)
		}
	}
	if len(m) < 15 {
		t.Fatalf("few sources: %d", len(m))
	}
	return m
}

// fmt --canonical: same reading, idempotent, and en → es → en comes back.
func TestRewriteRoundTripReal(t *testing.T) {
	t.Run("embedded", func(t *testing.T) { roundTrip(t) })
	t.Run("zh-eval-passed", func(t *testing.T) { conZHEvaluado(t); roundTrip(t) })
}

func roundTrip(t *testing.T) {
	for name, src := range fuentesReales(t) {
		en, _, err := Rewrite(src, IdiomaEN)
		if err == ErrLoneCR {
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(vistaDe(en), vistaDe(src)) {
			t.Errorf("%s: canonical text reads differently", name)
		}
		if again, _, _ := Rewrite(en, IdiomaEN); again != en {
			t.Errorf("%s: not idempotent", name)
		}
		for _, l := range []string{IdiomaES, IdiomaZH} {
			x, _, _ := Rewrite(en, l)
			if !reflect.DeepEqual(vistaDe(x), vistaDe(src)) {
				t.Errorf("%s: %s text reads differently", name, l)
			}
			if back, _, _ := Rewrite(x, IdiomaEN); back != en {
				t.Errorf("%s: en → %s → en differs", name, l)
			}
		}
	}
}
