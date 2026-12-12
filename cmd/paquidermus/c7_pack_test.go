package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paquidermus/esquema"
	"paquidermus/internal/indice"
	"paquidermus/internal/lnd"
)

// C7 (ROADMAP t-cases): raise logistics@0.1.0 to a test 0.2.0 that adds a field (bl_number),
// renames one (eta_original → eta_initial, old name kept as alias) and closes a set (regime),
// without breaking files written for 0.1.0. Synthetic data (internal/indice/testdata/logistics).
const c7Viejo = "# Old shipment\n// profile: lnd-1.1 · scope: demo/logistics · id: old\n\n@shipment shp-old\ntitle: Valves, Port A to Port B\norigin: Port A\ndestination: Port B\netd: 2026-09-01\neta: 2026-10-05\neta_original: 2026-10-01\n@@\n\n@embarque shp-viejo\ntitulo: Repuestos\norigen: Puerto A\ndestino: Puerto B\neta_inicial: 2026-10-02\n@@\n"

func c7Pack020(t *testing.T) string {
	t.Helper()
	p, ok := esquema.PackIncluidoPor("logistics")
	if !ok {
		t.Fatal("no logistics pack")
	}
	s := p.Source
	rep := func(old, nuevo string) {
		if !strings.Contains(s, old) {
			t.Fatalf("pack 0.1.0 changed: %q not found", old)
		}
		s = strings.Replace(s, old, nuevo, 1)
	}
	rep("version: 0.1.0\n", "version: 0.2.0\n")
	rep("eta, eta_original, ata,", "eta, eta_initial, ata, bl_number,")
	rep("@field eta_original\nname: eta_original\nalias: eta_inicial\n@@", "@field eta_initial\nname: eta_initial\nalias: eta_original\nalias: eta_inicial\n@@\n\n@field bl_number\nname: bl_number\nalias: numero_bl\n@@")
	rep("@field regime\nname: regime\nalias: regimen\n@@", "@field regime\nname: regime\nalias: regimen\nclosed: yes\nvalue: import | importacion | importación\nvalue: export | exportacion | exportación\nvalue: transit | transito | tránsito\n@@")
	h := lnd.HashPack(s)
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		if strings.HasPrefix(l, "hash:") {
			ls[i] = "hash: " + h
		}
	}
	return strings.Join(ls, "\n")
}

