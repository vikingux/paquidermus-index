package indice

import (
	"strings"
	"testing"
	"time"
)

// El hash de ancla del índice es el de los fixtures L3 del kit (lnd.HashAncla), igual que
// lnd_check v13 y el kit Node.
func TestAnclaIndiceIgualFixturesL3(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "a.lnd", "# Anclas\n@nota n-uno\ntitulo: Uno\nCuerpo de la nota.\n@tarea t-uno\ntitulo: Hacer\nestado: hecho\n@decision d-uno\npregunta: ¿Sí?\nelegida: sí\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.Scan(".", false)
	for id, h := range map[string]string{"n-uno": "d3363b2d8e4e", "t-uno": "3e78df44c30e", "d-uno": "4fb299959726"} {
		rs, _ := w.Get(id)
		if len(rs) != 1 || rs[0].Anchor != "a.lnd#"+id+"@"+h || rs[0].AnchorStatus != "" {
			t.Fatalf("%s: %+v", id, rs)
		}
		if r := w.Resolve(rs[0].Anchor, false); r.Status != AnchorOK || !r.Verified {
			t.Fatalf("%s: %+v", id, r)
		}
	}
	// el hash de ancla no cambia por cerrar con «@@» ni por una línea en blanco
	escribir(t, raiz, "a.lnd", "# Anclas\n@nota n-uno\ntitulo: Uno\n\nCuerpo de la nota.\n@@\n")
	w.Scan(".", false)
	if r := w.Resolve("a.lnd#n-uno@d3363b2d8e4e", false); r.Status != AnchorOK {
		t.Fatalf("con @@ y línea en blanco: %+v", r)
	}
}

// Un índice anterior a la columna «ancla»: toda ancla sale «stale» (no se adivina ni se
// reescribe al leer), «changes» y los resultados la marcan, un refresco incremental solo
// arregla los archivos que cambiaron y «scan --fresh» deja todo verificable. Un ancla con el
// hash viejo sigue «stale» y señala current_anchor.
func TestAnclaHashViejoStaleHastaReindexar(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "a.lnd", "# A\n\n@tarea t-1\ntitulo: Uno\n@@\n")
	escribir(t, raiz, "b.lnd", "# B\n\n@nota n-1\ntitulo: Nota\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	w.Scan(".", false)
	c0, _ := w.ChangesSince("", 0)
	var hashViejo string
	w.DB.QueryRow("SELECT hash FROM bloque WHERE id='t-1'").Scan(&hashViejo)
	viejo := MakeAnchor("a.lnd", "t-1", 1, hashViejo) // lo que emitía el índice antes
	// simular el índice viejo: sin la columna «ancla»
	if _, err := w.DB.Exec("ALTER TABLE bloque DROP COLUMN ancla"); err != nil {
		w.DB.Exec("UPDATE bloque SET ancla = NULL")
	}
	w.Cerrar()
	w, err = Abrir(raiz) // migra: añade «ancla» vacía
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	if !tieneColumna(w.DB, "bloque", "ancla") {
		t.Fatal("la migración no añadió bloque.ancla")
	}
	if n := w.AnclasViejas(); n != 2 || w.Stats().AnclasViejas != 2 {
		t.Fatalf("anclas viejas: %d", n)
	}
	r := w.Resolve(viejo, false)
	if r.Status != AnchorStale || r.Verified || r.Warning != WarnReindex {
		t.Fatalf("índice viejo: %+v", r)
	}
	rs, _ := w.Get("t-1")
	if rs[0].AnchorStatus != AnchorStale || rs[0].Anchor != viejo {
		t.Fatalf("Get en índice viejo: %+v", rs[0])
	}
	ch, _ := w.ChangesSince("", 0)
	for _, c := range ch.Changes {
		if c.ID == "t-1" && c.AnchorStatus != AnchorStale {
			t.Fatalf("changes sin marcar stale: %+v", c)
		}
	}
	// refresco incremental sin cambios: nada se reescribe solo
	w.Scan(".", false)
	if w.AnclasViejas() != 2 || w.Resolve(viejo, false).Warning != WarnReindex {
		t.Fatal("un refresco sin cambios reescribió anclas")
	}
	// cambia b.lnd: solo sus bloques pasan al hash nuevo
	time.Sleep(10 * time.Millisecond)
	escribir(t, raiz, "b.lnd", "# B\n\n@nota n-1\ntitulo: Nota editada\n@@\n")
	w.Scan(".", false)
	if w.AnclasViejas() != 1 {
		t.Fatalf("tras editar b.lnd: %d viejas, quiero 1", w.AnclasViejas())
	}
	nb, _ := w.Get("n-1")
	if nb[0].AnchorStatus != "" || w.Resolve(nb[0].Anchor, false).Status != AnchorOK {
		t.Fatalf("b.lnd reindexado: %+v", nb[0])
	}
	// reindexar
	if _, err := w.Scan(".", true); err != nil {
		t.Fatal(err)
	}
	if w.AnclasViejas() != 0 {
		t.Fatalf("tras scan --fresh: %d viejas", w.AnclasViejas())
	}
	r = w.Resolve(viejo, false)
	if r.Status != AnchorStale || r.Warning != WarnHashViejo || r.CurrentAnchor == viejo || !strings.HasPrefix(r.CurrentAnchor, "a.lnd#t-1@") {
		t.Fatalf("ancla con hash viejo tras reindexar: %+v", r)
	}
	if r2 := w.Resolve(r.CurrentAnchor, false); r2.Status != AnchorOK || !r2.Verified {
		t.Fatalf("ancla actual tras reindexar: %+v", r2)
	}
	c1, _ := w.ChangesSince(c0.Cursor, 0)
	for _, c := range c1.Changes {
		if c.Anchor != "" && c.AnchorStatus != "" {
			t.Fatalf("tras reindexar quedan anclas stale en changes: %+v", c)
		}
	}
}
