package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paquidermus/internal/indice"
)

var actualizar = flag.Bool("update", false, "rewrite testdata golden files")

const fuenteObjetivo = "# Target\n\n@task t-1\ntitle: One\n@@\n\n@task t-3\ntitle: Three\n@@\n\n@note n-1\ntitle: Old note\n@@\n"

// wsCitas: target.lnd plus notes.lnd citing it in all four states (ok, stale, missing,
// missing with tombstone, invalid), plus empty.lnd without citations.
func wsCitas(t *testing.T) (*indice.Workspace, string) {
	t.Helper()
	raiz := t.TempDir()
	esc := func(ruta, txt string) {
		p := filepath.Join(raiz, filepath.FromSlash(ruta))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(txt), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	esc("docs/target.lnd", fuenteObjetivo)
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	w.Scan(".", false)
	ancla := func(id string) string { rs, _ := w.Get(id); return rs[0].Anchor }
	a1, a3, an := ancla("t-1"), ancla("t-3"), ancla("n-1")
	esc("docs/notes.lnd", "# Notes\n\n@note c-1\ntitle: Citations\nsource: "+a1+"\n\nSee `"+a3+"` and ("+an+").\nGone: docs/target.lnd#t-9@0123456789ab · bad: docs/target.lnd#t-1@abc123.\n@@\n")
	esc("empty.lnd", "# Empty\n\n@note e-1\ntitle: No citations, just an e@mail and #tag@cafe\n@@\n")
	time.Sleep(10 * time.Millisecond)
	esc("docs/target.lnd", strings.Replace(strings.Replace(fuenteObjetivo, "Three", "Three (edited)", 1),
		"@note n-1\ntitle: Old note\n@@", "@tumba n-1\nhash: "+an[len(an)-12:]+"\nmotivo: merged\n@@", 1))
	w.Scan(".", false)
	return w, raiz
}

func correr(w *indice.Workspace, paths []string, o exportOpts) (int, string, string) {
	var out, errs bytes.Buffer
	c := exportCitations(w, paths, o, &out, &errs)
	return c, out.String(), errs.String()
}

func huellas(t *testing.T, raiz string) map[string]string {
	m := map[string]string{}
	filepath.Walk(raiz, func(p string, i os.FileInfo, _ error) error {
		if strings.HasSuffix(p, ".lnd") {
			b, _ := os.ReadFile(p)
			m[p] = string(b) + i.ModTime().String()
		}
		return nil
	})
	return m
}

func TestExportCitations(t *testing.T) {
	w, raiz := wsCitas(t)
	antes := huellas(t, raiz)
	if c, _, errs := correr(w, nil, exportOpts{}); c != 0 {
		t.Fatalf("export: %d %s", c, errs)
	}
	side := filepath.Join(raiz, "docs", "notes.citations.json")
	b1, err := os.ReadFile(side)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"empty.citations.json", "docs/target.citations.json"} {
		if _, err := os.Stat(filepath.Join(raiz, p)); err == nil {
			t.Fatalf("%s: a file without citations gets no sidecar", p)
		}
	}
	if strings.Contains(string(b1), raiz) || strings.Contains(string(b1), "/tmp") {
		t.Fatal("absolute path in sidecar")
	}

	// golden (generator normalized so a release bump does not break it)
	norm := bytes.Replace(b1, []byte(`"paquidermus `+indice.Version+`"`), []byte(`"paquidermus VERSION"`), 1)
	gold := filepath.Join("testdata", "notes.citations.golden.json")
	if *actualizar {
		os.WriteFile(gold, norm, 0o644)
	}
	if g, _ := os.ReadFile(gold); !bytes.Equal(g, norm) {
		t.Fatalf("golden differs (go test -run TestExportCitations -update):\n%s", norm)
	}

	var env struct {
		Citations []json.RawMessage
		Positions []indice.CitationPos
	}
	json.Unmarshal(b1, &env)
	var f indice.CitationsFile
	json.Unmarshal(b1, &f)
	if f.Source != "docs/notes.lnd" || len(f.Citations) != 5 || len(env.Positions) != 5 || f.AsOf != "" {
		t.Fatalf("envelope: %+v", f)
	}
	// each state, in file order
	want := []string{"ok", "stale", "missing", "missing", "invalid"}
	for i, c := range f.Citations {
		if c.Status != want[i] {
			t.Fatalf("citation %d: %s, want %s", i, c.Status, want[i])
		}
	}
	if f.Citations[1].CurrentAnchor == "" || f.Citations[1].CurrentAnchor == f.Citations[1].Anchor ||
		f.Citations[2].Tombstone == nil || f.Citations[2].Tombstone.Cambio != indice.ChangeTombstone || f.Citations[3].Tombstone != nil {
		t.Fatalf("current_anchor / tombstone: %+v", f.Citations)
	}

	// shape parity: each entry is byte for byte what resolve --json prints for that anchor
	anclas := []string{}
	for _, c := range f.Citations {
		anclas = append(anclas, c.Anchor)
	}
	var r bytes.Buffer
	codificarJSON(&r, w.ResolveAll(anclas))
	var resolve []json.RawMessage
	json.Unmarshal(r.Bytes(), &resolve)
	for i := range resolve {
		var x, y bytes.Buffer
		json.Compact(&x, resolve[i])
		json.Compact(&y, env.Citations[i])
		if x.String() != y.String() {
			t.Fatalf("entry %d differs from resolve --json:\n%s\n%s", i, x.String(), y.String())
		}
	}

	// deterministic: re-run is byte-identical and leaves the sidecar alone
	st1, _ := os.Stat(side)
	time.Sleep(10 * time.Millisecond)
	if c, _, errs := correr(w, nil, exportOpts{}); c != 0 || !strings.Contains(errs, "unchanged") {
		t.Fatalf("re-run: %d %s", c, errs)
	}
	b2, _ := os.ReadFile(side)
	st2, _ := os.Stat(side)
	if !bytes.Equal(b1, b2) || !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("re-run not byte-identical")
	}
	for p, h := range huellas(t, raiz) {
		if antes[p] != h {
			t.Fatalf("%s was modified", p)
		}
	}

	// --check: nothing written, resolve exit codes
	os.Remove(side)
	if c, out, _ := correr(w, nil, exportOpts{check: true}); c != 5 || !strings.Contains(out, "stale   docs/notes.lnd:7:6 ") || strings.Contains(out, "ok ") {
		t.Fatalf("--check: %d %q", c, out)
	}
	if _, err := os.Stat(side); err == nil {
		t.Fatal("--check wrote a sidecar")
	}

	// --stdout: JSON array of envelopes; --as-of stamps as_of
	c, out, _ := correr(w, nil, exportOpts{stdout: true, asOf: "2026-11-13"})
	var arr []indice.CitationsFile
	if c != 0 || json.Unmarshal([]byte(out), &arr) != nil || len(arr) != 1 || arr[0].AsOf != "2026-11-13" {
		t.Fatalf("--stdout: %d %s", c, out)
	}
	if c, _, _ := correr(w, nil, exportOpts{stdout: true, asOf: "13/11"}); c != 1 {
		t.Fatal("bad --as-of accepted")
	}

	// --out: one source only, never a .lnd
	dst := filepath.Join(t.TempDir(), "x.json")
	if c, _, _ := correr(w, []string{filepath.Join(raiz, "docs", "notes.lnd")}, exportOpts{out: dst}); c != 0 {
		t.Fatal("--out")
	}
	if b, _ := os.ReadFile(dst); !bytes.Equal(b, b1) {
		t.Fatal("--out content differs from the sidecar")
	}
	if c, _, _ := correr(w, nil, exportOpts{out: dst}); c != 1 {
		t.Fatal("--out with several sources")
	}
	if c, _, _ := correr(w, []string{filepath.Join(raiz, "docs", "notes.lnd")}, exportOpts{out: filepath.Join(raiz, "y.lnd")}); c != 1 {
		t.Fatal("--out to a .lnd")
	}

	// resolve --all alias: text and JSON, resolve exit code
	if c, out, _ := correr(w, []string{filepath.Join(raiz, "docs")}, exportOpts{all: true}); c != 5 || strings.Count(out, "\n") != 5 || !strings.HasPrefix(out, "ok      docs/notes.lnd:5:9 ") {
		t.Fatalf("resolve --all: %d %q", c, out)
	}
	if c, out, _ := correr(w, nil, exportOpts{all: true, json: true}); c != 5 || !strings.HasPrefix(out, "[") {
		t.Fatalf("resolve --all --json: %d %q", c, out)
	}
}

