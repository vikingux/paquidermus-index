package indice

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"paquidermus/esquema"
	"paquidermus/internal/lnd"
)

const loteRename = "# changes\n\n@schema-change r1\nop: rename\npack: logistics\ntarget: shipment\nnew: consignment\nstatus: approved\n@@\n\n" +
	"@schema-change r2\nop: retire\npack: logistics\ntarget: incoterm\nstatus: proposed\n@@\n"

func leer(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestImpactAndApply(t *testing.T) {
	raiz, w := conLogistics(t)
	r := w.Resolve("shipments.lnd#shp-001@000000000000", false)
	cita := r.CurrentAnchor
	escribir(t, raiz, "notes.lnd", "# notes\n\n// profile: lnd-1.1 · id: notes · suggested_views: web, tablero\n\n---\n\n@note n-1\nsee "+cita+" and @(shp-003)\n@@\n")
	mustScan(w)

	im, err := w.Impact(loteRename)
	if err != nil {
		t.Fatal(err)
	}
	if len(im.Changes) != 2 {
		t.Fatalf("changes: %+v", im.Changes)
	}
	c := im.Changes[0]
	var ids []string
	for _, b := range c.Blocks {
		ids = append(ids, b.ID)
	}
	slices.Sort(ids)
	if strings.Join(ids, ",") != "shp-001,shp-002,shp-003" || !slices.Equal(c.Packs, []string{"logistics"}) {
		t.Fatalf("blocks %v packs %v", ids, c.Packs)
	}
	if len(c.Citations) != 1 || c.Citations[0].Anchor != cita || !c.Citations[0].StaleOnMigrate || c.Citations[0].File != "notes.lnd" {
		t.Fatalf("citations: %+v", c.Citations)
	}
	inc := im.Changes[1]
	if len(inc.Citations) != 0 || len(inc.Blocks) == 0 || !strings.Contains(inc.Effect, "LND-CHG-102") {
		t.Fatalf("incoterm impact: %+v", inc)
	}

	antes := leer(t, filepath.Join(raiz, "shipments.lnd"))
	dry, err := ApplyChanges(raiz, loteRename, ApplyOptions{Dry: true, Now: time.Now()})
	if err != nil || dry.Errores() || len(dry.Written) != 0 || !slices.Equal(dry.Changed, []string{"logistics"}) {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if len(dry.FmtMigrate) != 2 { // @shipment shp-001, shp-002 (@embarque already migrates to the canonical)
		t.Fatalf("fmt migrate: %+v", dry.FmtMigrate)
	}
	rep, err := ApplyChanges(raiz, loteRename, ApplyOptions{Now: time.Now()})
	if err != nil || rep.Errores() || len(rep.Written) != 2 {
		t.Fatalf("apply: %+v %v", rep, err)
	}
	if leer(t, filepath.Join(raiz, "shipments.lnd")) != antes {
		t.Fatal("apply rewrote a user file")
	}
	w2, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Cerrar()
	if p := packDe(w2, "logistics"); p == nil || p.Lock != LockOK || !p.Validable {
		t.Fatalf("pack after apply: %+v", w2.Packs)
	}
	if tp, _ := tipoFamilia(t, w2, "shp-001"); tp != "consignment" {
		t.Fatalf("shp-001 type %s", tp)
	}
	ds, _ := w2.SchemaDiags()
	n101 := 0
	for _, d := range ds {
		if d.Code == esquema.DiagObsoleto {
			n101++
		}
	}
	if n101 != 2 {
		t.Fatalf("LND-CHG-101 on @shipment blocks: %d (%+v)", n101, ds)
	}
	if r := w2.Resolve(cita, false); r.Status != AnchorOK {
		t.Fatalf("apply made a citation stale: %+v", r)
	}
	// idempotent
	lock := leer(t, filepath.Join(raiz, Dir, PacksDir, LockPack))
	again, err := ApplyChanges(raiz, loteRename, ApplyOptions{Now: time.Now()})
	if err != nil || len(again.Changed) != 0 || len(again.Written) != 0 || leer(t, filepath.Join(raiz, Dir, PacksDir, LockPack)) != lock {
		t.Fatalf("second apply: %+v %v", again, err)
	}
}

func TestApplyRefusesUnverifiedPack(t *testing.T) {
	raiz, _ := conLogistics(t)
	p := filepath.Join(raiz, Dir, PacksDir, "logistics.lnd")
	os.WriteFile(p, []byte(leer(t, p)+"\n// local edit\n"), 0o644)
	rep, err := ApplyChanges(raiz, loteRename, ApplyOptions{Now: time.Now()})
	if err != nil || !rep.Errores() || len(rep.Written) != 0 {
		t.Fatalf("unverified pack: %+v %v", rep, err)
	}
	var codes []string
	for _, d := range rep.Diags {
		codes = append(codes, d.Code)
	}
	if !slices.Contains(codes, esquema.ChgLock) {
		t.Fatalf("codes %v", codes)
	}
}

// retire without replacement of a name in use needs --force (decision q-retire-en-uso); apply
// records today's uses as the tombstone's baseline, so «schema check --strict» tells old uses
// from new ones by content: a rebuilt index (scan --fresh, a clone) keeps old uses old (QA b03).
func TestNewRetiredUses(t *testing.T) {
	raiz, w := conLogistics(t)
	lote := "@schema-change x1\nop: retire\npack: logistics\ntarget: incoterm\nstatus: approved\n@@\n"
	rep, err := ApplyChanges(raiz, lote, ApplyOptions{Now: time.Now()})
	if err != nil || !rep.Errores() || len(rep.Written) != 0 || !strings.Contains(fmt.Sprint(rep.Diags), esquema.ChgEnUso) {
		t.Fatalf("in use without --force: %+v %v", rep.Diags, err)
	}
	if rep, err = ApplyChanges(raiz, lote, ApplyOptions{Now: time.Now(), Force: true}); err != nil || rep.Errores() {
		t.Fatalf("apply --force: %+v %v", rep, err)
	}
	if src := rep.Packs["logistics"]; !regexp.MustCompile(`(?m)^baseline: [^#\n]+\.lnd#[0-9a-f]{12}`).MatchString(src) {
		t.Fatalf("no baseline in the tombstone:\n%s", src)
	}
	w.Cerrar()
	for _, fresh := range []bool{false, true} {
		w2, err := Abrir(raiz)
		if err != nil {
			t.Fatal(err)
		}
		w2.Ahora = func() time.Time { return time.Now().Add(2 * time.Hour) }
		w2.Scan(".", fresh)
		if nu, err := w2.NewRetiredUses(); err != nil || len(nu) != 0 {
			t.Fatalf("fresh=%v: old uses are not new: %+v %v", fresh, nu, err)
		}
		w2.Cerrar()
	}
	w2, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Cerrar()
	escribir(t, raiz, "new.lnd", "# n\n\n@incoterm inc-9\ncode: FOB\n@@\n")
	mustScan(w2)
	nu, err := w2.NewRetiredUses()
	if err != nil || len(nu) != 1 || nu[0].ID != "inc-9" {
		t.Fatalf("new use: %+v %v", nu, err)
	}
}

// a use written under an older name of the retired type (rename, then retire) is matched
// against the right tombstone's baseline
func TestNewRetiredUsesAlias(t *testing.T) {
	raiz, w := conLogistics(t)
	w.Cerrar()
	lote := "@schema-change x1\nop: rename\npack: logistics\ntarget: incoterm\nnew: trade_term\nstatus: approved\n@@\n\n" +
		"@schema-change x2\nop: retire\npack: logistics\ntarget: trade_term\nstatus: approved\n@@\n"
	if rep, err := ApplyChanges(raiz, lote, ApplyOptions{Now: time.Now(), Force: true}); err != nil || rep.Errores() {
		t.Fatalf("apply: %+v %v", rep, err)
	}
	w2, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Cerrar()
	w2.Scan(".", true)
	if nu, _ := w2.NewRetiredUses(); len(nu) != 0 {
		t.Fatalf("old uses: %+v", nu)
	}
	escribir(t, raiz, "new.lnd", "# n\n\n@incoterm inc-9\ncode: FOB\n@@\n")
	mustScan(w2)
	if nu, _ := w2.NewRetiredUses(); len(nu) != 1 || nu[0].ID != "inc-9" {
		t.Fatalf("new use under the old name: %+v", nu)
	}
}

// QA b21 (owner decision): baseline entries are PATH#HASH; only an exact match is old. A copy
// of an old block in another file is new; a bare-hash entry (5bb50cf) still matches by content.
func TestBaselineRuta(t *testing.T) {
	raiz, w := conLogistics(t)
	w.Cerrar()
	lote := "@schema-change x1\nop: retire\npack: logistics\ntarget: incoterm\nstatus: approved\n@@\n"
	rep, err := ApplyChanges(raiz, lote, ApplyOptions{Now: time.Now(), Force: true})
	if err != nil || rep.Errores() {
		t.Fatalf("apply: %+v %v", rep, err)
	}
	m := regexp.MustCompile(`(?m)^baseline: ([^#\n]+)#([0-9a-f]{12})$`).FindStringSubmatch(rep.Packs["logistics"])
	if m == nil || m[1] != "shipments.lnd" {
		t.Fatalf("baseline:\n%s", rep.Packs["logistics"])
	}
	viejo := leer(t, filepath.Join(raiz, m[1]))
	i := strings.Index(viejo, "@incoterm ")
	bloque := viejo[i : i+strings.Index(viejo[i:], "@@\n")+3]
	escribir(t, raiz, "copy.lnd", "# c\n\n"+bloque)
	nuevos := func() []NewRetiredUse {
		w2, err := Abrir(raiz)
		if err != nil {
			t.Fatal(err)
		}
		defer w2.Cerrar()
		w2.Scan(".", true)
		nu, err := w2.NewRetiredUses()
		if err != nil {
			t.Fatal(err)
		}
		return nu
	}
	if nu := nuevos(); len(nu) != 1 || nu[0].File != "copy.lnd" {
		t.Fatalf("copy is a new use: %+v", nu)
	}
	// legacy tombstone line: hash only
	pk := filepath.Join(raiz, Dir, PacksDir, "logistics.lnd")
	src := strings.Replace(leer(t, pk), "baseline: "+m[1]+"#"+m[2], "baseline: "+m[2], 1)
	escribir(t, raiz, filepath.Join(Dir, PacksDir, "logistics.lnd"), src)
	if _, _, err := EscribirLock(raiz); err != nil {
		t.Fatal(err)
	}
	if nu := nuevos(); len(nu) != 0 {
		t.Fatalf("bare-hash baseline matches by content: %+v", nu)
	}
}

// QA b19, b18: --impact chains the batch in file order (retire of box reaches the blocks
// written as container after x1 renames it) and lists the keys only the retired type declared.
func TestImpactEncadena(t *testing.T) {
	_, w := conLogistics(t)
	lote := "@schema-change x1\nop: rename\npack: logistics\ntarget: container\nnew: box\n@@\n\n" +
		"@schema-change x2\nop: retire\npack: logistics\ntarget: box\nreplaced_by: shipment\n@@\n"
	rep, err := w.Impact(lote)
	if err != nil || len(rep.Changes) != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	a, b := rep.Changes[0], rep.Changes[1]
	if len(a.Blocks) == 0 || len(b.Blocks) != len(a.Blocks) {
		t.Fatalf("x1 %d blocks, x2 %d blocks", len(a.Blocks), len(b.Blocks))
	}
	if !slices.Contains(b.InheritedKeys, "number") || !strings.Contains(b.Effect, "tombstone's fields") {
		t.Fatalf("inherited keys: %v %q", b.InheritedKeys, b.Effect)
	}
}

// QA b23: a 5bb50cf tombstone (hash-only baseline) warns LND-CHG-017; apply binds the entry to
// its only file, re-locks the pack, and from then a copy in another file is a new use. With the
// copy already there the entry is ambiguous: apply leaves it and the warning stays.
func TestBaselineLegado(t *testing.T) {
	raiz, w := conLogistics(t)
	w.Cerrar()
	lote := "@schema-change x1\nop: retire\npack: logistics\ntarget: incoterm\nstatus: approved\n@@\n"
	rep, err := ApplyChanges(raiz, lote, ApplyOptions{Now: time.Now(), Force: true})
	if err != nil || rep.Errores() {
		t.Fatalf("apply: %+v %v", rep, err)
	}
	m := regexp.MustCompile(`(?m)^baseline: ([^#\n]+)#([0-9a-f]{12})$`).FindStringSubmatch(rep.Packs["logistics"])
	if m == nil {
		t.Fatalf("baseline:\n%s", rep.Packs["logistics"])
	}
	// turn it into a 5bb50cf tombstone: bare hash, pack re-locked
	pk := filepath.Join(Dir, PacksDir, "logistics.lnd")
	src := strings.Replace(leer(t, filepath.Join(raiz, pk)), m[0], "baseline: "+m[2], 1)
	src = regexp.MustCompile(`(?m)^hash: [0-9a-f]{64}$`).ReplaceAllString(src, "hash: "+lnd.HashPack(src))
	escribir(t, raiz, pk, src)
	if _, _, err := EscribirLock(raiz); err != nil {
		t.Fatal(err)
	}
	legado := func() []LegacyBaseline {
		w2, err := Abrir(raiz)
		if err != nil {
			t.Fatal(err)
		}
		defer w2.Cerrar()
		w2.Scan(".", true)
		l, err := w2.LegacyBaselines()
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := legado(); len(l) != 1 || l[0].Status != "migratable" || l[0].Code != esquema.ChgBaseLegado {
		t.Fatalf("legacy: %+v", l)
	}
	// a copy elsewhere first: ambiguous, apply does not guess
	viejo := leer(t, filepath.Join(raiz, m[1]))
	i := strings.Index(viejo, "@incoterm ")
	escribir(t, raiz, "copy.lnd", "# c\n\n"+viejo[i:i+strings.Index(viejo[i:], "@@\n")+3])
	if l := legado(); len(l) != 1 || l[0].Status != "ambiguous" || len(l[0].Files) != 2 {
		t.Fatalf("ambiguous: %+v", l)
	}
	rep, err = ApplyChanges(raiz, lote, ApplyOptions{Now: time.Now()})
	if err != nil || rep.Errores() || len(rep.Changed) != 0 || len(rep.BaselineMigrations) != 1 || rep.BaselineMigrations[0].Migrated {
		t.Fatalf("ambiguous apply: %+v %v", rep, err)
	}
	// without the copy: apply migrates, re-locks, and is idempotent
	os.Remove(filepath.Join(raiz, "copy.lnd"))
	legado()
	rep, err = ApplyChanges(raiz, lote, ApplyOptions{Now: time.Now()})
	if err != nil || rep.Errores() || !slices.Equal(rep.Changed, []string{"logistics"}) || !rep.BaselineMigrations[0].Migrated || !strings.Contains(leer(t, filepath.Join(raiz, pk)), m[0]+"\n") {
		t.Fatalf("migration: %+v %v", rep, err)
	}
	if rep, err = ApplyChanges(raiz, lote, ApplyOptions{Now: time.Now()}); err != nil || len(rep.Changed) != 0 || len(rep.BaselineMigrations) != 0 {
		t.Fatalf("second run: %+v %v", rep, err)
	}
	w3, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w3.Cerrar()
	w3.Scan(".", true)
	if p := packDe(w3, "logistics"); !p.Carga || p.Lock != LockOK {
		t.Fatalf("pack after migration: %+v", p)
	}
	if l, _ := w3.LegacyBaselines(); len(l) != 0 {
		t.Fatalf("still legacy: %+v", l)
	}
}
