//go:build vec

package indice

import (
	"context"
	"strings"
	"testing"
)

// embEspia: deterministic embedder that records every text it is asked to embed.
type embEspia struct{ textos []string }

func (e *embEspia) Nombre() string { return "defense-test-model" }
func (e *embEspia) Embeber(_ context.Context, ts []string) ([][]float32, error) {
	e.textos = append(e.textos, ts...)
	out := make([][]float32, len(ts))
	for i, s := range ts {
		out[i] = vecMock(s)
	}
	return out, nil
}

// Nothing secret reaches the embeddings endpoint, in redact or block mode, also when vectors
// of the raw text already existed before the defense was turned on.
func TestDefensaEmbeddings(t *testing.T) {
	for _, modo := range []string{"redact", "block"} {
		t.Run(modo, func(t *testing.T) {
			w := wsDefensa(t, "", "")
			antes := &embEspia{}
			if _, err := w.Embeber(context.Background(), antes, false); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(antes.textos, "\n"), fxEmail) {
				t.Fatal("setup: raw text should have been embedded with the defense off")
			}
			configurarDefensa(t, w, modo, "")
			mustScan(w)
			espia := &embEspia{}
			if _, err := w.Embeber(context.Background(), espia, false); err != nil {
				t.Fatal(err)
			}
			sinSecretos(t, "embedding input", strings.Join(espia.textos, "\n"))
			if modo == "redact" && !strings.Contains(strings.Join(espia.textos, "\n"), "[REDACTED:email]") {
				t.Fatalf("redacted block should be re-embedded: %q", espia.textos)
			}
			// vector search over the clean index finds nothing secret either
			r := recallOK(t, w, espia, RecallOpts{Query: "Leaky note", Lanes: []string{LaneVector}})
			b, _ := jsonString(r)
			sinSecretos(t, "recall output", b)
			enDisco(t, w)
		})
	}
}
