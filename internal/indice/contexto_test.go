package indice

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func wsCtx(t *testing.T) *Workspace {
	t.Helper()
	raiz := t.TempDir()
	escribir(t, raiz, "a.lnd", docA)
	escribir(t, raiz, "b.lnd", docB)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	w.Scan(".", false)
	t.Cleanup(func() { w.Cerrar() })
	return w
}

func TestContextNeighborsAndBudget(t *testing.T) {
	w := wsCtx(t)
	r, err := w.Context(context.Background(), nil, "fixtures", 2000, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Blocks) < 2 || r.Blocks[0].Ref != "a.lnd#t-2" || r.Mode != ModeKeyword {
		t.Fatalf("%+v", r)
	}
	if r.Blocks[0].Status == "" {
		t.Fatal("status missing")
	}
	via := map[string]bool{}
	for _, b := range r.Blocks[1:] {
		if b.Via != "a.lnd#t-2" {
			t.Fatalf("neighbor without via: %+v", b)
		}
		via[b.Ref] = true
	}
	if !via["a.lnd#t-1"] || !via["b.lnd#n-1"] {
		t.Fatalf("1-hop neighbors: %v", via)
	}
	if r.Used > r.Budget {
		t.Fatal("over budget")
	}
	// tiny budget: truncation marker or omission, never over budget
	s, _ := w.Context(context.Background(), nil, "fixtures", 60, true)
	if s.Used > 60 || s.Omitted == 0 {
		t.Fatalf("budget 60: %+v", s)
	}
	for _, b := range s.Blocks {
		if b.Truncated && !strings.HasSuffix(b.Content, TruncMarker) {
			t.Fatal("truncated without marker")
		}
	}
	if !strings.Contains(r.Text(), "// a.lnd#t-2") || !strings.Contains(r.LND(), "@nota c-1") {
		t.Fatal("formats")
	}
}

func TestContextEmpty(t *testing.T) {
	w := wsCtx(t)
	r, err := w.Context(context.Background(), nil, "zzzqqq", 0, true)
	if err != nil || len(r.Blocks) != 0 || r.Omitted != 0 || r.Budget != DefaultBudget {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestChangesCursor(t *testing.T) {
	w := wsCtx(t)
	c0, err := w.ChangesSince("", 0)
	if err != nil || len(c0.Changes) == 0 {
		t.Fatal(c0, err)
	}
	// round-trip: nothing after the returned cursor
	c1, _ := w.ChangesSince(c0.Cursor, 0)
	if len(c1.Changes) != 0 || c1.Cursor != c0.Cursor {
		t.Fatalf("round trip: %+v", c1)
	}
	// delete a block and a file → tombstones
	time.Sleep(10 * time.Millisecond)
	escribir(t, w.Raiz, "a.lnd", strings.Replace(docA, "@receta r-1\ntitulo: Locro de papa\ndificultad: alta\n@@\n", "", 1))
	os.Remove(filepath.Join(w.Raiz, "b.lnd"))
	w.Scan(".", false)
	c2, _ := w.ChangesSince(c0.Cursor, 0)
	tomb := map[string]bool{}
	for _, c := range c2.Changes {
		if c.Tombstone {
			tomb[c.Ruta+"#"+c.ID] = true
		}
	}
	if !tomb["a.lnd#r-1"] || !tomb["b.lnd#"] {
		t.Fatalf("tombstones: %+v", c2.Changes)
	}
	// restart: cursor still valid, sequence continues
	raiz := w.Raiz
	w.Cerrar()
	w2, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Cerrar()
	c3, _ := w2.ChangesSince(c2.Cursor, 0)
	if len(c3.Changes) != 0 || c3.Cursor != c2.Cursor {
		t.Fatalf("after restart: %+v", c3)
	}
	escribir(t, raiz, "c.lnd", "# C\n\n@nota n-9\ntitulo: nueva\n@@\n")
	w2.Scan(".", false)
	c4, _ := w2.ChangesSince(c2.Cursor, 0)
	if len(c4.Changes) != 1 || c4.Changes[0].N <= mustN(t, c2.Cursor) {
		t.Fatalf("monotonic: %+v", c4)
	}
	// RFC3339: future time → empty; past → everything
	if f, _ := w2.ChangesSince(time.Now().Add(time.Hour).Format(time.RFC3339), 0); len(f.Changes) != 0 {
		t.Fatal("future time")
	}
	if p, _ := w2.ChangesSince(time.Now().Add(-time.Hour).Format(time.RFC3339), 0); len(p.Changes) != len(c0.Changes)+len(c2.Changes)+1 {
		t.Fatalf("past time: %d", len(p.Changes))
	}
	if _, err := w2.ChangesSince("ayer", 0); err == nil {
		t.Fatal("bad cursor must fail")
	}
}

func mustN(t *testing.T, s string) int64 {
	var n int64
	for _, c := range s {
		n = n*10 + int64(c-'0')
	}
	return n
}
