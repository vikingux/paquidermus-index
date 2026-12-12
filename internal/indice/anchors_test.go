package indice

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnchorEscapingRoundTrip(t *testing.T) {
	cases := []struct{ path, id string }{
		{"docs/plan año.lnd", "t-1"},
		{"a#b@c%d.lnd", "x@y#z%w"},
		{"ñandú/日本.lnd", "~raro"},
		{"tab\there.lnd", "id con espacio"},
	}
	for _, c := range cases {
		a := MakeAnchor(c.path, c.id, 3, strings.Repeat("ab", 32))
		if strings.ContainsAny(a[:strings.LastIndex(a, "@")], " \t") || strings.Count(a, "#") != 1 || strings.Count(a, "@") != 1 {
			t.Fatalf("not canonical: %q", a)
		}
		p, err := ParseAnchor(a)
		if err != nil || p.Path != c.path || p.ID != c.id || p.Hash != "abababababab" {
			t.Fatalf("%q → %+v %v", a, p, err)
		}
	}
	if a := MakeAnchor("docs/plan año.lnd", "t-1", 0, "3f2a9c0d1e4b99"); a != "docs/plan%20año.lnd#t-1@3f2a9c0d1e4b" {
		t.Fatal(a)
	}
	if a := MakeAnchor("a.lnd", "", 4, "3f2a9c0d1e4b99"); a != "a.lnd#~4@3f2a9c0d1e4b" {
		t.Fatal(a)
	}
	for _, bad := range []string{"a.lnd#t-1", "a.lnd@abc", "a.lnd#t-1@xyz123456789", "a.lnd#t-1@3f2a9c0d1e4"} {
		if _, err := ParseAnchor(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestResolveOkStaleMissing(t *testing.T) {
	raiz := t.TempDir()
	ruta := "carpeta ñ/plan año.lnd"
	doc := "# P\n\n@tarea t-1\ntitulo: Uno\n@@\n\n@tarea t-2\ntitulo: Dos\n@@\n\n@nota n.x:1\ntitulo: id raro\n@@\n"
	escribir(t, raiz, ruta, doc)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.Scan(".", false)
	rs, _ := w.Get("t-1")
	a1 := rs[0].Anchor
	if !strings.HasPrefix(a1, "carpeta%20ñ/plan%20año.lnd#t-1@") {
		t.Fatal(a1)
	}
	rx, _ := w.Get("n.x:1")
	if r := w.Resolve(rx[0].Anchor, false); r.Status != AnchorOK {
		t.Fatalf("special id: %+v", r)
	}
	r := w.Resolve(a1, true)
	if r.Status != AnchorOK || !r.Verified || !strings.Contains(r.Block.Texto, "Uno") {
		t.Fatalf("ok: %+v", r)
	}
	// every result type carries anchors
	q, _, _ := w.Search(context.Background(), nil, Filtro{Texto: "Uno"}, true, false)
	if len(q) == 0 || q[0].Anchor != a1 {
		t.Fatalf("search anchor: %+v", q)
	}
	c, _ := w.Context(context.Background(), nil, "Uno", 500, true)
	if c.Blocks[0].Anchor != a1 {
		t.Fatal("context anchor")
	}
	a2 := w.Resolve(strings.Replace(a1, "t-1", "t-2", 1), false).CurrentAnchor
	// change t-1, delete t-2
	escribir(t, raiz, ruta, strings.Replace(strings.Replace(doc, "Uno", "Uno bis", 1), "@tarea t-2\ntitulo: Dos\n@@\n\n", "", 1))
	w.Scan(".", false)
	r = w.Resolve(a1, true)
	if r.Status != AnchorStale || r.Verified || r.Warning != "anchor-stale" || r.CurrentAnchor == a1 || !strings.Contains(r.Block.Texto, "bis") {
		t.Fatalf("stale: %+v", r)
	}
	r = w.Resolve(a2, false)
	if r.Status != AnchorMissing || r.Tombstone == nil || r.Tombstone.Cambio != ChangeDeleted {
		t.Fatalf("missing: %+v", r)
	}
	ch, _ := w.ChangesSince("", 0)
	for _, x := range ch.Changes {
		if x.Cambio == ChangeChanged && x.Anchor != r2(w, "t-1") {
			t.Fatalf("changes anchor: %+v", x)
		}
	}
	// whole file deleted
	os.Remove(filepath.Join(raiz, filepath.FromSlash(ruta)))
	w.Scan(".", false)
	all := w.ResolveAll([]string{a1, "nope", r.CurrentAnchor})
	if all[0].Status != AnchorMissing || all[0].Tombstone == nil || all[0].Tombstone.Cambio != ChangeFileDeleted || all[1].Status != AnchorInvalid || len(all) != 3 {
		t.Fatalf("batch: %+v", all)
	}
}

func r2(w *Workspace, id string) string { rs, _ := w.Get(id); return rs[0].Anchor }

func TestRelAnchors(t *testing.T) {
	w := wsCtx(t)
	es, _ := w.Rels("t-2")
	got := 0
	for _, e := range es {
		if e.Anchor != "" {
			if r := w.Resolve(e.Anchor, false); r.Status != AnchorOK {
				t.Fatalf("%+v", r)
			}
			got++
		}
	}
	if got == 0 {
		t.Fatal("no rel anchors")
	}
}
