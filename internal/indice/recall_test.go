package indice

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

// Synthetic plant notes: «pump» hits by keyword, t-beta only through a relation of t-alpha,
// n-delta only by date, and hidden blocks that would match every lane.
const docRecall = `# Plant notes

// profile: lnd-1.1 · scope: demo · id: plant

---

@task t-alpha
title: Orbital pump maintenance
status: pending
date: 2026-03-10
depends_on: t-beta, n-hid-dep

Grease the orbital pump bearings.
@@

@task t-beta
title: Spare parts order
fecha: 2026-01-05
status: done
@@

@note n-gamma
title: Pump noise report
date: 2025-11-20
@@

@note n-delta
title: Quarterly audit of the cafeteria
date: 2026-03-15
@@

@task t-hid
title: Hidden pump HIDDEN_ZEBRA_TOKEN
oculto: si
date: 2026-03-12
depends_on: t-alpha
@@

@note n-hid-dep
title: Hidden dependency HIDDEN_LYNX_TOKEN
hidden: yes
date: 2026-03-11
@@
`

func wsRecall(t *testing.T) *Workspace {
	t.Helper()
	raiz := t.TempDir()
	escribir(t, raiz, "notes.lnd", docRecall)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	mustScan(w)
	return w
}

func recallOK(t *testing.T, w *Workspace, e Embebedor, o RecallOpts) RecallResult {
	t.Helper()
	r, err := w.Recall(context.Background(), e, o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func lane(r RecallResult, name string) RecallLane {
	for _, l := range r.Lanes {
		if l.Name == name {
			return l
		}
	}
	return RecallLane{}
}

func ids(r RecallResult) []string {
	var out []string
	for _, b := range r.Blocks {
		out = append(out, b.Ref[strings.Index(b.Ref, "#")+1:])
	}
	return out
}

func rankOf(r RecallResult, id, l string) int {
	for _, b := range r.Blocks {
		if strings.HasSuffix(b.Ref, "#"+id) {
			return b.Ranks[l]
		}
	}
	return 0
}

func noLeak(t *testing.T, r RecallResult) {
	t.Helper()
	b, _ := json.Marshal(r)
	for _, s := range []string{"HIDDEN_ZEBRA_TOKEN", "HIDDEN_LYNX_TOKEN", "t-hid", "n-hid-dep\"", "#n-hid-dep"} {
		if strings.Contains(string(b), s) {
			t.Fatalf("hidden block leaked (%s): %s", s, b)
		}
	}
}

func TestRecallLanesAndHidden(t *testing.T) {
	w := wsRecall(t)
	r := recallOK(t, w, nil, RecallOpts{Query: "pump"})
	noLeak(t, r)
	// bm25: both pump blocks
	if l := lane(r, LaneBM25); l.Status != LaneOK || l.Hits != 2 || rankOf(r, "n-gamma", LaneBM25) == 0 || rankOf(r, "t-alpha", LaneBM25) == 0 {
		t.Fatalf("bm25 lane: %+v %v", l, ids(r))
	}
	// graph: t-beta reached only through t-alpha's relation; the hidden neighbours are not
	if l := lane(r, LaneGraph); l.Status != LaneOK || l.Hits != 1 || rankOf(r, "t-beta", LaneGraph) != 1 || rankOf(r, "t-beta", LaneBM25) != 0 {
		t.Fatalf("graph lane: %+v %v", l, r.Blocks)
	}
	// temporal without window: dated candidates, newest first
	if rankOf(r, "t-alpha", LaneTemporal) != 1 || rankOf(r, "t-beta", LaneTemporal) != 2 || rankOf(r, "n-gamma", LaneTemporal) != 3 {
		t.Fatalf("temporal order: %+v", r.Blocks)
	}
	if rankOf(r, "n-delta", LaneTemporal) != 0 {
		t.Fatalf("without a window the temporal lane only reorders candidates: %v", ids(r))
	}
	// the filter is what hides them: with include_hidden they show up in the lanes
	h := recallOK(t, w, nil, RecallOpts{Query: "pump", IncludeHidden: true})
	if rankOf(h, "t-hid", LaneBM25) == 0 || rankOf(h, "t-hid", LaneGraph) == 0 || rankOf(h, "n-hid-dep", LaneGraph) == 0 {
		t.Fatalf("include_hidden: %+v", h.Blocks)
	}
}

func TestRecallTemporalWindow(t *testing.T) {
	w := wsRecall(t)
	r := recallOK(t, w, nil, RecallOpts{Query: "pump 2026-03"})
	noLeak(t, r)
	if r.Window == nil || r.Window.Since != "2026-03-01" || r.Window.Until != "2026-03-31" || r.Window.Source != "query" {
		t.Fatalf("window: %+v", r.Window)
	}
	// the date is not searched as text: bm25 still finds both pump blocks
	if lane(r, LaneBM25).Hits != 2 {
		t.Fatalf("bm25 with date stripped: %+v", r.Lanes)
	}
	// inside the window: n-delta (newest) then t-alpha; n-gamma (2025) and hidden ones are out
	if rankOf(r, "n-delta", LaneTemporal) != 1 || rankOf(r, "t-alpha", LaneTemporal) != 2 || rankOf(r, "n-gamma", LaneTemporal) != 0 || lane(r, LaneTemporal).Hits != 2 {
		t.Fatalf("temporal window: %+v", r.Blocks)
	}
	// flags win over the query and accept YYYY
	f := recallOK(t, w, nil, RecallOpts{Query: "pump", Since: "2025", Until: "2025-12"})
	if f.Window.Since != "2025-01-01" || f.Window.Until != "2025-12-31" || f.Window.Source != "flags" || rankOf(f, "n-gamma", LaneTemporal) != 1 || lane(f, LaneTemporal).Hits != 1 {
		t.Fatalf("flag window: %+v %+v", f.Window, f.Blocks)
	}
	// only a window, no text: pure temporal recall, still no hidden block
	p := recallOK(t, w, nil, RecallOpts{Since: "2026-03-01", Until: "2026-03-31"})
	noLeak(t, p)
	if got := strings.Join(ids(p), ","); got != "n-delta,t-alpha" {
		t.Fatalf("pure temporal: %s", got)
	}
	for _, bad := range []RecallOpts{{Since: "2026-13"}, {Until: "yesterday"}, {Since: "2026-02", Until: "2026-01"}, {Since: "2026-02-30"}} {
		if _, err := w.Recall(context.Background(), nil, bad); err == nil {
			t.Fatalf("expected error for %+v", bad)
		}
	}
}

func TestRecallRRFMath(t *testing.T) {
	ks, p := rrfK(60, []string{"a", "b", "c"}, []string{"c", "a", "d"}, nil, []string{"d"})
	want := map[string]float64{"a": 1.0/61 + 1.0/62, "b": 1.0 / 62, "c": 1.0/63 + 1.0/61, "d": 1.0/63 + 1.0/61}
	for k, v := range want {
		if math.Abs(p[k]-v) > 1e-12 {
			t.Fatalf("rrf %s = %v, want %v", k, p[k], v)
		}
	}
	// a > c = d (tie by key) > b
	if strings.Join(ks, "") != "acdb" {
		t.Fatalf("rrf order: %v", ks)
	}
	if strings.Join(RRF([]string{"a", "b", "c"}, []string{"c", "a", "d"}), "") != strings.Join(func() []string { k, _ := rrfK(RRFK, []string{"a", "b", "c"}, []string{"c", "a", "d"}); return k }(), "") {
		t.Fatal("RRF and rrfK disagree")
	}
	// every fused block: score = Σ 1/(k+rank) over its lanes, blocks in descending score
	w := wsRecall(t)
	r := recallOK(t, w, nil, RecallOpts{Query: "pump"})
	if r.K != 60 || len(r.Blocks) < 3 {
		t.Fatalf("result: %+v", r)
	}
	for i, b := range r.Blocks {
		s := 0.0
		for _, n := range b.Ranks {
			s += 1.0 / float64(r.K+n)
		}
		if math.Abs(s-b.Score) > 1e-12 {
			t.Fatalf("%s score %v != Σ ranks %v", b.Ref, b.Score, s)
		}
		if i > 0 && b.Score > r.Blocks[i-1].Score {
			t.Fatalf("not sorted by rrf: %+v", r.Blocks)
		}
	}
}

func TestRecallMaxTokens(t *testing.T) {
	w := wsRecall(t)
	full := recallOK(t, w, nil, RecallOpts{Query: "pump"})
	if full.MaxTokens != DefaultBudget || full.Omitted != 0 {
		t.Fatalf("default budget: %+v", full)
	}
	for _, mt := range []int{1, 30, 45, 60, full.Used - 1, full.Used} {
		a := recallOK(t, w, nil, RecallOpts{Query: "pump", MaxTokens: mt})
		b := recallOK(t, w, nil, RecallOpts{Query: "pump", MaxTokens: mt})
		ja, _ := json.Marshal(a)
		jb, _ := json.Marshal(b)
		if string(ja) != string(jb) {
			t.Fatalf("max_tokens=%d not deterministic", mt)
		}
		sum := 0
		last := -1
		for _, x := range a.Blocks {
			sum += x.Tokens
			// kept blocks keep the fused order
			i := strings.Index(string(jFull(full)), x.Ref)
			if i < last {
				t.Fatalf("max_tokens=%d reordered: %v", mt, ids(a))
			}
			last = i
		}
		if a.Used > mt || sum != a.Used || a.Omitted != a.Candidates-len(a.Blocks) {
			t.Fatalf("max_tokens=%d used=%d sum=%d omitted=%d: %+v", mt, a.Used, sum, a.Omitted, a)
		}
	}
	if r := recallOK(t, w, nil, RecallOpts{Query: "pump", MaxTokens: 1}); len(r.Blocks) != 0 || r.Omitted != r.Candidates {
		t.Fatalf("1 token fits nothing: %+v", r)
	}
	// a long block is cut to fit when at least 80 characters fit
	escribir(t, w.Raiz, "long.lnd", "# L\n// profile: lnd-1.1 · id: long\n\n@note n-long\ntitle: Pump manual\n\n"+strings.Repeat("pump spare word ", 200)+"\n@@\n")
	mustScan(w)
	r := recallOK(t, w, nil, RecallOpts{Query: "pump manual", MaxTokens: 120, Lanes: []string{LaneBM25}})
	if len(r.Blocks) != 1 || !r.Blocks[0].Truncated || !strings.HasSuffix(r.Blocks[0].Content, TruncMarker) || r.Used > 120 {
		t.Fatalf("truncation: %+v", r)
	}
}

func jFull(r RecallResult) []byte { b, _ := json.Marshal(r.Blocks); return b }

func TestRecallLaneSubsetAndDegradation(t *testing.T) {
	w := wsRecall(t)
	r := recallOK(t, w, nil, RecallOpts{Query: "pump", Lanes: []string{"bm25,graph"}})
	if lane(r, LaneVector).Status != LaneOff || lane(r, LaneTemporal).Status != LaneOff || lane(r, LaneGraph).Status != LaneOK {
		t.Fatalf("subset: %+v", r.Lanes)
	}
	for _, b := range r.Blocks {
		if b.Ranks[LaneTemporal] != 0 {
			t.Fatalf("temporal off but ranked: %+v", b)
		}
	}
	if _, err := w.Recall(context.Background(), nil, RecallOpts{Query: "pump", Lanes: []string{"bm25,llm"}}); err == nil {
		t.Fatal("unknown lane must fail")
	}
	// vector lane: unavailable (static build, or no embedder) and the other three are still fused
	d := recallOK(t, w, nil, RecallOpts{Query: "pump"})
	v := lane(d, LaneVector)
	if v.Status != LaneUnavailable || v.Reason == "" {
		t.Fatalf("vector lane: %+v", v)
	}
	if !VecDisponible && !strings.Contains(v.Reason, "static build") {
		t.Fatalf("static reason: %+v", v)
	}
	if len(d.Blocks) < 3 || lane(d, LaneBM25).Status != LaneOK || lane(d, LaneGraph).Status != LaneOK || lane(d, LaneTemporal).Status != LaneOK {
		t.Fatalf("degraded recall: %+v", d)
	}
	if !strings.Contains(d.Text(), "vector=unavailable") || !strings.Contains(d.Text(), "rrf_k=60") {
		t.Fatalf("text: %s", d.Text())
	}
	// no match anywhere: empty lanes, no blocks, no error
	z := recallOK(t, w, nil, RecallOpts{Query: "nonexistentword"})
	if len(z.Blocks) != 0 || lane(z, LaneBM25).Status != LaneEmpty {
		t.Fatalf("no match: %+v", z)
	}
}
