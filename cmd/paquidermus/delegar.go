package main

// Single entry point: the static build hands vector commands to paquidermus-vec.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"paquidermus/internal/indice"
)

// Injected with -ldflags "-X main.version=v0.5.1 -X main.commit=abc1234".
var (
	version = ""
	commit  = "unknown"
)

const envDelegated = "PAQUIDERMUS_DELEGATED"

func init() {
	if version != "" {
		indice.Version = version
	}
}

func buildKind() string {
	if indice.VecDisponible {
		return "vec"
	}
	return "static"
}

func versionLine() string {
	return fmt.Sprintf("paquidermus %s (%s build, commit %s)\n  %s", indice.Version, buildKind(), commit, indice.Build)
}

// vecBinary finds paquidermus-vec next to this executable, then in PATH.
func vecBinary() string {
	if exe, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		p := filepath.Join(filepath.Dir(exe), "paquidermus-vec")
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	if p, err := exec.LookPath("paquidermus-vec"); err == nil {
		return p
	}
	return ""
}

// embeddingsOn: config of the workspace at dir has «embeddings: yes».
func embeddingsOn(dir string) bool {
	raiz, err := indice.Buscar(dir)
	if err != nil {
		return false
	}
	w, err := indice.Abrir(raiz)
	if err != nil {
		return false
	}
	defer w.Cerrar()
	return w.Emb.Activo
}

// needsVec decides whether cmd should run in the vec build.
func needsVec(cmd string, a args, cwd string) bool {
	switch cmd {
	case "embed":
		return true
	case "serve":
		return len(a.pos) == 1 // the server itself, not «serve token/ns»
	case "query", "q", "search", "context", "ctx", "mcp", "scan":
		if a.b("keyword") && cmd != "mcp" && cmd != "scan" {
			return false
		}
		return a.b("hybrid") || embeddingsOn(cwd)
	case "recall": // vector lane; without paquidermus-vec it is reported unavailable
		return embeddingsOn(cwd)
	}
	return false
}

// delegar: in the static build, exec paquidermus-vec for vector commands. Returns only if it did not exec.
func delegar(cmd string, a args, cwd string) {
	if indice.VecDisponible || os.Getenv(envDelegated) != "" || !needsVec(cmd, a, cwd) {
		return
	}
	bin := vecBinary()
	if bin == "" {
		switch cmd {
		case "embed":
			fallar(fmt.Errorf("embed needs paquidermus-vec: install it in the same directory as this binary (%s) or in PATH", exeDir()))
		case "query", "q", "search", "context", "ctx":
			if !a.b("hybrid") {
				fmt.Fprintln(os.Stderr, "warning: paquidermus-vec not found; using keyword search (put it next to paquidermus for hybrid)")
			}
		}
		return
	}
	env := append(os.Environ(), envDelegated+"=1")
	argv := append([]string{bin}, os.Args[1:]...)
	if err := syscall.Exec(bin, argv, env); err != nil {
		fallar(fmt.Errorf("exec %s: %w", bin, err))
	}
}

func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "?"
	}
	return filepath.Dir(exe)
}
