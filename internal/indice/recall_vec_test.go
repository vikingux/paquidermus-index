//go:build vec

package indice

import (
	"context"
	"testing"
)

// embLocal: in-process deterministic embedder (no network), same vectors as the HTTP mock.
type embLocal struct{}

func (embLocal) Nombre() string { return "recall-test-model" }
func (embLocal) Embeber(_ context.Context, ts []string) ([][]float32, error) {
	out := make([][]float32, len(ts))
	for i, s := range ts {
		out[i] = vecMock(s)
	}
	return out, nil
}

func TestRecallVectorLane(t *testing.T) {
	w := wsRecall(t)
	// before embedding: lane unavailable, recall still answers
	r := recallOK(t, w, embLocal{}, RecallOpts{Query: "pump"})
	if l := lane(r, LaneVector); l.Status != LaneUnavailable || len(r.Blocks) == 0 {
		t.Fatalf("no vectors yet: %+v", r.Lanes)
	}
	if _, err := w.Embeber(context.Background(), embLocal{}, false); err != nil {
		t.Fatal(err)
	}
	r = recallOK(t, w, embLocal{}, RecallOpts{Query: "orbital bearings"})
	noLeak(t, r)
	if l := lane(r, LaneVector); l.Status != LaneOK || l.Hits == 0 {
		t.Fatalf("vector lane: %+v", r.Lanes)
	}
	if rankOf(r, "t-alpha", LaneVector) != 1 {
		t.Fatalf("vector rank: %+v", r.Blocks)
	}
	// vector hits seed the graph lane too
	if rankOf(r, "t-beta", LaneGraph) == 0 {
		t.Fatalf("graph from vector seeds: %+v", r.Blocks)
	}
	// hidden blocks have vectors, but the lane filters them; include_hidden shows they were there
	h := recallOK(t, w, embLocal{}, RecallOpts{Query: "hidden pump zebra", IncludeHidden: true})
	if rankOf(h, "t-hid", LaneVector) == 0 {
		t.Fatalf("include_hidden vector: %+v", h.Blocks)
	}
	noLeak(t, recallOK(t, w, embLocal{}, RecallOpts{Query: "hidden pump zebra"}))
	// lane subset: vector only
	v := recallOK(t, w, embLocal{}, RecallOpts{Query: "orbital", Lanes: []string{LaneVector}})
	if lane(v, LaneBM25).Status != LaneOff || lane(v, LaneVector).Status != LaneOK {
		t.Fatalf("vector only: %+v", v.Lanes)
	}
}
