package indice

import "testing"

// Canónico inglés, español como alias: un documento mixto se indexa con un solo nombre por
// tipo y el filtro acepta cualquiera de los dos.
func TestTiposCanonicoInglesDocumentoMixto(t *testing.T) {
	w := nuevo(t)
	escribir(t, w.Raiz, "mixto.lnd", "# Mixto\n\n// perfil: lnd-1.3\n\n@task t-en\ntitulo: Inglés\nestado: pendiente\n@@\n\n@tarea t-es\ntitulo: Español\nestado: pendiente\n@@\n\n@note n-en\ntitulo: Nota en inglés\n@@\n")
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	for _, filtro := range []string{"tarea", "task", "Tarea"} {
		res, _, err := w.Consulta(Filtro{Tipo: []string{filtro}, Archivo: "mixto.lnd"})
		if err != nil || len(res) != 2 {
			t.Fatalf("--type %s: %+v %v", filtro, res, err)
		}
		for _, r := range res {
			if r.Tipo != "task" || r.Familia != "productividad" {
				t.Fatalf("--type %s: tipo %q familia %q, quiero task/productividad", filtro, r.Tipo, r.Familia)
			}
		}
	}
	res, _, _ := w.Consulta(Filtro{Tipo: []string{"nota"}, Archivo: "mixto.lnd"})
	if len(res) != 1 || res[0].Tipo != "note" {
		t.Fatalf("nota/note: %+v", res)
	}
}
