package lnd

import "testing"

// Pack names are written canonical only with IdiomaEN, never over a lexicon name, idempotently.
func TestRewriteWithPackNames(t *testing.T) {
	pk := &PackNames{Types: map[string]string{"embarque": "shipment", "shipment": "shipment", "tarea": "nope"},
		Fields: map[string]string{"destino": "destination", "estado": "nope"}}
	src := "# X\n\n@Embarque s-1\ndestino: B\nestado: pendiente\n@@\n\n@tarea t-1\nestado: hecho\n@@\n"
	want := "# X\n\n@shipment s-1\ndestination: B\nstatus: pendiente\n@@\n\n@task t-1\nstatus: hecho\n@@\n"
	got, _, err := RewriteWith(src, IdiomaEN, pk)
	if err != nil || got != want {
		t.Fatalf("%v\n%s", err, got)
	}
	if again, _, _ := RewriteWith(got, IdiomaEN, pk); again != got {
		t.Fatalf("not idempotent:\n%s", again)
	}
	if es, _, _ := RewriteWith(src, IdiomaES, pk); es != "# X\n\n@Embarque s-1\ndestino: B\nestado: pendiente\n@@\n\n@tarea t-1\nestado: hecho\n@@\n" {
		t.Fatalf("es must leave pack names:\n%s", es)
	}
	if plain, _, _ := Rewrite(src, IdiomaEN); plain == want {
		t.Fatal("Rewrite without packs must not know pack names")
	}
}
