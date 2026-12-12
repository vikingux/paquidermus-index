package indice

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// The cached Inconsistencies follow every index change and give the same answer as the
// uncached computation.
func TestAvisosCacheSigueCambios(t *testing.T) {
	w := nuevo(t)
	tiene := func() bool {
		for _, x := range w.Inconsistencies() {
			if x.Code == "duplicate-id" && x.File == "dup.lnd" {
				return true
			}
		}
		return false
	}
	escribir(t, w.Raiz, "dup.lnd", "@nota d-1\n@@\n\n@nota d-1\n@@\n")
	mustScan(w)
	if !tiene() || !tiene() { // second call: from the cache
		t.Fatal("duplicate-id expected")
	}
	if !reflect.DeepEqual(w.Inconsistencies(), w.inconsistencias()) {
		t.Fatal("cache differs from the computation")
	}
	escribir(t, w.Raiz, "dup.lnd", "@nota d-1\n@@\n\n@nota d-2\nx: y\n@@\n")
	mustScan(w)
	if tiene() {
		t.Fatal("stale warning after the fix")
	}
	escribir(t, w.Raiz, "dup.lnd", "@nota d-1\n@@\n\n@nota d-1\nx: yy\n@@\n")
	mustScan(w)
	if !tiene() {
		t.Fatal("warning must come back")
	}
}

// Parallel ranking returns exactly the one-pass result (order, scores, snippets).
func TestRankingParaleloIgualSecuencial(t *testing.T) {
	w := nuevo(t)
	for i := 0; i < 120; i++ {
		var b strings.Builder
		for j := 0; j < 5; j++ {
			fmt.Fprintf(&b, "@nota p-%d-%d\ntitulo: carga %s\nestado: %s\n\nembarque naviera %s puerto %d\n@@\n\n", i, j, strings.Repeat("naviera ", (i+j)%4), []string{"abierto", "cerrado"}[j%2], strings.Repeat("aduana ", j), i%7)
		}
		escribir(t, w.Raiz, fmt.Sprintf("p/f%03d.lnd", i), b.String())
	}
	mustScan(w)
	antes := UmbralParalelo
	t.Cleanup(func() { UmbralParalelo = antes })
	for k, f := range []Filtro{
		{Texto: "naviera", Max: 10},
		{Texto: "naviera aduana", Max: 25, ConTexto: true},
		{Texto: "puerto", Max: 500},
		{Texto: "naviera", Max: 7, Facetas: map[string]string{"estado": "cerrado"}},
		{Texto: "carga", Max: 10, Archivo: "p/f01*"},
		{Texto: "zzzz", Max: 10},
	} {
		UmbralParalelo = 1 << 30
		uno, _, err1 := w.Consulta(f)
		UmbralParalelo = 1
		par, _, err2 := w.Consulta(f)
		if err1 != nil || err2 != nil || !reflect.DeepEqual(uno, par) {
			t.Fatalf("%+v: sequential %d vs parallel %d (%v %v)", f, len(uno), len(par), err1, err2)
		}
		if k < 3 && len(uno) < min(f.Max, 100) {
			t.Fatalf("%+v: too few results to compare (%d)", f, len(uno))
		}
	}
	if len(w.abrirLectores()) < 2 {
		t.Skip("one CPU: the parallel path was not exercised")
	}
}
