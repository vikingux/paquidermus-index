package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"paquidermus/internal/indice"
	"paquidermus/internal/lnd"
)

// C6 (ROADMAP t-cases): a workspace mixing en, es and zh. The forwarder writes in English, the
// importer with Spanish names and values, the supplier with Chinese content. zh *names* stay
// draft (pending-eval, not loaded by the reader), so the zh file uses canonical names.
// Synthetic data. c6Canon is the canonical (en names) form of each file; c6Mixed what each
// party writes.
var c6Canon = map[string]string{
	"en/plan.lnd": "# Shipment plan\n// profile: lnd-1.1 · id: plan-en\n\n// forwarder notes stay as written\n@task t-en-1\ntitle: Book vessel for pumps\nstatus: open\nowner: forwarder\ndepends_on: t-en-2\ndate: 2026-10-01\n@@\n\n@task t-en-2\ntitle: Confirm container\nstatus: done\n@@\n\n@decision d-en-1\ntitle: Ship by sea\nstatus: decided\nsource: @(t-en-1)\n\nSea freight is cheaper. Air is faster.\n// keep this comment\n@@\n",
	"es/plan.lnd": "# Plan de embarque\n// profile: lnd-1.1 · id: plan-es\n\n// notas de la importadora, tal cual\n@task t-es-1\ntitle: Reservar buque para las bombas\nstatus: open\nowner: importadora\ndepends_on: t-es-2\ndate: 2026-10-01\n@@\n\n@task t-es-2\ntitle: Confirmar contenedor\nstatus: done\n@@\n\n@decision d-es-1\ntitle: Enviar por mar\nstatus: decided\nsource: @(t-es-1)\n\nEl flete marítimo es más barato. El aéreo es más rápido.\n// conservar este comentario\n@@\n",
	"zh/plan.lnd": "# 发货计划\n// profile: lnd-1.1 · id: plan-zh\n\n// 供应商备注，保持原样\n@task t-zh-1\ntitle: 为离心泵预订船位\nstatus: open\nowner: 供应商\ndepends_on: t-zh-2\ndate: 2026-10-01\n@@\n\n@task t-zh-2\ntitle: 确认集装箱\nstatus: done\n@@\n\n@decision d-zh-1\ntitle: 走海运\nstatus: decided\nsource: @(t-zh-1)\n\n海运更便宜。空运更快。\n// 保留此注释\n@@\n",
}

var c6Mixed = map[string]string{
	"en/plan.lnd": c6Canon["en/plan.lnd"],
	"es/plan.lnd": "# Plan de embarque\n// perfil: lnd-1.1 · id: plan-es\n\n// notas de la importadora, tal cual\n@tarea t-es-1\ntitulo: Reservar buque para las bombas\nestado: open\nresponsable: importadora\ndepende: t-es-2\nfecha: 2026-10-01\n@@\n\n@tarea t-es-2\ntitulo: Confirmar contenedor\nestado: done\n@@\n\n@decision d-es-1\ntitulo: Enviar por mar\nestado: decided\nfuente: @(t-es-1)\n\nEl flete marítimo es más barato. El aéreo es más rápido.\n// conservar este comentario\n@@\n",
	"zh/plan.lnd": c6Canon["zh/plan.lnd"],
}

