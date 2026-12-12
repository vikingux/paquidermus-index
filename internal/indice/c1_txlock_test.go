package indice

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const c1Iters = 8

func esBloqueo(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "locked") || strings.Contains(s, "busy")
}

func escribirC1(raiz string, yo, i int) error {
	// Distinct size each pass so incremental scan cannot miss a rewrite
	// in the same mtime tick (a separate bug, out of scope here).
	txt := fmt.Sprintf("# W%d\n// perfil: lnd-1.1\n\n@nota w%d\ntitulo: writer %d pass %d\npad: %s\n@@\n",
		yo, yo, yo, i, strings.Repeat("x", i+1))
	dir := filepath.Join(raiz, "c1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, fmt.Sprintf("w%d.lnd", yo)), []byte(txt), 0o644)
}

func c1Workspace(t *testing.T) string {
	t.Helper()
	raiz := t.TempDir()
	escribir(t, raiz, "base.lnd", "# Base\n// perfil: lnd-1.1\n\n@nota base-1\ntitulo: seed note for concurrent scans\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Scan(".", true); err != nil {
		w.Cerrar()
		t.Fatal(err)
	}
	w.Cerrar()
	return raiz
}

func c1Verificar(t *testing.T, raiz string) {
	t.Helper()
	w, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	v, err := w.Verificar()
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !v.Iguales {
		t.Fatalf("incremental hash %s != from-scratch hash %s", v.Incremental, v.DesdeCero)
	}
	h, err := w.Hash()
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if h != v.Incremental || h != v.DesdeCero {
		t.Fatalf("Hash() %s != verify hashes incremental=%s from-scratch=%s", h, v.Incremental, v.DesdeCero)
	}
}

func TestDSNArchivoTxlock(t *testing.T) {
	got := dsnArchivo("/tmp/index.db")
	if got != "file:/tmp/index.db?_txlock=immediate" {
		t.Fatalf("dsnArchivo: %q", got)
	}
}

// TestC1Intra: several Workspace values (each its own sql.DB, MaxOpenConns=1)
// scan the same index.db while readers query it. Zero SQLITE_BUSY / "database
// is locked"; the index matches a fresh scan.
func TestC1Intra(t *testing.T) {
	raiz := c1Workspace(t)
	const writers, readers = 3, 2
	ws := make([]*Workspace, writers+readers)
	for i := range ws {
		w, err := Abrir(raiz)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Cerrar()
		ws[i] = w
	}

	var locked, scanErr, readErr atomic.Int64
	var muestra atomic.Value
	anotar := func(err error, lectura bool) {
		if err == nil {
			return
		}
		if lectura {
			readErr.Add(1)
		} else {
			scanErr.Add(1)
		}
		if esBloqueo(err) {
			locked.Add(1)
		}
		muestra.CompareAndSwap(nil, err.Error())
	}

	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for n := 0; n < c1Iters; n++ {
				if err := escribirC1(raiz, i, n); err != nil {
					anotar(err, false)
					return
				}
				_, err := ws[i].Scan(".", false)
				anotar(err, false)
			}
		}(i)
	}

	parar := make(chan struct{})
	var rg sync.WaitGroup
	for i := 0; i < readers; i++ {
		rg.Add(1)
		go func(i int) {
			defer rg.Done()
			r := ws[writers+i]
			for {
				select {
				case <-parar:
					return
				default:
				}
				if _, _, err := r.Consulta(Filtro{Texto: "seed", Max: 5}); err != nil {
					anotar(err, true)
				}
			}
		}(i)
	}
	wg.Wait()
	close(parar)
	rg.Wait()

	if n := locked.Load(); n != 0 || scanErr.Load() != 0 || readErr.Load() != 0 {
		t.Fatalf("intra-process C1: locked=%d scan_err=%d read_err=%d sample=%v",
			n, scanErr.Load(), readErr.Load(), muestra.Load())
	}
	c1Verificar(t, raiz)
}

// TestC1Helper is the child process for TestC1MultiProcess. Skip unless
// GO_WANT_C1_HELPER=1 (and GO_WANT_C1_RAIZ / GO_WANT_C1_YO).
func TestC1Helper(t *testing.T) {
	if os.Getenv("GO_WANT_C1_HELPER") != "1" {
		t.Skip("helper process only")
	}
	raiz := os.Getenv("GO_WANT_C1_RAIZ")
	yo, err := strconv.Atoi(os.Getenv("GO_WANT_C1_YO"))
	if raiz == "" || err != nil {
		t.Fatal("GO_WANT_C1_RAIZ / GO_WANT_C1_YO missing")
	}
	w, err := Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	for n := 0; n < c1Iters; n++ {
		if err := escribirC1(raiz, yo, n); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Scan(".", false); err != nil {
			t.Fatal(err)
		}
	}
}

// TestC1MultiProcess: N OS processes scan and write the same index.db.
// Zero lock errors; final index matches a fresh scan (Verify + Hash).
func TestC1MultiProcess(t *testing.T) {
	raiz := c1Workspace(t)
	const procs = 3
	var wg sync.WaitGroup
	errc := make(chan error, procs)
	for i := 0; i < procs; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=^TestC1Helper$", "-test.count=1")
			cmd.Env = append(os.Environ(),
				"GO_WANT_C1_HELPER=1",
				"GO_WANT_C1_RAIZ="+raiz,
				"GO_WANT_C1_YO="+strconv.Itoa(i),
			)
			out, err := cmd.CombinedOutput()
			if err != nil {
				errc <- fmt.Errorf("helper %d: %v\n%s", i, err, out)
			}
		}(i)
	}
	wg.Wait()
	close(errc)
	var errs []string
	locked := 0
	for err := range errc {
		errs = append(errs, err.Error())
		if esBloqueo(err) {
			locked++
		}
	}
	if len(errs) != 0 {
		t.Fatalf("multi-process C1: %d helpers failed, locked=%d\n%s", len(errs), locked, strings.Join(errs, "\n"))
	}
	c1Verificar(t, raiz)
}
