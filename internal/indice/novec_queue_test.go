//go:build !vec

package indice

import (
	"errors"
	"testing"
)

func TestStaticBuildEmbedStubs(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "flota.lnd", "# F\n\n@nota a\ntitulo: A\n@@\n\n@nota b\ntitulo: B\n@@\n\n@nota c\ntitulo: C\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.Scan(".", false)
	if _, err := w.PlanEmbed("m", false); !errors.Is(err, ErrSinVec) {
		t.Fatalf("PlanEmbed: %v", err)
	}
	if _, err := w.StoreEmbeddings(EmbedPlan{}, nil, nil); !errors.Is(err, ErrSinVec) {
		t.Fatalf("StoreEmbeddings: %v", err)
	}
	if c := w.Coverage(); c.Total != 3 || c.Embedded != 0 {
		t.Fatalf("coverage: %+v", c)
	}
	if w.VectorsLabel() != "" {
		t.Fatal("static build must not report vectors")
	}
	// usage reading works without vectors (billing from the static binary)
	if r, err := ReadUsage(raiz, "", ""); err != nil || r.Totals.Requests != 0 {
		t.Fatalf("usage: %+v %v", r, err)
	}
}
