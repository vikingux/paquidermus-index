package indice

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paquidermus/internal/lnd"
)

// conHash pone en el pack su «hash:» propio (sha256 sin esa línea, 1.4 §6.1).
func conHash(src string) string {
	return strings.Replace(src, "hash: X\n", "hash: "+lnd.HashPack(src)+"\n", 1)
}

func escribirPack(t *testing.T, raiz, nombre, src string) {
	t.Helper()
	dir := filepath.Join(raiz, Dir, PacksDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, nombre), []byte(conHash(src)), 0o644); err != nil {
		t.Fatal(err)
	}
}

const packBase = `// perfil: lnd-1.4
# base
@pack base
id: base
version: 1
precedencia: 10
hash: X
@@
@tipo dictamen
nombre: dictamen
familia: base
@@
`

const packLegal = `// perfil: lnd-1.4
# legal
@pack legal
id: legal
version: 2
precedencia: 20
hash: X
@@
@tipo dictamen
nombre: dictamen
familia: legal
faceta: estado
@@
@tipo contrato
nombre: contrato
familia: legal
@@
@tipo encargo
nombre: encargo
familia: oficios
@@
@equivalencia contrato
objetivo: encargo
tipo: mas_estrecho
nota: el contrato exige firma
@@
@retira hito
motivo: se usa fase
@@
`

func tipoFamilia(t *testing.T, w *Workspace, id string) (string, string) {
	t.Helper()
	var tipo, fam string
	if err := w.DB.QueryRow("SELECT tipo, familia FROM bloque WHERE id=?", id).Scan(&tipo, &fam); err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return tipo, fam
}

func packDe(w *Workspace, id string) *EstadoPack {
	for i := range w.Packs {
		if w.Packs[i].ID == id {
			return &w.Packs[i]
		}
	}
	return nil
}

func TestPacksSobreEsquema(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "a.lnd", "# A\n\n@dictamen d-1\ntitulo: Uno\nestado: hecho\n\n@hito h-1\ntitulo: Hito\n\n@contrato c-1\ntitulo: Con firma\n\n@encargo e-1\ntitulo: Sin firma\n\n@tarea t-1\ntitulo: Tarea\n")
	w0, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	sinPacks := w0.Esq.Hash
	if _, fam := tipoFamilia(t, mustScan(w0), "h-1"); fam == "otro" {
		t.Fatal("hito debería ser conocido antes del pack")
	}
	w0.Cerrar()

	// 1. capa embebida + packs por precedencia (legal 20 manda sobre base 10); init fija el lock.
	escribirPack(t, raiz, "base.lnd", packBase)
	escribirPack(t, raiz, "legal.lnd", packLegal)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(raiz, Dir, PacksDir, LockPack)); err != nil || !strings.Contains(string(b), "legal@2  sha256:") {
		t.Fatalf("pack.lock: %q %v", b, err)
	}
	if l := packDe(w, "legal"); l == nil || l.Lock != LockOK || !l.Validable || !slices.Contains(l.Tipos, "contrato") {
		t.Fatalf("estado legal: %+v", w.Packs)
	}
	w.Scan(".", false)
	if tp, fam := tipoFamilia(t, w, "d-1"); tp != "dictamen" || fam != "legal" || !w.Esq.EsFaceta("dictamen", "estado") {
		t.Fatalf("dictamen: %s %s", tp, fam)
	}
	// «@retira hito»: sigue parseando como genérico con su nombre canónico (1.4 §6.2)
	if tp, fam := tipoFamilia(t, w, "h-1"); tp != "milestone" || fam != "otro" || !slices.Contains(w.Esq.Retirados, "milestone") {
		t.Fatalf("retirado: %s %s %v", tp, fam, w.Esq.Retirados)
	}
	if tp, fam := tipoFamilia(t, w, "t-1"); tp != "task" || fam != "productividad" {
		t.Fatalf("tipos del registro intactos: %s %s", tp, fam)
	}
	// 3. hash del esquema compuesto en meta
	if w.meta("esquema_hash") != w.Esq.Hash || w.Esq.Hash == sinPacks {
		t.Fatalf("hash compuesto: meta %s esq %s sin packs %s", w.meta("esquema_hash"), w.Esq.Hash, sinPacks)
	}
	// 4. @equivalencia mapea, no fusiona: cada uno conserva tipo, familia y ancla
	if q := w.Esq.Equivalentes("encargo"); len(q) != 1 || q[0].Origen != "contrato" || q[0].Relacion != "mas_estrecho" {
		t.Fatalf("equivalencia: %+v", q)
	}
	tc, fc := tipoFamilia(t, w, "c-1")
	te, fe := tipoFamilia(t, w, "e-1")
	rc, _ := w.Get("c-1")
	re, _ := w.Get("e-1")
	if tc != "contrato" || te != "encargo" || fc == fe || rc[0].Anchor == re[0].Anchor {
		t.Fatalf("fusionados: %s/%s %s/%s", tc, fc, te, fe)
	}
	hashUno := w.Esq.Hash
	w.Cerrar()

	// 2. el pack cambia y el lock no: se indexa y se busca, no se valida (LND-PACK-002);
	//    el esquema compuesto cambia y el índice se re-deriva sin re-parsear.
	escribirPack(t, raiz, "legal.lnd", strings.Replace(packLegal, "familia: legal\nfaceta", "familia: juridico\nfaceta", 1))
	w, err = Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	l := packDe(w, "legal")
	if l.Lock != LockDistinto || l.Validable || !slices.Contains(l.Codigos, "LND-PACK-002") || !l.Carga {
		t.Fatalf("lock distinto: %+v", l)
	}
	if w.Esq.Validable("dictamen") || w.Esq.NoValidables["dictamen"] != "legal" || !w.Esq.Validable("task") {
		t.Fatalf("no validables: %v", w.Esq.NoValidables)
	}
	if _, fam := tipoFamilia(t, w, "d-1"); fam != "juridico" || w.Esq.Hash == hashUno {
		t.Fatalf("re-derivado: %s", fam)
	}
	rs, _, err := w.Consulta(Filtro{Tipo: []string{"dictamen"}})
	if err != nil || len(rs) != 1 || rs[0].ID != "d-1" {
		t.Fatalf("se busca: %+v %v", rs, err)
	}
	// «schema lock» lo vuelve a fijar; idempotente
	if _, cambio, err := EscribirLock(raiz); err != nil || !cambio {
		t.Fatalf("lock: %v %v", cambio, err)
	}
	if _, cambio, _ := EscribirLock(raiz); cambio {
		t.Fatal("lock no idempotente")
	}
	w.Cerrar()
	w, _ = Abrir(raiz)
	if l := packDe(w, "legal"); l.Lock != LockOK || !l.Validable || len(w.Esq.NoValidables) != 0 {
		t.Fatalf("tras lock: %+v %v", l, w.Esq.NoValidables)
	}
	w.Cerrar()
}

