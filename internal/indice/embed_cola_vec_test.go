//go:build vec

package indice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// mockEP: an OpenAI-compatible endpoint whose behavior tests can flip.
type mockEP struct {
	status   atomic.Int32 // non-zero: answer with this HTTP status
	other    atomic.Bool  // answer vectors of «another model»
	calls    atomic.Int64
	texts    atomic.Int64
	inflight atomic.Int32
	maxConc  atomic.Int32
	delay    time.Duration
	srv      *httptest.Server
}

func newMockEP(t testing.TB, delay time.Duration) *mockEP {
	m := &mockEP{delay: delay}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := m.inflight.Add(1)
		defer m.inflight.Add(-1)
		for {
			old := m.maxConc.Load()
			if c <= old || m.maxConc.CompareAndSwap(old, c) {
				break
			}
		}
		var in struct {
			Input []string `json:"input"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		m.calls.Add(1)
		if st := m.status.Load(); st != 0 {
			w.WriteHeader(int(st))
			fmt.Fprint(w, `{"error":"down"}`)
			return
		}
		m.texts.Add(int64(len(in.Input)))
		time.Sleep(m.delay)
		var d []map[string]any
		for i, s := range in.Input {
			v := vecMock(s)
			if m.other.Load() { // another model: same dimension, unrelated geometry
				for a, b := 0, len(v)-1; a < b; a, b = a+1, b-1 {
					v[a], v[b] = v[b], v[a]
				}
			}
			d = append(d, map[string]any{"index": i, "embedding": v})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": d, "usage": map[string]any{"prompt_tokens": 10 * len(in.Input)}})
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockEP) url() string { return m.srv.URL + "/v1" }

func wsFlota(t *testing.T, url string) *Workspace {
	t.Helper()
	raiz := t.TempDir()
	escribir(t, raiz, "flota.lnd", docAutos)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	w.Scan(".", false)
	w.Emb.Activo, w.Emb.URL, w.Emb.Modelo, w.Emb.Lote = true, url, "m", 1
	return w
}

func TestPartialCoverageStaleVectorsAndModes(t *testing.T) {
	m := newMockEP(t, 0)
	w := wsFlota(t, m.url())
	ctx := context.Background()
	if _, mode, _ := w.Search(ctx, w.NuevoCliente(), Filtro{Texto: "auto"}, false, false); mode != ModeKeyword {
		t.Fatalf("no vectors yet must be keyword, got %s", mode)
	}
	p, err := w.PlanEmbed(w.Embedder().Nombre(), false)
	if err != nil || len(p.Jobs) != 3 || p.Total != 3 {
		t.Fatalf("plan: %+v %v", p, err)
	}
	// store only the first job: partial
	vs, _ := w.NuevoCliente().Embeber(ctx, []string{p.Jobs[0].Texto})
	if n, err := w.StoreEmbeddings(p, p.Jobs[:1], vs); n != 1 || err != nil {
		t.Fatalf("store: %d %v", n, err)
	}
	if c := w.Coverage(); c.Embedded != 1 || c.Total != 3 || w.VectorsLabel() != "1/3" {
		t.Fatalf("coverage: %+v %s", c, w.VectorsLabel())
	}
	if _, mode, _ := w.Search(ctx, w.NuevoCliente(), Filtro{Texto: "auto"}, false, false); mode != ModeHybridPartial {
		t.Fatalf("partial vectors must be hybrid-partial, got %s", mode)
	}
	// the rest: resumes from DB state, no duplicate work
	p2, _ := w.PlanEmbed(w.Embedder().Nombre(), false)
	if len(p2.Jobs) != 2 || p2.Covered != 1 {
		t.Fatalf("resume plan: %+v", p2)
	}
	if _, err := w.Embeber(ctx, w.Embedder(), false); err != nil {
		t.Fatal(err)
	}
	if _, mode, _ := w.Search(ctx, w.NuevoCliente(), Filtro{Texto: "auto"}, false, false); mode != ModeHybrid || w.VectorsLabel() != "3/3" {
		t.Fatalf("full: %s %s", mode, w.VectorsLabel())
	}
	// change the t-auto block: its old vector must not be used (stale) until re-embedded
	escribir(t, w.Raiz, "flota.lnd", strings.Replace(docAutos, "Cambiar aceite del auto.", "Pintar la cerca del jardín.", 1))
	time.Sleep(10 * time.Millisecond)
	w.Scan(".", false)
	if w.VectorsLabel() != "2/3" {
		t.Fatalf("changed block must drop out of coverage: %s", w.VectorsLabel())
	}
	ns, _ := w.knn(vecMock("@tarea t-auto Revisar el auto de reparto\nCambiar aceite del auto."), 10)
	for _, n := range ns {
		var id string
		w.DB.QueryRow("SELECT COALESCE(id,'') FROM bloque WHERE n=?", n).Scan(&id)
		if id == "t-auto" {
			t.Fatal("knn returned a block through its stale vector")
		}
	}
	p3, _ := w.PlanEmbed(w.Embedder().Nombre(), false)
	if len(p3.Jobs) != 1 || !p3.Jobs[0].High {
		t.Fatalf("changed block must be one high-priority job: %+v", p3.Jobs)
	}
}

func TestPlanPriorityAndStaleGeneration(t *testing.T) {
	m := newMockEP(t, 0)
	w := wsFlota(t, m.url())
	model := w.Embedder().Nombre()
	p, _ := w.PlanEmbed(model, false)
	for _, j := range p.Jobs {
		if j.High {
			t.Fatalf("first embed of a corpus is backfill (low): %+v", j)
		}
	}
	// a new file arrives during the backfill → high, listed first
	escribir(t, w.Raiz, "nuevo.lnd", "# N\n// perfil: lnd-1.1 · id: nuevo\n\n@nota n-nueva\ntitulo: Nueva\n@@\n")
	w.Scan(".", false)
	p, _ = w.PlanEmbed(model, false)
	if len(p.Jobs) != 4 || !p.Jobs[0].High || !strings.Contains(p.Jobs[0].Clave, "n-nueva") || p.Jobs[1].High {
		t.Fatalf("priority: %+v", p.Jobs)
	}
	// regenerate bumps the generation: a batch from the old plan is refused
	if _, err := w.PlanEmbed(model, true); err != nil {
		t.Fatal(err)
	}
	vs, _ := w.NuevoCliente().Embeber(context.Background(), []string{p.Jobs[0].Texto})
	if _, err := w.StoreEmbeddings(p, p.Jobs[:1], vs); !errors.Is(err, ErrStalePlan) {
		t.Fatalf("want ErrStalePlan, got %v", err)
	}
	// deleted block: vector and backfill mark removed by the next plan
	if _, err := w.Embeber(context.Background(), w.Embedder(), false); err != nil {
		t.Fatal(err)
	}
	escribir(t, w.Raiz, "nuevo.lnd", "# N\n// perfil: lnd-1.1 · id: nuevo\n")
	time.Sleep(10 * time.Millisecond)
	w.Scan(".", false)
	p, _ = w.PlanEmbed(model, false)
	if p.Removed != 1 || len(p.Jobs) != 0 || w.VectorsLabel() != "3/3" {
		t.Fatalf("deleted: %+v %s", p, w.VectorsLabel())
	}
}

func TestFallbackSwitchingRules(t *testing.T) {
	prim, fb := newMockEP(t, 0), newMockEP(t, 0)
	w := wsFlota(t, prim.url())
	w.Emb.Fallback = FallbackConfig{Mode: FallbackAuto, URL: fb.url(), Model: "provider/m", After: 2, Cooldown: time.Minute}
	now := time.Now()
	w.Ahora = func() time.Time { return now }
	r := w.Embedder()
	ctx := context.Background()
	// empty set: nothing to verify against → auto never uses the fallback
	prim.status.Store(500)
	if _, prov, err := r.Embed(ctx, []string{"x"}, true); err == nil || prov != "primary" {
		t.Fatalf("1st failure: %s %v", prov, err)
	}
	if _, _, err := r.Embed(ctx, []string{"x"}, true); err == nil || !strings.Contains(err.Error(), "fallback cannot be used") && !IsTransient(err) {
		t.Fatalf("no reference: %v", err)
	}
	if fb.texts.Load() != 0 || fb.other.Load() {
		t.Fatal("fallback must not embed documents without a verified reference")
	}
	// primary back: full set, identity = primary
	prim.status.Store(0)
	r = w.Embedder()
	if _, err := w.Embeber(ctx, r, false); err != nil {
		t.Fatal(err)
	}
	if r.Nombre() != w.NuevoCliente().Nombre() {
		t.Fatal("vector set identity must be the primary's")
	}
	// primary down: failure 1 → error; failure 2 opens the breaker → this batch goes to the fallback
	prim.status.Store(503)
	w.NuevoCliente() // same limiter
	r.Primary.EsperaCarga = time.Millisecond
	_, prov, err := r.Embed(ctx, []string{"a"}, true)
	if err == nil || prov != "primary" || !IsTransient(err) {
		t.Fatalf("failure 1: %s %v", prov, err)
	}
	if _, prov, err = r.Embed(ctx, []string{"a"}, true); err != nil || prov != "fallback" {
		t.Fatalf("failure 2 must switch: %s %v", prov, err)
	}
	pc := prim.calls.Load()
	if _, prov, _ = r.Embed(ctx, []string{"b"}, true); prov != "fallback" || prim.calls.Load() != pc {
		t.Fatalf("breaker open: high jobs skip the primary (%s)", prov)
	}
	// backfill is not eligible in auto (unless embeddings_fallback_backfill)
	if _, prov, err = r.Embed(ctx, []string{"c"}, false); err == nil || prov != "primary" {
		t.Fatalf("backfill must wait for the primary: %s %v", prov, err)
	}
	if st := r.State(); !st.OnFallback || st.Compatible != "yes" {
		t.Fatalf("state: %+v", st)
	}
	// cooldown over and primary back → primary again
	prim.status.Store(0)
	now = now.Add(2 * time.Minute)
	if _, prov, err = r.Embed(ctx, []string{"d"}, true); err != nil || prov != "primary" {
		t.Fatalf("after cooldown: %s %v", prov, err)
	}
	// a config error (401) never switches
	prim.status.Store(401)
	for i := 0; i < 3; i++ {
		if _, prov, _ = r.Embed(ctx, []string{"e"}, true); prov != "primary" {
			t.Fatal("401 must not open the breaker")
		}
	}
	// incompatible provider (other model behind the same name) → refused, never stored
	prim.status.Store(500)
	fb.other.Store(true)
	r2 := w.Embedder()
	r2.Primary.EsperaCarga = time.Millisecond
	r2.Embed(ctx, []string{"f"}, true)
	r2.Embed(ctx, []string{"f"}, true) // opens the breaker; the probe fails → primary's error
	if _, _, err := r2.Embed(ctx, []string{"f"}, true); err == nil || !strings.Contains(err.Error(), "not the same model") {
		t.Fatalf("incompatible fallback must be refused: %v", err)
	}
	if st := r2.State(); !strings.HasPrefix(st.Compatible, "no:") {
		t.Fatalf("state: %+v", st)
	}
	// always: the namespace uses the fallback for everything (here compatible again)
	fb.other.Store(false)
	w.Emb.Fallback.Mode = FallbackAlways
	r3 := w.Embedder()
	if _, prov, err := r3.Embed(ctx, []string{"g"}, false); err != nil || prov != "fallback" {
		t.Fatalf("always: %s %v", prov, err)
	}
}

func TestUsageMetering(t *testing.T) {
	prim, fb := newMockEP(t, 0), newMockEP(t, 0)
	w := wsFlota(t, prim.url())
	ctx := context.Background()
	if _, err := w.Embeber(ctx, w.Embedder(), false); err != nil { // 3 blocks, batch 1 → 3 requests
		t.Fatal(err)
	}
	w.Search(ctx, w.NuevoCliente(), Filtro{Texto: "auto"}, false, false) // 1 query request
	w.Emb.Fallback = FallbackConfig{Mode: FallbackAlways, URL: fb.url()}
	w.Embedder().Embed(ctx, []string{"uno", "dos"}, true) // probe + 1 document request on the fallback
	prim.status.Store(401)
	w.Embedder().Primary.Embeber(WithEmbedKind(ctx, KindDocument), []string{"x"}) // failed request
	rep, err := ReadUsage(w.Raiz, "", "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]UsageRow{}
	for _, r := range rep.Rows {
		got[r.Provider+"/"+r.Kind] = r
	}
	if d := got["primary/document"]; d.Requests != 4 || d.Failed != 1 || d.Inputs != 4 || d.TokensReported != 30 || d.TokensEst == 0 {
		t.Fatalf("primary documents: %+v", d)
	}
	if q := got["primary/query"]; q.Requests != 1 || q.Inputs != 1 {
		t.Fatalf("queries: %+v", q)
	}
	if f := got["fallback/document"]; f.Requests != 1 || f.Inputs != 2 || f.TokensReported != 20 {
		t.Fatalf("fallback: %+v", f)
	}
	if p := got["fallback/probe"]; p.Requests != 1 {
		t.Fatalf("probe: %+v", p)
	}
	if rep.Totals.Requests != 7 || strings.Contains(fmt.Sprint(rep), "secret") {
		t.Fatalf("totals: %+v", rep.Totals)
	}
	day := time.Now().UTC().Format("2006-01-02")
	if r, _ := ReadUsage(w.Raiz, day, day); r.Totals.Requests != 7 {
		t.Fatalf("day filter: %+v", r.Totals)
	}
	if r, _ := ReadUsage(w.Raiz, "2000-01-01", "2000-01-02"); r.Totals.Requests != 0 {
		t.Fatalf("out of range: %+v", r.Totals)
	}
}

func TestEmbedDoesNotBlockOtherConnections(t *testing.T) {
	// CLI «embed» in one connection while another (serve, mcp) reads: reads never wait for the endpoint.
	m := newMockEP(t, 400*time.Millisecond)
	w := wsFlota(t, m.url())
	r, err := Abrir(w.Raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Cerrar()
	done := make(chan error, 1)
	go func() { _, err := w.Embeber(context.Background(), w.Embedder(), false); done <- err }()
	time.Sleep(100 * time.Millisecond)
	worst := time.Duration(0)
	for i := 0; i < 8; i++ {
		t0 := time.Now()
		if _, _, err := r.Search(context.Background(), nil, Filtro{Texto: "auto"}, true, false); err != nil {
			t.Fatal(err)
		}
		worst = max(worst, time.Since(t0))
		time.Sleep(50 * time.Millisecond)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if worst > 300*time.Millisecond {
		t.Fatalf("reader waited %s while embed ran", worst)
	}
}
