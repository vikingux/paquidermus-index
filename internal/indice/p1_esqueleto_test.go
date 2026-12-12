package indice

// P1 (cr-anclas, cr-carril0, cr-packs). cr-anclas ya es prueba real; las otras describen el
// comportamiento esperado y se saltan hasta implementarlas.

import (
	"testing"
	"time"

	"paquidermus/internal/lnd"
)

// cr-anclas: el índice guarda el hash con lnd.HashAncla (definición de los fixtures L3);
// editar otro bloque no toca el ancla, editar el bloque la deja «stale» con current_anchor, y
// borrarlo dejando @tumba da «missing» con la tumba (1.3 tiene tres resultados; 1.4: «tombstone»).
func TestP1AnclasHashUnico(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "p.lnd", "# P\n\n@tarea t-1\ntitulo: Uno\n\nCuerpo.\n@@\n\n@tarea t-2\ntitulo: Dos\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.Scan(".", false)
	rs, _ := w.Get("t-1")
	a1 := rs[0].Anchor
	d := lnd.Parse("# P\n\n@tarea t-1\ntitulo: Uno\n\nCuerpo.\n@@\n")
	if want := "p.lnd#t-1@" + d.HashAncla(&d.Bloques[0]); a1 != want {
		t.Fatalf("ancla %s, quiero %s", a1, want)
	}
	time.Sleep(10 * time.Millisecond)
	escribir(t, raiz, "p.lnd", "# P\n\n@tarea t-1\ntitulo: Uno\n\nCuerpo.\n@@\n\n@tarea t-2\ntitulo: Dos (editada)\n@@\n")
	w.Scan(".", false)
	if r := w.Resolve(a1, false); r.Status != AnchorOK {
		t.Fatalf("editar otro bloque: %+v", r)
	}
	time.Sleep(10 * time.Millisecond)
	escribir(t, raiz, "p.lnd", "# P\n\n@tarea t-1\ntitulo: Uno bis\n@@\n")
	w.Scan(".", false)
	r := w.Resolve(a1, false)
	if r.Status != AnchorStale || r.CurrentAnchor == a1 || r.CurrentAnchor == "" {
		t.Fatalf("editar el bloque: %+v", r)
	}
	time.Sleep(10 * time.Millisecond)
	escribir(t, raiz, "p.lnd", "# P\n\n@tumba t-1\nhash: "+a1[len(a1)-12:]+"\nmotivo: duplicado\n@@\n")
	w.Scan(".", false)
	r = w.Resolve(a1, false)
	if r.Status != AnchorMissing || r.Tombstone == nil || r.Tombstone.Cambio != ChangeTombstone || r.Warning != "anchor-tombstone" {
		t.Fatalf("@tumba: %+v", r)
	}
}

// cr-carril0 (lane 0): hecho; las pruebas reales están en lane0_test.go.

// cr-packs: hecho; las pruebas reales están en packs_test.go.
