//go:build vec

package indice

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

const docAutos = `# Flota
// perfil: lnd-1.1 · id: flota

@tarea t-auto
titulo: Revisar el auto de reparto
estado: pendiente

Cambiar aceite del auto.
@@

@tarea t-pan
titulo: Comprar pan
estado: hecho
@@

@nota n-coche
titulo: Coche viejo
@@
`

func TestEmbedIncrementalEHibrido(t *testing.T) {
	var ll, tx int64
	s := servidorMock(t, &ll, &tx)
	defer s.Close()
	raiz := t.TempDir()
	escribir(t, raiz, "flota.lnd", docAutos)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.Scan(".", false)
	w.Emb.URL, w.Emb.Lote = s.URL, 2
	var prog strings.Builder
	w.Progreso = &prog
	c := w.NuevoCliente()
	r, err := w.Embeber(context.Background(), c, false)
	if !strings.Contains(prog.String(), fmt.Sprintf("embed %d/%d", r.Nuevos, r.Nuevos)) || !strings.Contains(prog.String(), "blocks/s") {
		t.Fatalf("progress: %q", prog.String())
	}
	if err != nil {
		t.Fatal(err)
	}
	if r.Nuevos != r.Total || r.Total < 3 || r.Dim != 64 || ll < 2 {
		t.Fatalf("primer embed: %+v llamadas=%d", r, ll)
	}
	tx0 := tx
	r, _ = w.Embeber(context.Background(), c, false)
	if r.Nuevos != 0 || tx != tx0 {
		t.Fatalf("segundo embed debería ser 0: %+v", r)
	}
	// cambia un bloque y borra otro
	time.Sleep(10 * time.Millisecond)
	escribir(t, raiz, "flota.lnd", strings.Replace(strings.Replace(docAutos, "Comprar pan", "Comprar pan integral", 1), "@nota n-coche\ntitulo: Coche viejo\n@@\n", "", 1))
	w.Scan(".", false)
	r, _ = w.Embeber(context.Background(), c, false)
	if r.Nuevos != 1 || r.Borrados != 1 {
		t.Fatalf("incremental: %+v", r)
	}
	// «vehiculo» no aparece en el texto: FTS no encuentra, híbrido sí (sinónimo de auto)
	lex, _, _ := w.Consulta(Filtro{Texto: "vehiculo"})
	if len(lex) != 0 {
		t.Fatalf("fts no debería encontrar: %v", lex)
	}
	res, modo, err := w.ConsultaHibrida(context.Background(), c, Filtro{Texto: "vehiculo", Max: 3})
	if err != nil || modo != ModeHybrid || len(res) == 0 || res[0].ID != "t-auto" {
		t.Fatalf("hibrido: %v %v %+v", err, modo, res)
	}
	// filtros se respetan en la parte semántica
	res, _, _ = w.ConsultaHibrida(context.Background(), c, Filtro{Texto: "vehiculo", Facetas: map[string]string{"estado": "hecho"}})
	for _, x := range res {
		if x.ID == "t-auto" {
			t.Fatalf("filtro estado ignorado: %+v", res)
		}
	}
	// cambio de modelo rehace todo
	c.Modelo = "otro"
	if _, err := w.Embeber(context.Background(), c, false); err == nil || !strings.Contains(err.Error(), "--regenerate") {
		t.Fatalf("cambio de modelo sin --regenerar debe fallar: %v", err)
	}
	if _, _, err := w.ConsultaHibrida(context.Background(), c, Filtro{Texto: "x"}); err == nil {
		t.Fatal("híbrido con modelo distinto debe fallar")
	}
	s.Config.Handler = servidorDim(32)
	r, err = w.Embeber(context.Background(), c, true)
	if err != nil || r.Nuevos != r.Total || r.Dim != 32 {
		t.Fatalf("regenerar con otra dimensión: %v %+v", err, r)
	}
	if m, d := w.ModeloVectores(); m != c.Nombre() || d != "32" {
		t.Fatal(m, d)
	}
	if _, _, err := w.ConsultaHibrida(context.Background(), c, Filtro{Texto: "auto"}); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkEmbedYHibrido(b *testing.B) {
	var ll, tx int64
	s := servidorMock(b, &ll, &tx)
	defer s.Close()
	raiz := b.TempDir()
	var sb strings.Builder
	sb.WriteString("# Big\n// perfil: lnd-1.1 · id: big\n\n")
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&sb, "@tarea t-%d\ntitulo: tarea %d sobre auto pan gato %d\nestado: pendiente\n\nTexto del bloque %d con palabras varias.\n@@\n\n", i, i, i%37, i)
	}
	escribir(b, raiz, "big.lnd", sb.String())
	w, _ := Init(raiz)
	defer w.Cerrar()
	w.Scan(".", false)
	w.Emb.URL = s.URL
	c := w.NuevoCliente()
	t0 := time.Now()
	r, err := w.Embeber(context.Background(), c, false)
	if err != nil {
		b.Fatal(err)
	}
	b.Logf("embed %d bloques (mock): %s", r.Nuevos, time.Since(t0))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w.ConsultaHibrida(context.Background(), c, Filtro{Texto: "vehiculo pan", Max: 10})
	}
}

