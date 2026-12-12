package indice

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"paquidermus/internal/lnd"
)

func TestBlockSummaryRules(t *testing.T) {
	p := func(kv ...string) []lnd.Prop {
		var ps []lnd.Prop
		for i := 0; i+1 < len(kv); i += 2 {
			ps = append(ps, lnd.Prop{K: kv[i], V: kv[i+1]})
		}
		return ps
	}
	largo := strings.Repeat("word ", 60)
	cases := []struct {
		name, tipo, id, titulo string
		props                  []lnd.Prop
		cuerpo, want           string
	}{
		{"title+desc", "task", "t-1", "Ship pumps", p("title", "Ship pumps", "description", "Book the vessel. Then confirm the slot."), "", "Ship pumps\nBook the vessel."},
		{"body sentence", "note", "n-1", "Customs", nil, "## Context\n\nThe broker files on Monday! More text.", "Customs\nThe broker files on Monday!"},
		{"decimal is not an end", "note", "n-2", "Rate", nil, "Rate went to 3.5 percent. Next.", "Rate\nRate went to 3.5 percent."},
		{"zh punctuation", "note", "n-3", "清关", nil, "货物已到港。等待检查。", "清关\n货物已到港。"},
		{"es", "nota", "n-4", "Pago", p("descripcion", "Pagar al proveedor. Luego cerrar."), "", "Pago\nPagar al proveedor."},
		{"no title", "task", "t-9", "", nil, "", "task t-9"},
		{"title from body", "note", "", "Only line", nil, "Only line", "Only line"},
		{"facts fallback", "task", "t-2", "Pay", p("title", "Pay", "status", "open", "priority", "P1", "hidden", "no"), "", "Pay\nstatus: open · priority: P1"},
	}
	for _, c := range cases {
		if got := BlockSummary(c.tipo, c.id, c.titulo, c.props, c.cuerpo); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	got := BlockSummary("note", "x", largo, nil, strings.Repeat("长", 400))
	for _, l := range strings.Split(got, "\n") {
		if n := utf8.RuneCountInString(l); n > SummaryMaxRunes || !strings.HasSuffix(l, "…") || !utf8.ValidString(l) {
			t.Fatalf("cap: %d runes %q", n, l)
		}
	}
	if BlockSummary("note", "x", largo, nil, "a. b") != BlockSummary("note", "x", largo, nil, "a. b") {
		t.Fatal("not deterministic")
	}
}

const docResumen = "# Shipping plan\n// profile: lnd-1.1 · id: plan\n\nIntro paragraph.\n\n@task t-a\ntitle: Book vessel\ndescription: Reserve space on the next sailing. Confirm by mail.\n@@\n\n@task t-b\ntitle: Pay forwarder\nstatus: open\n@@\n\n@note t-h\ntitle: Quiet margin\nhidden: yes\ndescription: Margin is twelve percent.\n@@\n"

func TestSummariesAndContext(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "plan.lnd", docResumen)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	mustScan(w)
	fs, err := w.Summaries(nil, true, false)
	if err != nil || len(fs) != 1 {
		t.Fatal(fs, err)
	}
	f := fs[0]
	if f.Summary != "Shipping plan\n2 blocks: task 2" || len(f.BlockSummaries) != 2 || f.BlockSummaries[0].Summary != "Book vessel\nReserve space on the next sailing." || !strings.HasPrefix(f.BlockSummaries[0].Anchor, "plan.lnd#t-a@") {
		t.Fatalf("summaries: %+v", f)
	}
	all, _ := w.Summaries([]string{"plan.lnd"}, true, true)
	if all[0].Blocks != 3 || len(all[0].BlockSummaries) != 3 {
		t.Fatalf("include hidden: %+v", all[0])
	}

	full, err := w.ContextWith(context.Background(), nil, "vessel forwarder margin", 2000, true, ReadOpts{}, false)
	if err != nil {
		t.Fatal(err)
	}
	r, err := w.ContextWith(context.Background(), nil, "vessel forwarder margin", 2000, true, ReadOpts{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Summaries || len(r.Blocks) != len(full.Blocks) || len(r.Blocks) == 0 || r.Used >= full.Used || len(r.Files) != 1 || r.Files[0].Path != "plan.lnd" {
		t.Fatalf("summaries context: %+v (full used %d)", r, full.Used)
	}
	for _, b := range r.Blocks {
		if strings.Contains(b.Content, "@task") || strings.Contains(b.Content, "Margin") || strings.Count(b.Content, "\n") > 1 {
			t.Fatalf("block content is not a summary: %q", b.Content)
		}
	}
	// Budget: a tiny budget keeps what fits and never goes over.
	small, _ := w.ContextWith(context.Background(), nil, "vessel forwarder", 30, true, ReadOpts{}, true)
	if small.Used > 30 || len(small.Blocks) == 0 {
		t.Fatalf("budget: %+v", small)
	}
	h, _ := w.ContextWith(context.Background(), nil, "margin", 2000, true, ReadOpts{IncludeHidden: true}, true)
	if len(h.Blocks) == 0 || !strings.Contains(h.Blocks[0].Content, "Margin is twelve percent.") {
		t.Fatalf("include hidden: %+v", h)
	}
}

func TestSummariesRedacted(t *testing.T) {
	mail := "jane.doe" + "@" + "example.test"
	raiz := t.TempDir()
	escribir(t, raiz, "c.lnd", "# C\n// profile: lnd-1.1 · id: c\n\n@note c-1\ntitle: Contact\ndescription: Write to "+mail+" today.\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	configurarDefensa(t, w, "redact", "")
	mustScan(w)
	fs, _ := w.Summaries(nil, true, false)
	r, _ := w.ContextWith(context.Background(), nil, "contact", 2000, true, ReadOpts{}, true)
	for _, s := range []string{fs[0].BlockSummaries[0].Summary, r.Blocks[0].Content} {
		if strings.Contains(s, mail) || !strings.Contains(s, "[REDACTED:email]") {
			t.Fatalf("not redacted: %q", s)
		}
	}
}
