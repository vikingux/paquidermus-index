package indice

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func escribir(t testing.TB, raiz, ruta, txt string) {
	t.Helper()
	p := filepath.Join(raiz, ruta)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(txt), 0o644); err != nil {
		t.Fatal(err)
	}
}

const docA = `# Plan A
Intro.

// perfil: lnd-1.1 · id: plan-a

---

@tarea t-1
titulo: Escribir el parser
status: done
prioridad: P0
@@

@tarea t-2
titulo: Agregar fixtures inválidos
estado: pendiente
depende: t-1, @(t-9)
rel: siguiente @(t-1)

Ver @(plan-b#n-1 la nota).
@@

@receta r-1
titulo: Locro de papa
dificultad: alta
@@
`

const docB = `# Plan B

// perfil: lnd-1.1

@nota n-1
fuente: @(f-1) y texto libre

Nota con acción y café.
@@

@fuente f-1
uri: https://example.org
@@
`

func nuevo(t testing.TB) *Workspace {
	t.Helper()
	raiz := t.TempDir()
	escribir(t, raiz, "a/plan-a.lnd", docA)
	escribir(t, raiz, "plan-b.lnd", docB)
	escribir(t, raiz, "node_modules/x.lnd", "@nota z\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestScanIncrementalYVerificar(t *testing.T) {
	w := nuevo(t)
	r, _ := w.Scan(".", false)
	if r.SinCambios != 2 || r.Nuevos+r.Cambiados != 0 {
		t.Fatalf("segunda pasada debería saltar todo: %s", r)
	}
	// editar, agregar y borrar
	time.Sleep(10 * time.Millisecond)
	escribir(t, w.Raiz, "a/plan-a.lnd", strings.Replace(docA, "Escribir el parser", "Escribir el parser Go", 1))
	escribir(t, w.Raiz, "c/nuevo.lnd", "# N\n\n@tarea t-3\nestado: hecho\n@@\n")
	os.Remove(filepath.Join(w.Raiz, "plan-b.lnd"))
	r, err := w.Scan(".", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Cambiados != 1 || r.Nuevos != 1 || r.Borrados != 1 {
		t.Fatalf("resumen: %s", r)
	}
	var cambio bool
	for _, e := range r.Eventos {
		if e.ID == "t-1" && e.Cambio == ChangeChanged {
			cambio = true
		}
	}
	if !cambio {
		t.Fatalf("falta evento cambio t-1: %+v", r.Eventos)
	}
	v, err := w.Verificar()
	if err != nil || !v.Iguales {
		t.Fatalf("incremental != desde cero: %+v %v", v, err)
	}
}

func TestTipoDesconocidoYFacetas(t *testing.T) {
	w := nuevo(t)
	res, _, err := w.Consulta(Filtro{Texto: "locro"})
	if err != nil || len(res) != 1 || res[0].Tipo != "receta" || res[0].Familia != "otro" {
		t.Fatalf("tipo desconocido: %+v %v", res, err)
	}
	// alias en/es de tipo y valores: «task» y «done» == «tarea» y «hecho»
	res, _, _ = w.Consulta(Filtro{Tipo: []string{"task"}, Facetas: map[string]string{"estado": "done"}})
	if len(res) != 1 || res[0].ID != "t-1" {
		t.Fatalf("faceta estado: %+v", res)
	}
	// «dificultad» no es faceta todavía
	res, _, _ = w.Consulta(Filtro{Facetas: map[string]string{"dificultad": "alta"}})
	if len(res) != 0 {
		t.Fatalf("dificultad no debería ser faceta aún: %+v", res)
	}
}

func TestEsquemaNuevoSinCambiarCodigo(t *testing.T) {
	w := nuevo(t)
	var antes int64
	w.DB.QueryRow("SELECT n FROM bloque WHERE id='r-1'").Scan(&antes)
	escribir(t, w.Raiz, Dir+"/esquema.lnd", "# capa\n\n@esquema esquema\nversion: prueba-1\n@@\n\n@tipo b-receta\nnombre: receta\nfamilia: cocina\nalias: recipe\nfaceta: dificultad\n@@\n")
	w.Cerrar()
	w2, err := Abrir(w.Raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Cerrar()
	if w2.Meta("esquema_version") != "prueba-1" {
		t.Fatalf("versión de esquema: %q", w2.Meta("esquema_version"))
	}
	res, _, _ := w2.Consulta(Filtro{Tipo: []string{"recipe"}, Facetas: map[string]string{"dificultad": "alta"}})
	if len(res) != 1 || res[0].Familia != "cocina" {
		t.Fatalf("faceta nueva por esquema: %+v", res)
	}
	var despues int64
	w2.DB.QueryRow("SELECT n FROM bloque WHERE id='r-1'").Scan(&despues)
	if antes != despues {
		t.Fatal("re-derivar no debe re-parsear (rowid cambió)")
	}
	v, _ := w2.Verificar()
	if !v.Iguales {
		t.Fatal("tras re-derivar, incremental != desde cero")
	}
}

func TestRelaciones(t *testing.T) {
	w := nuevo(t)
	es, _ := w.Rels("t-2")
	got := map[string]bool{}
	for _, e := range es {
		got[e.Sentido+" "+e.Tipo+" "+e.Otro] = true
	}
	for _, k := range []string{"out depende_de t-1", "out depende_de t-9", "out siguiente t-1", "out menciona plan-b#n-1"} {
		if !got[k] {
			t.Errorf("falta %q en %v", k, got)
		}
	}
	es, _ = w.Rels("n-1")
	got = map[string]bool{}
	for _, e := range es {
		got[e.Sentido+" "+e.Tipo+" "+e.Otro] = true
	}
	if !got["in menciona t-2"] || !got["out fuente f-1"] {
		t.Errorf("n-1: %v", got)
	}
	r, _ := w.Get("plan-b#n-1")
	if len(r) != 1 || !strings.HasPrefix(r[0].Texto, "@nota n-1") {
		t.Fatalf("get doc#id: %+v", r)
	}
}

func TestBusquedaSinAcentos(t *testing.T) {
	w := nuevo(t)
	res, _, _ := w.Consulta(Filtro{Texto: "accion cafe"})
	if len(res) != 1 || res[0].ID != "n-1" {
		t.Fatalf("%+v", res)
	}
	res, modo, _ := w.Consulta(Filtro{Texto: "locro inexistentexyz"})
	if modo != "OR" || len(res) != 1 {
		t.Fatalf("fallback OR: %s %+v", modo, res)
	}
}

func TestIgnora(t *testing.T) {
	w := nuevo(t)
	res, _, _ := w.Consulta(Filtro{ID: "z"})
	if len(res) != 0 {
		t.Fatal("node_modules debería ignorarse")
	}
}

// sintético: n archivos de ~k bloques
func sintetico(tb testing.TB, raiz string, n, k int) {
	for i := 0; i < n; i++ {
		var b strings.Builder
		fmt.Fprintf(&b, "# Documento %d\nArchivo sintético.\n\n// perfil: lnd-1.1\n\n---\n\n", i)
		for j := 0; j < k; j++ {
			fmt.Fprintf(&b, "@tarea t-%d-%d\ntitulo: Tarea %d del documento %d sobre cotizador e índice\nestado: %s\ndepende: t-%d-%d\n\nCuerpo con texto de prueba número %d, palabras como bitácora, decisión y fuente.\n@@\n\n", i, j, j, i, []string{"pendiente", "hecho", "en_curso"}[j%3], i, (j+1)%k, i*k+j)
		}
		escribir(tb, raiz, fmt.Sprintf("d%02d/doc-%04d.lnd", i%20, i), b.String())
	}
}

func BenchmarkScan(b *testing.B) {
	for _, n := range []int{500} {
		raiz := b.TempDir()
		sintetico(b, raiz, n, 20)
		b.Run(fmt.Sprintf("fresh-%dx20", n), func(b *testing.B) {
			w, _ := Init(raiz)
			defer w.Cerrar()
			for i := 0; i < b.N; i++ {
				if _, err := w.Scan(".", true); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("incremental-sin-cambios-%dx20", n), func(b *testing.B) {
			w, _ := Init(raiz)
			defer w.Cerrar()
			w.Scan(".", false)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				w.Scan(".", false)
			}
		})
		b.Run(fmt.Sprintf("query-%dx20", n), func(b *testing.B) {
			w, _ := Init(raiz)
			defer w.Cerrar()
			w.Scan(".", false)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				w.Consulta(Filtro{Texto: "decision cotizador", Tipo: []string{"tarea"}, Facetas: map[string]string{"estado": "pendiente"}, Max: 20})
			}
		})
	}
}
