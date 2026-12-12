package indice

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/lnd"
)

// context --format lnd carries the summaries mode and the file summaries (backlog), and stays
// valid lnd-1.1.
func TestContextLNDConResumenes(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "plan.lnd", "# Shipping plan\n// profile: lnd-1.1 · id: plan\n\n@task t-a\ntitle: Book vessel\n\nReserve space on the next sailing.\n:: not a closer\n@@\n\n@task t-b\ntitle: Pick forwarder\n\nCompare two forwarder quotes.\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	mustScan(w)
	r, err := w.ContextWith(context.Background(), nil, "vessel forwarder", 2000, true, ReadOpts{}, true)
	if err != nil || len(r.Files) != 1 {
		t.Fatal(r, err)
	}
	out := r.LND()
	for _, want := range []string{"resumenes: si\n", "@nota f-1\ntitulo: plan.lnd\nref: plan.lnd\nbloques: 2\nresumen::\nShipping plan\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	d := lnd.Parse(out)
	var notas, conRes int
	for _, b := range d.Bloques {
		if b.Tipo == "nota" || b.Canon == "note" {
			notas++
			if b.Get("resumen") != "" {
				conRes++
			}
		}
	}
	if notas != len(r.Blocks)+1 || conRes != 1 {
		t.Fatalf("blocks %d (want %d), with resumen %d:\n%s", notas, len(r.Blocks)+1, conRes, out)
	}
	full, _ := w.ContextWith(context.Background(), nil, "vessel forwarder", 2000, true, ReadOpts{}, false)
	if strings.Contains(full.LND(), "resumenes:") || strings.Contains(full.LND(), "@nota f-") {
		t.Fatal("without --summaries the output is as before")
	}
	v := os.Getenv("LND_CHECK")
	if _, err := os.Stat(v); err == nil {
		p := filepath.Join(t.TempDir(), "ctx.lnd")
		os.WriteFile(p, []byte(out), 0o644)
		if o, err := exec.Command("python3", v, "--estricto", p).CombinedOutput(); err != nil || !strings.Contains(string(o), " 0 errores") {
			t.Fatalf("--estricto: %v\n%s\n%s", err, o, out)
		}
	}
}