func servidorDim(d int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Input []string }
		json.NewDecoder(r.Body).Decode(&in)
		var out [][]float32
		for _, s := range in.Input {
			out = append(out, vecMock(s)[:d])
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": out})
	})
}

func TestSearchAutoHybridAndFallback(t *testing.T) {
	var ll, tx int64
	s := servidorMock(t, &ll, &tx)
	raiz := t.TempDir()
	escribir(t, raiz, "flota.lnd", docAutos)
	w, _ := Init(raiz)
	defer w.Cerrar()
	w.Scan(".", false)
	w.Emb.URL = s.URL
	c := w.NuevoCliente()
	ctx := context.Background()
	if _, mode, _ := w.Search(ctx, c, Filtro{Texto: "auto"}, false, false); mode != ModeKeyword {
		t.Fatalf("no vectors yet → keyword, got %s", mode)
	}
	w.Embeber(ctx, c, false)
	if _, mode, _ := w.Search(ctx, c, Filtro{Texto: "auto"}, false, false); mode != ModeHybrid {
		t.Fatalf("vectors → hybrid, got %s", mode)
	}
	if _, mode, _ := w.Search(ctx, c, Filtro{Texto: "auto"}, true, false); mode != ModeKeyword {
		t.Fatalf("--keyword, got %s", mode)
	}
	s.Close() // endpoint down → silent fallback
	if res, mode, err := w.Search(ctx, c, Filtro{Texto: "auto"}, false, false); err != nil || mode != ModeKeyword || len(res) == 0 {
		t.Fatalf("fallback: %v %s %d", err, mode, len(res))
	}
	if _, _, err := w.Search(ctx, c, Filtro{Texto: "auto"}, false, true); err == nil {
		t.Fatal("--hybrid with endpoint down must fail")
	}
}

func TestEmbedCambioDePrefijosPideRegenerar(t *testing.T) {
	var ll, tx int64
	s := servidorMock(t, &ll, &tx)
	defer s.Close()
	raiz := t.TempDir()
	escribir(t, raiz, "flota.lnd", docAutos)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.Scan(".", false)
	w.Emb.URL = s.URL
	c := w.NuevoCliente()
	if _, err := w.Embeber(context.Background(), c, false); err != nil {
		t.Fatal(err)
	}
	var pd, pq string
	w.DB.QueryRow("SELECT pref_doc, pref_query FROM emb_conjunto WHERE id=1").Scan(&pd, &pq)
	if pd != "search_document: " || pq != "search_query: " {
		t.Fatalf("emb_conjunto prefixes: %q %q", pd, pq)
	}
	q := "query: "
	w.Emb.PrefQuery = &q
	if _, err := w.Embeber(context.Background(), c, false); err == nil || !strings.Contains(err.Error(), "--regenerate") {
		t.Fatalf("prefix change without --regenerate must fail: %v", err)
	}
	if _, _, err := w.ConsultaHibrida(context.Background(), c, Filtro{Texto: "x"}); err == nil {
		t.Fatal("hybrid with changed prefixes must fail")
	}
	if _, err := w.Embeber(context.Background(), c, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.ConsultaHibrida(context.Background(), c, Filtro{Texto: "auto"}); err != nil {
		t.Fatal(err)
	}
	// legacy index (no stored prefixes) counts as nomic prefixes
	w.Emb.PrefQuery = nil
	w.Embeber(context.Background(), c, true)
	w.setMeta("emb_prefijos", "")
	if _, err := w.Embeber(context.Background(), c, false); err != nil {
		t.Fatalf("legacy nomic index should not need regenerate: %v", err)
	}
}