func c6WS(t *testing.T, files map[string]string) (*indice.Workspace, string) {
	t.Helper()
	raiz := t.TempDir()
	for r, s := range files {
		p := filepath.Join(raiz, filepath.FromSlash(r))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	return w, raiz
}

// c6Vista: what the index holds, minus the spelling of names: per block path, position, id,
// canonical type, canonical props with values, body; plus relations and counts by type.
func c6Vista(t *testing.T, w *indice.Workspace) (bloques []string, rels []string, tipos map[string]int) {
	t.Helper()
	rows, err := w.DB.Query("SELECT ruta, ord, coalesce(id,''), tipo, props, coalesce(cuerpo,'') FROM bloque ORDER BY ruta, ord")
	if err != nil {
		t.Fatal(err)
	}
	tipos = map[string]int{}
	for rows.Next() {
		var ruta, id, tipo, pj, cuerpo string
		var ord int
		rows.Scan(&ruta, &ord, &id, &tipo, &pj, &cuerpo)
		var ps []lnd.Prop
		json.Unmarshal([]byte(pj), &ps)
		var kv []string
		for _, p := range ps {
			kv = append(kv, lnd.CampoCanon(p.K)+"="+p.V)
		}
		bloques = append(bloques, fmt.Sprintf("%s|%d|%s|%s|%s|%q", ruta, ord, id, tipo, strings.Join(kv, ";"), cuerpo))
		tipos[tipo]++
	}
	rows.Close()
	rr, err := w.DB.Query("SELECT b.ruta, coalesce(b.id,''), r.campo, r.tipo, r.destino FROM rel r JOIN bloque b ON b.n = r.n")
	if err != nil {
		t.Fatal(err)
	}
	for rr.Next() {
		var a, b, c, d, e string
		rr.Scan(&a, &b, &c, &d, &e)
		rels = append(rels, strings.Join([]string{a, b, lnd.CampoCanon(c), d, e}, "|"))
	}
	rr.Close()
	sort.Strings(rels)
	return
}

func TestC6MultilingualRoundTrip(t *testing.T) {
	wEN, _ := c6WS(t, c6Canon)
	wMix, raiz := c6WS(t, c6Mixed)
	// Step 1: the mixed workspace reads exactly like the English-only one.
	b1, r1, t1 := c6Vista(t, wEN)
	b2, r2, t2 := c6Vista(t, wMix)
	if strings.Join(b1, "\n") != strings.Join(b2, "\n") || strings.Join(r1, "\n") != strings.Join(r2, "\n") || fmt.Sprint(t1) != fmt.Sprint(t2) {
		t.Fatalf("step 1: mixed differs from English-only\n%s\n---\n%s\nrels %v / %v\ntypes %v / %v", strings.Join(b1, "\n"), strings.Join(b2, "\n"), r1, r2, t1, t2)
	}
	if t1["task"] != 6 || t1["decision"] != 3 || len(r1) != 6 {
		t.Fatalf("step 1: counts %v rels %v", t1, r1)
	}
	// Every language has the same counts by type.
	for _, l := range []string{"en/", "es/", "zh/"} {
		n := 0
		for _, b := range b2 {
			if strings.HasPrefix(b, l) {
				n++
			}
		}
		if n != len(b2)/3 {
			t.Fatalf("step 1: %s has %d of %d blocks", l, n, len(b2))
		}
	}
	// Anchors before formatting, for step 4.
	antes := map[string]string{}
	for _, id := range []string{"t-en-1", "t-es-1", "t-zh-1"} {
		rs, _ := wMix.Get(id)
		antes[id] = rs[0].Anchor
	}
	// Step 2: fmt --canonical --write every file, scan --fresh: same blocks, ids and values,
	// and each file is byte-identical to its canonical form (comments, order, values kept).
	var files []string
	for r := range c6Mixed {
		files = append(files, filepath.Join(raiz, filepath.FromSlash(r)))
	}
	sort.Strings(files)
	var o, e bytes.Buffer
	if c := fmtCanonical(files, true, false, true, &o, &e); c != 0 {
		t.Fatalf("step 2: fmt exit %d %s", c, e.String())
	}
	for r, want := range c6Canon {
		if got := mustRead(t, raiz, r); got != want {
			t.Fatalf("step 2: %s not canonical:\n%s", r, got)
		}
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := wMix.Scan(".", true); err != nil {
		t.Fatal(err)
	}
	b3, r3, t3 := c6Vista(t, wMix)
	if strings.Join(b3, "\n") != strings.Join(b2, "\n") || strings.Join(r3, "\n") != strings.Join(r2, "\n") || fmt.Sprint(t3) != fmt.Sprint(t2) {
		t.Fatalf("step 2: index changed after fmt\n%s\n---\n%s", strings.Join(b2, "\n"), strings.Join(b3, "\n"))
	}
	// Step 3: canonical → es → canonical is byte-identical, for the three languages.
	for r, c := range c6Canon {
		es, _, err := lnd.Rewrite(c, lnd.IdiomaES)
		if err != nil {
			t.Fatal(err)
		}
		back, _, err := lnd.Rewrite(es, lnd.IdiomaEN)
		if err != nil || back != c {
			t.Fatalf("step 3: %s round trip differs: %v\n%s", r, err, back)
		}
		if r == "es/plan.lnd" && es != c6Mixed[r] {
			t.Fatalf("step 3: es rendering differs from what the importer wrote:\n%s", es)
		}
	}
	// Step 4: citations of reformatted blocks. The anchor hash covers the block text as
	// written, so renamed keys make anchors of the es file stale; untouched files stay ok.
	// resolve gives the current anchor and it verifies.
	for id, an := range antes {
		r := wMix.Resolve(an, false)
		want := indice.AnchorOK
		if id == "t-es-1" {
			want = indice.AnchorStale
		}
		if r.Status != want {
			t.Fatalf("step 4: %s %s, want %s", an, r.Status, want)
		}
		if r.Status == indice.AnchorStale {
			if rr := wMix.Resolve(r.CurrentAnchor, false); rr.Status != indice.AnchorOK {
				t.Fatalf("step 4: re-cite %s: %s", r.CurrentAnchor, rr.Status)
			}
		}
	}
}

// Draft zh names (pending-eval) are not loaded: fmt leaves such a file byte for byte, so no
// content is lost, but its blocks are not counted as the canonical type until the names pass.
func TestC6DraftZHNames(t *testing.T) {
	src := "# 计划\n// profile: lnd-1.1\n\n@任务 t-1\n标题: 离心泵\n状态: open\n@@\n"
	got, _, err := lnd.Rewrite(src, lnd.IdiomaEN)
	if err != nil || got != src {
		t.Fatalf("draft zh: %v %q", err, got)
	}
	if lnd.TipoCanon("任务") == "task" {
		t.Fatal("zh names are loaded: update C6 (zh aliases are no longer draft)")
	}
}
