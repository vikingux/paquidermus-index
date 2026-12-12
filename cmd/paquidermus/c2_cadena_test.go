package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"paquidermus/internal/indice"
)

// C2 (ROADMAP t-cases): a four-party logistics chain. Supplier, forwarder, customs broker and
// importer each write in their own folder and cite the others with PATH#ID@HASH. Synthetic data.
var c2Base = map[string]string{
	"forwarder/shipment.lnd":  "# Shipment\n// profile: lnd-1.1 · id: fw\n\n@shipment shp-c2\ntitle: Pumps, Port A to Port B\norigin: Port A\ndestination: Port B\netd: 2026-10-08\neta: 2026-11-01\n@@\n\n@note bl-1\ntitle: Bill of lading BL-0001\n@@\n\n@milestone ms-fw\ntitle: Loaded on vessel\nshipment: shp-c2\nevent: loaded\ndate: 2026-10-10\nlocation: Port A\n@@\n",
	"supplier/invoice.lnd":    "# Invoice\n// profile: lnd-1.1 · id: sup\n\n@note inv-1\ntitle: Commercial invoice INV-0001\n@@\n\n@note pl-1\ntitle: Packing list PL-0001\n@@\n\n@milestone ms-sup\ntitle: Goods ready\nshipment: shp-c2\nevent: booked\ndate: 2026-10-01\nlocation: Warehouse C\n@@\n",
	"customs/declaration.lnd": "# Declaration\n// profile: lnd-1.1 · id: cus\n\n@customs cus-c2\ntitle: Import declaration\nshipment: shp-c2\ndeclaration: DEC-0001\ndate: 2026-11-03\n@@\n",
	"importer/payment.lnd":    "# Payment\n// profile: lnd-1.1 · id: imp\n\n@decision pay-1\ntitle: Release payment\nstatus: decided\n@@\n\n@milestone ms-imp\ntitle: Payment released\nshipment: shp-c2\nevent: paid\ndate: 2026-11-05\n@@\n",
}

// c2Citas: who cites what (file → block ids of other parties), 10 cross-folder citations.
var c2Citas = map[string][]string{
	"supplier/invoice.lnd":    {"bl-1", "ms-fw"},
	"forwarder/shipment.lnd":  {"inv-1", "pl-1"},
	"customs/declaration.lnd": {"inv-1", "pl-1", "shp-c2"},
	"importer/payment.lnd":    {"inv-1", "cus-c2", "shp-c2"},
}

