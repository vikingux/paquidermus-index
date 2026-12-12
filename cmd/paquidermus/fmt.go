package main

// paquidermus fmt --canonical (d-a24-respuestas-1111): opt-in rewrite of block types and
// field keys to the English canonical names of lexico.json. Never runs by itself.

import (
	"fmt"
	"io"
	"os"
	"paquidermus/internal/atomicfs"
	"path/filepath"

	"paquidermus/esquema"
	"paquidermus/internal/indice"
	"paquidermus/internal/lnd"
)

const usoFmt = "usage: paquidermus fmt --canonical FILE           (print the canonical text)\n" +
	"       paquidermus fmt --canonical --check FILE...  (exit 1 if any file would change)\n" +
	"       paquidermus fmt --canonical --write FILE...  (rewrite in place)"

// fmtCanonical: 0 ok (or nothing to change), 1 a file would change (--check) or failed, 2 usage.
func fmtCanonical(files []string, canonical, check, write bool, out, errw io.Writer) int {
	if !canonical || len(files) == 0 || (check && write) || (!check && !write && len(files) != 1) {
		fmt.Fprintln(errw, usoFmt)
		return 2
	}
	code := 0
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if err != nil {
			fmt.Fprintln(errw, "error:", err)
			code = 1
			continue
		}
		src := string(raw)
		got, diags, err := lnd.RewriteWith(src, lnd.IdiomaEN, packNames(p, errw))
		if err != nil {
			fmt.Fprintf(errw, "%s: %v\n", p, err)
			code = 1
			continue
		}
		for _, d := range diags {
			fmt.Fprintf(errw, "%s:%d: %s %s\n", p, d.Linea, d.Codigo, d.Msg)
		}
		changed := got != src
		switch {
		case check:
			if changed {
				fmt.Fprintln(out, p)
				code = 1
			}
		case write:
			if !changed {
				continue
			}
			mode := os.FileMode(0o644)
			if st, err := os.Stat(p); err == nil {
				mode = st.Mode().Perm()
			}
			if err := atomicfs.WriteFile(p, []byte(got), mode); err != nil {
				fmt.Fprintln(errw, "error:", err)
				code = 1
				continue
			}
			fmt.Fprintf(errw, "rewrote %s (anchors to its changed blocks are stale until «scan --fresh»)\n", p)
		default:
			fmt.Fprint(out, got)
		}
	}
	return code
}

// packNames: the type and field names of the packs installed in the workspace that holds
// file (nearest .paquidermus/ above it), so @embarque becomes @shipment. Outside a workspace,
// only the lexicon and the @schema-change alias are used.
func packNames(file string, errw io.Writer) *lnd.PackNames {
	// @cambio-esquema → @schema-change and its Spanish keys (only inside that block), with or
	// without packs
	cambio := &lnd.PackNames{Types: map[string]string{}, Fields: map[string]string{},
		TypeFields: map[string]map[string]string{esquema.TipoCambio: esquema.ClavesCambioES}}
	for k, v := range esquema.AliasTipoCambio {
		cambio.Types[k] = v
	}
	raiz, err := indice.Buscar(filepath.Dir(file))
	if err != nil {
		return cambio
	}
	e, _, err := indice.CargarEsquema(raiz)
	if err != nil || e == nil {
		if err != nil {
			fmt.Fprintf(errw, "%s: packs not read: %v\n", file, err)
		}
		return cambio
	}
	t, f := e.PackNames()
	for k, v := range cambio.Types {
		t[k] = v
	}
	return &lnd.PackNames{Types: t, Fields: f, TypeFields: cambio.TypeFields}
}