func TestC7PackUpgrade(t *testing.T) {
	raiz := t.TempDir()
	td := filepath.Join("..", "..", "internal", "indice", "testdata", "logistics")
	ents, err := os.ReadDir(td)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		b, _ := os.ReadFile(filepath.Join(td, e.Name()))
		os.WriteFile(filepath.Join(raiz, e.Name()), b, 0o644)
	}
	os.WriteFile(filepath.Join(raiz, "old.lnd"), []byte(c7Viejo), 0o644)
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
	packF := filepath.Join(raiz, indice.Dir, indice.PacksDir, "logistics.lnd")
	v010, _ := os.ReadFile(packF)
	huella := func() map[string]string {
		m := map[string]string{}
		for _, e := range append(ents, nil) {
			n := "old.lnd"
			if e != nil {
				n = e.Name()
			}
			m[n] = mustRead(t, raiz, n)
		}
		return m
	}
	fuentes := huella()
	type estado struct {
		pack     indice.EstadoPack
		diags    []string
		vista    string
		canonEta string // canonical name of eta_original / eta_inicial
		bloques  int
	}
	leer := func() estado {
		t.Helper()
		w, err := indice.Abrir(raiz)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Cerrar()
		if _, err := w.Scan(".", true); err != nil {
			t.Fatal(err)
		}
		var e estado
		for _, p := range w.Packs {
			if p.ID == "logistics" {
				e.pack = p
			}
		}
		ds, _ := w.SchemaDiags()
		for _, d := range ds {
			e.diags = append(e.diags, fmt.Sprintf("%s:%d %s %s", d.File, d.Line, d.Code, d.Field))
		}
		bs, _, _ := c6Vista(t, w)
		e.vista, e.bloques = strings.Join(bs, "\n"), len(bs)
		e.canonEta = w.Esq.CampoCanon("eta_original") + "," + w.Esq.CampoCanon("eta_inicial")
		return e
	}
	e0 := leer()
	if e0.pack.Version != "0.1.0" || e0.pack.Lock != indice.LockOK || !e0.pack.Validable {
		t.Fatalf("0.1.0: %+v", e0.pack)
	}

	// The change is visible: schema diff 0.1.0 → 0.2.0 reports the rename (and notes the rest).
	nuevo := c7Pack020(t)
	nf := filepath.Join(t.TempDir(), "logistics-0.2.0.lnd")
	os.WriteFile(nf, []byte(nuevo), 0o644)
	var out, errw bytes.Buffer
	if c := schemaDiff([]string{"logistics", nf}, nil, true, &out, &errw); c != 0 {
		t.Fatalf("diff: %d %s", c, errw.String())
	}
	var d esquema.ResultadoDiff
	json.Unmarshal(out.Bytes(), &d)
	renombrado := false
	for _, c := range d.Changes {
		renombrado = renombrado || c.Op == "rename" && c.Target == "eta_original" && c.New == "eta_initial"
	}
	if !renombrado {
		t.Fatalf("diff does not show the rename: %s", out.String())
	}

	// Step 3 first: 0.2.0 installed, lock still at 0.1.0 → LND-PACK-002, files still indexed.
	os.WriteFile(packF, []byte(nuevo), 0o644)
	e3 := leer()
	if e3.pack.Lock != indice.LockDistinto || e3.pack.Validable || !strings.Contains(strings.Join(e3.pack.Codigos, ","), "LND-PACK-002") || e3.bloques != e0.bloques {
		t.Fatalf("stale lock: %+v blocks %d/%d", e3.pack, e3.bloques, e0.bloques)
	}

	// Step 1: new lock; schema check on the old files: no new diagnostics.
	if _, _, err := indice.EscribirLock(raiz); err != nil {
		t.Fatal(err)
	}
	e1 := leer()
	if e1.pack.Version != "0.2.0" || e1.pack.Lock != indice.LockOK || !e1.pack.Validable {
		t.Fatalf("0.2.0: %+v", e1.pack)
	}
	viejos := map[string]bool{}
	for _, x := range e0.diags {
		viejos[x] = true
	}
	for _, x := range e1.diags {
		if !viejos[x] {
			t.Fatalf("step 1: new diagnostic on an old file: %s\nall: %v", x, e1.diags)
		}
	}
	// Step 2: the old name validates through its alias and indexes under the new one; the
	// files on disk are untouched; fmt --canonical renames only when asked.
	enOld := func(ds []string) (n int) {
		for _, x := range ds {
			if strings.HasPrefix(x, "old.lnd:") {
				n++
			}
		}
		return
	}
	if e1.canonEta != "eta_initial,eta_initial" || e0.canonEta != "eta_original,eta_original" || enOld(e1.diags) != 0 || enOld(e0.diags) != 0 {
		t.Fatalf("step 2: alias not resolved: %s / %s, diags %v", e0.canonEta, e1.canonEta, e1.diags)
	}
	for n, s := range huella() {
		if s != fuentes[n] {
			t.Fatalf("step 2: %s rewritten by scan", n)
		}
	}
	out.Reset()
	if c := fmtCanonical([]string{filepath.Join(raiz, "old.lnd")}, true, false, false, &out, &errw); c != 0 || !strings.Contains(out.String(), "eta_initial: 2026-10-01") || strings.Contains(out.String(), "eta_original") || strings.Contains(out.String(), "eta_inicial") {
		t.Fatalf("step 2: fmt --canonical: %d\n%s", c, out.String())
	}
	// The closed set is enforced on new values only: old values are its aliases.
	os.WriteFile(filepath.Join(raiz, "new.lnd"), []byte("# New\n// profile: lnd-1.1 · scope: demo/logistics\n\n@customs cus-new\nshipment: shp-001\nregime: smuggling\n@@\n"), 0o644)
	time.Sleep(10 * time.Millisecond)
	if e := leer(); !strings.Contains(strings.Join(e.diags, "\n"), "new.lnd:4") {
		t.Fatalf("closed set not enforced: %v", e.diags)
	}
	os.Remove(filepath.Join(raiz, "new.lnd"))

	// Step 4: rollback to 0.1.0 + lock: everything as at the start.
	os.WriteFile(packF, v010, 0o644)
	if _, _, err := indice.EscribirLock(raiz); err != nil {
		t.Fatal(err)
	}
	e4 := leer()
	if e4.pack.Version != "0.1.0" || e4.pack.Lock != indice.LockOK || strings.Join(e4.diags, "\n") != strings.Join(e0.diags, "\n") || e4.vista != e0.vista {
		t.Fatalf("step 4: rollback differs\npack %+v\ndiags %v / %v", e4.pack, e4.diags, e0.diags)
	}
}