func TestC2CitationChain(t *testing.T) {
	raiz := t.TempDir()
	esc := func(ruta, txt string) {
		p := filepath.Join(raiz, filepath.FromSlash(ruta))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(txt), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for r, s := range c2Base {
		esc(r, s)
	}
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	w.Cerrar()
	if _, _, err := indice.InstalarPack(raiz, "logistics"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := indice.EscribirLock(raiz); err != nil {
		t.Fatal(err)
	}
	if w, err = indice.Abrir(raiz); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	w.Scan(".", false)
	ancla := func(id string) string {
		rs, _ := w.Get(id)
		if len(rs) != 1 {
			t.Fatalf("get %s: %d", id, len(rs))
		}
		return rs[0].Anchor
	}
	// The citing note is appended after the party's own blocks, so citing does not change the
	// hash of any cited block.
	citar := func() {
		an := map[string]string{}
		for _, ids := range c2Citas {
			for _, id := range ids {
				an[id] = ancla(id)
			}
		}
		for r, ids := range c2Citas {
			var cs []string
			for _, id := range ids {
				cs = append(cs, an[id])
			}
			esc(r, c2Base[r]+"\n@note cites-"+strings.Split(r, "/")[0]+"\ntitle: Sources\n\nCites: "+strings.Join(cs, " · ")+"\n@@\n")
		}
		time.Sleep(10 * time.Millisecond)
		w.Scan(".", false)
	}
	citar()
	estados := func() (int, map[string]int, []string) {
		code, _, errs := correr(w, nil, exportOpts{check: true, json: true})
		n := map[string]int{}
		var stale []string
		fs, _ := w.IndexedLND(".")
		for _, f := range fs {
			cf, _ := w.Citations(f, "")
			for _, c := range cf.Citations {
				n[c.Status]++
				if c.Status != indice.AnchorOK {
					stale = append(stale, f+" → "+c.Anchor[:strings.Index(c.Anchor, "@")]+" "+c.Status)
				}
			}
		}
		sort.Strings(stale)
		if errs != "" && code == 0 {
			t.Logf("stderr: %s", errs)
		}
		return code, n, stale
	}
	// Step 1: all 10 citations ok, --check exits 0.
	if code, n, bad := estados(); code != 0 || n[indice.AnchorOK] != 10 || len(bad) != 0 {
		t.Fatalf("step 1: exit %d %v %v", code, n, bad)
	}
	// Step 2: the forwarder moves the ETA: exactly the two citations of shp-c2 go stale.
	src := strings.Replace(mustRead(t, raiz, "forwarder/shipment.lnd"), "eta: 2026-11-01", "eta: 2026-11-04", 1)
	esc("forwarder/shipment.lnd", src)
	time.Sleep(10 * time.Millisecond)
	w.Scan(".", false)
	code, n, bad := estados()
	want := []string{"customs/declaration.lnd → forwarder/shipment.lnd#shp-c2 stale", "importer/payment.lnd → forwarder/shipment.lnd#shp-c2 stale"}
	if code != 5 || n[indice.AnchorOK] != 8 || strings.Join(bad, "|") != strings.Join(want, "|") {
		t.Fatalf("step 2: exit %d %v\n%s", code, n, strings.Join(bad, "\n"))
	}
	// Step 3: each party re-cites with current_anchor from resolve; --check is 0 again.
	for _, f := range []string{"customs/declaration.lnd", "importer/payment.lnd"} {
		s := mustRead(t, raiz, f)
		cf, _ := w.Citations(f, "")
		for _, c := range cf.Citations {
			if c.Status == indice.AnchorStale {
				if r := w.Resolve(c.Anchor, false); r.CurrentAnchor == "" {
					t.Fatalf("no current_anchor for %s", c.Anchor)
				} else {
					s = strings.Replace(s, c.Anchor, r.CurrentAnchor, 1)
				}
			}
		}
		esc(f, s)
	}
	time.Sleep(10 * time.Millisecond)
	w.Scan(".", false)
	if code, n, bad := estados(); code != 0 || n[indice.AnchorOK] != 10 {
		t.Fatalf("step 3: exit %d %v %v", code, n, bad)
	}
	// Step 4: the shipment timeline joins the four parties in date order.
	tl, ok, err := w.Timeline("shp-c2", false)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	var fechas []string
	partes := map[string]bool{}
	for _, e := range tl.Entries {
		if e.Date == "" {
			continue
		}
		fechas = append(fechas, e.Date)
		partes[strings.Split(e.File, "/")[0]] = true
	}
	if !sort.StringsAreSorted(fechas) || len(partes) != 4 {
		t.Fatalf("step 4: dates %v parties %v", fechas, partes)
	}
	// Step 5: the supplier deletes the packing list: its citations are missing, with a
	// tombstone in changes.
	cur, _ := w.ChangesSince("", 10000)
	esc("supplier/invoice.lnd", strings.Replace(mustRead(t, raiz, "supplier/invoice.lnd"), "@note pl-1\ntitle: Packing list PL-0001\n@@\n\n", "", 1))
	time.Sleep(10 * time.Millisecond)
	w.Scan(".", false)
	code, n, bad = estados()
	if code != 5 || n[indice.AnchorMissing] != 2 || n[indice.AnchorOK] != 8 {
		t.Fatalf("step 5: exit %d %v %v", code, n, bad)
	}
	ch, _ := w.ChangesSince(cur.Cursor, 100)
	tomb := false
	for _, c := range ch.Changes {
		tomb = tomb || c.Tombstone && c.ID == "pl-1"
	}
	cf, _ := w.Citations("customs/declaration.lnd", "")
	conLapida := false
	for _, c := range cf.Citations {
		conLapida = conLapida || c.Status == indice.AnchorMissing && c.Tombstone != nil
	}
	if !tomb || !conLapida {
		t.Fatalf("step 5: tombstone in changes %v, in resolve %v", tomb, conLapida)
	}
}

func mustRead(t *testing.T, raiz, ruta string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(raiz, filepath.FromSlash(ruta)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
