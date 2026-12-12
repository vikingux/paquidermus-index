package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/esquema"
	"paquidermus/internal/indice"
)

// diff → review → apply → impact through the CLI functions, on a workspace with the
// logistics pack installed and locked.
func TestSchemaDiffApplyImpactCLI(t *testing.T) {
	raiz := t.TempDir()
	os.WriteFile(filepath.Join(raiz, "ship.lnd"), []byte("# s\n\n@shipment s-1\ncarrier: Line A\n@@\n"), 0o644)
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
	// a new pack version: shipment renamed, alias added
	p, _ := esquema.PackIncluidoPor("logistics")
	nueva := strings.Replace(p.Source, "@type shipment\nname: shipment\n", "@type shipment\nname: consignment\nalias: shipment\n", 1)
	viejoF, nuevoF := filepath.Join(raiz, "old.pack"), filepath.Join(raiz, "new.pack")
	os.WriteFile(viejoF, []byte(p.Source), 0o644)
	os.WriteFile(nuevoF, []byte(nueva), 0o644)

	var out, errw bytes.Buffer
	if code := schemaDiff([]string{"logistics", nuevoF}, nil, false, &out, &errw); code != 0 {
		t.Fatalf("diff: %d %s", code, errw.String())
	}
	lnd := out.String()
	if !strings.Contains(lnd, "@schema-change chg-") || !strings.Contains(lnd, "op: rename") || !strings.Contains(lnd, "status: proposed") {
		t.Fatalf("diff output:\n%s", lnd)
	}
	out.Reset()
	schemaDiff([]string{viejoF, nuevoF}, nil, true, &out, &errw)
	var d esquema.ResultadoDiff
	if json.Unmarshal(out.Bytes(), &d) != nil || len(d.Changes) != 1 || d.Changes[0].New != "consignment" {
		t.Fatalf("diff --json: %s", out.String())
	}
	cambios := filepath.Join(raiz, "changes.lnd")
	os.WriteFile(cambios, []byte(strings.ReplaceAll(lnd, "status: proposed", "status: approved")), 0o644)

	w, _ = indice.Abrir(raiz)
	w.Scan(".", false)
	out.Reset()
	if code := schemaImpact(w, cambios, true, false, &out, &errw); code != 0 {
		t.Fatalf("impact: %d %s", code, errw.String())
	}
	var im indice.ImpactReport
	if json.Unmarshal(out.Bytes(), &im) != nil || len(im.Changes) != 1 || len(im.Changes[0].Blocks) != 1 || im.Changes[0].Blocks[0].ID != "s-1" {
		t.Fatalf("impact --json: %s", out.String())
	}
	w.Cerrar()

	out.Reset()
	if code := schemaApply(raiz, []string{cambios}, true, false, false, &out, &errw); code != 0 || !strings.Contains(out.String(), "would write pack logistics") ||
		!strings.Contains(out.String(), "fmt --canonical would migrate ship.lnd:3") {
		t.Fatalf("dry run: %d\n%s", code, out.String())
	}
	out.Reset()
	if code := schemaApply(raiz, []string{cambios}, false, false, false, &out, &errw); code != 0 || !strings.Contains(out.String(), "written pack logistics") {
		t.Fatalf("apply: %d\n%s", code, out.String())
	}
	out.Reset()
	if code := schemaApply(raiz, []string{cambios}, false, false, false, &out, &errw); code != 0 || !strings.Contains(out.String(), "already-applied") || !strings.Contains(out.String(), "no pack changes") {
		t.Fatalf("apply again: %d\n%s", code, out.String())
	}
	// a broken change file: exit 1, nothing written
	malo := filepath.Join(raiz, "bad.lnd")
	os.WriteFile(malo, []byte("@schema-change b1\nop: explode\npack: logistics\ntarget: shipment\nstatus: approved\n@@\n"), 0o644)
	out.Reset()
	if code := schemaApply(raiz, []string{malo}, false, false, false, &out, &errw); code != 1 || !strings.Contains(out.String(), esquema.ChgOpDesconocida) {
		t.Fatalf("bad file: %d\n%s", code, out.String())
	}
	if !grave("LND-ESQ-020") || grave(esquema.DiagObsoleto) || grave(esquema.DiagRetirado) {
		t.Fatal("grave")
	}
}

func TestFmtCanonicalSchemaChangeAlias(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "c.lnd")
	os.WriteFile(f, []byte("# c\n\n@cambio-esquema c1\noperacion: rename\nobjetivo: a\nnuevo: b\nestado: propuesto\nmotivo: x\n@@\n\n@decision d1\nmotivo: y\nnuevo: z\n@@\n\n@retira r\nmotivo: w\n@@\n"), 0o644)
	var out, errw bytes.Buffer
	if code := fmtCanonical([]string{f}, true, false, false, &out, &errw); code != 0 {
		t.Fatalf("fmt: %d %s", code, errw.String())
	}
	// the Spanish schema-change keys are names only inside @schema-change (QA b11): «motivo:»
	// elsewhere, also in a @retira, stays as written
	if want := "@schema-change c1\nop: rename\ntarget: a\nnew: b\nstatus: propuesto\nreason: x\n@@\n\n@decision d1\nmotivo: y\nnuevo: z\n@@\n\n@retire r\nmotivo: w\n@@"; !strings.Contains(out.String(), want) {
		t.Fatalf("fmt --canonical:\n%s", out.String())
	}
}