// Only «invalid» → 1; all ok → 0; a sidecar left over after the citations go is removed.
func TestExportCitationsExitAndCleanup(t *testing.T) {
	w, raiz := wsCitas(t)
	rs, _ := w.Get("t-1")
	p := filepath.Join(raiz, "solo.lnd")
	os.WriteFile(p, []byte("# S\n\n@note s-1\nsource: "+rs[0].Anchor+"\n@@\n"), 0o644)
	w.Scan(".", false)
	if c, _, _ := correr(w, []string{p}, exportOpts{check: true}); c != 0 {
		t.Fatalf("all ok: %d", c)
	}
	if c, _, _ := correr(w, []string{p}, exportOpts{}); c != 0 {
		t.Fatal("export")
	}
	side := filepath.Join(raiz, "solo.citations.json")
	if _, err := os.Stat(side); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(p, []byte("# S\n\n@note s-1\nsource: docs/target.lnd#t-1@zz\nother: docs/target.lnd#~x@0123456789ab\n@@\n"), 0o644)
	w.Scan(".", false)
	if c, out, _ := correr(w, []string{p}, exportOpts{check: true}); c != 1 || !strings.Contains(out, "invalid") {
		t.Fatalf("only invalid: %d %q", c, out)
	}
	os.WriteFile(p, []byte("# S\n\n@note s-1\ntitle: none\n@@\n"), 0o644)
	w.Scan(".", false)
	if c, _, errs := correr(w, []string{p}, exportOpts{}); c != 0 || !strings.Contains(errs, "removed") {
		t.Fatalf("cleanup: %d %s", c, errs)
	}
	if _, err := os.Stat(side); err == nil {
		t.Fatal("stale sidecar kept")
	}
	if c, _, _ := correr(w, []string{filepath.Join(t.TempDir(), "x.lnd")}, exportOpts{}); c != 1 {
		t.Fatal("outside the workspace accepted")
	}
}