func mustScan(w *Workspace) *Workspace { w.Scan(".", false); return w }

// Un «hash:» propio que no coincide: el pack no carga (paridad con el kit y los fixtures
// L4); dos packs de igual precedencia que definen el mismo tipo: LND-ESQ-010 y ese tipo
// queda sin validar (no se elige, 1.4 §5.2).
func TestPacksErrores(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "a.lnd", "# A\n\n@dictamen d-1\ntitulo: Uno\n")
	w0, _ := Init(raiz)
	w0.Cerrar()
	roto := strings.Replace(packBase, "id: base", "id: roto", 1)
	escribirPack(t, raiz, "roto.lnd", roto)
	ruta := filepath.Join(raiz, Dir, PacksDir, "roto.lnd")
	b, _ := os.ReadFile(ruta)
	os.WriteFile(ruta, []byte(strings.Replace(string(b), "familia: base", "familia: otra", 1)), 0o644)
	escribirPack(t, raiz, "uno.lnd", strings.Replace(packBase, "id: base", "id: uno", 1))
	escribirPack(t, raiz, "dos.lnd", strings.Replace(strings.Replace(packBase, "id: base", "id: dos", 1), "familia: base", "familia: dos", 1))
	w, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	if r := packDe(w, "roto"); r == nil || r.Carga || !slices.Contains(r.Codigos, "LND-PACK-002") {
		t.Fatalf("roto: %+v", w.Packs)
	}
	if u := packDe(w, "uno"); u == nil || !slices.Contains(u.Codigos, "LND-ESQ-010") {
		t.Fatalf("ambiguo (uno): %+v", w.Packs)
	}
	if d := packDe(w, "dos"); d == nil || !slices.Contains(d.Codigos, "LND-ESQ-010") || d.Lock != LockSin {
		t.Fatalf("ambiguo: %+v", w.Packs)
	}
	if w.Esq.Validable("dictamen") {
		t.Fatalf("un tipo ambiguo no se valida: %v", w.Esq.NoValidables)
	}
	// el lock no incluye el pack que no carga
	ls, _, _ := EscribirLock(raiz)
	if len(ls) != 2 || strings.Contains(strings.Join(ls, " "), "roto") {
		t.Fatalf("lock: %v", ls)
	}
}

func TestLeerLock(t *testing.T) {
	m := LeerLock("# c\nlegal@2026.11.1  sha256:9c1e\n\nbase@1 41ab\n")
	if m["legal@2026.11.1"] != "9c1e" || m["base@1"] != "41ab" || len(m) != 2 {
		t.Fatalf("%v", m)
	}
}

// Backlog «pack alias scoping»: a pack alias that would rebind a registry name is left unbound
// and the pack reports LND-ESQ-010 with the reason; @note stays a note.
func TestPackAliasColisionWorkspace(t *testing.T) {
	raiz := t.TempDir()
	escribirPack(t, raiz, "acme.lnd", "// perfil: lnd-1.4\n# acme\n@pack acme\nid: acme\nversion: 1\nprecedencia: 30\nhash: X\n@@\n@tipo parcel\nnombre: parcel\nalias: note\nfields: weight\n@@\n")
	escribir(t, raiz, "a.lnd", "@note n-1\ntitle: still a note\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	mustScan(w)
	var p *EstadoPack
	for i := range w.Packs {
		if w.Packs[i].ID == "acme" {
			p = &w.Packs[i]
		}
	}
	if p == nil || !slices.Contains(p.Codigos, "LND-ESQ-010") || len(p.Colisiones) != 1 || !strings.Contains(p.Colisiones[0], `alias "note"`) {
		t.Fatalf("pack: %+v", p)
	}
	var tipo string
	w.DB.QueryRow("SELECT tipo FROM bloque WHERE id='n-1'").Scan(&tipo)
	if tipo != "note" {
		t.Fatalf("@note became %q", tipo)
	}
}
