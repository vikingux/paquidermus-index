package main

// export citations: sidecar JSON per .lnd file with every citation resolved, for offline readers.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"paquidermus/internal/atomicfs"
	"path/filepath"
	"strings"
	"time"

	"paquidermus/internal/indice"
)

type exportOpts struct {
	out    string // --out FILE: one source, written there
	stdout bool   // --stdout: JSON array of envelopes, nothing written next to the sources
	check  bool   // --check: nothing written; exit as resolve (5 stale/missing, 1 invalid)
	asOf   string // --as-of YYYY-MM-DD: stamped as «as_of»; omitted by default
	all    bool   // resolve --all alias: check, printed (text, or JSON with json)
	json   bool
}

// exportCitations returns the exit code: 0 on success (stale citations included), 1 on a
// usage or I/O error; with check, salidaResolve over every citation.
func exportCitations(w *indice.Workspace, paths []string, o exportOpts, stdout, stderr io.Writer) int {
	falla := func(f string, x ...any) int { fmt.Fprintf(stderr, "error: "+f+"\n", x...); return 1 }
	if o.all {
		o.check, o.stdout = true, o.json
	}
	if o.out != "" && o.stdout {
		return falla("--out and --stdout are exclusive")
	}
	if o.asOf != "" {
		if _, err := time.Parse("2006-01-02", o.asOf); err != nil {
			return falla("--as-of wants YYYY-MM-DD: %q", o.asOf)
		}
	}
	rutas, err := fuentesExport(w, paths)
	if err != nil {
		return falla("%v", err)
	}
	if o.out != "" && len(rutas) != 1 {
		return falla("--out wants exactly one source file (got %d)", len(rutas))
	}
	if o.out != "" && strings.HasSuffix(o.out, ".lnd") {
		return falla("--out must not be a .lnd file: %s", o.out)
	}
	var todas []indice.Resolution
	envs := []indice.CitationsFile{}
	for _, r := range rutas {
		f, err := w.Citations(r, o.asOf)
		if err != nil {
			return falla("%v", err)
		}
		todas = append(todas, f.Citations...)
		if len(f.Citations) > 0 {
			envs = append(envs, f)
		}
		switch {
		case o.all && !o.json:
			for i, c := range f.Citations {
				fmt.Fprintf(stdout, "%-7s %s:%d:%d %s", c.Status, r, f.Positions[i].Line, f.Positions[i].Column, c.Anchor)
				if c.CurrentAnchor != "" && c.CurrentAnchor != c.Anchor {
					fmt.Fprintf(stdout, " -> %s", c.CurrentAnchor)
				}
				fmt.Fprintln(stdout)
			}
		case o.stdout:
		case o.check:
			for i, c := range f.Citations {
				if c.Status != indice.AnchorOK {
					fmt.Fprintf(stdout, "%-7s %s:%d:%d %s\n", c.Status, r, f.Positions[i].Line, f.Positions[i].Column, c.Anchor)
				}
			}
		default:
			destino := filepath.Join(w.Raiz, filepath.FromSlash(indice.SidecarPath(r)))
			if o.out != "" {
				destino = o.out
			} else if indice.EsVirtual(r) {
				continue // inside a .zip: read-only, no sidecar next to it (use --out or --stdout)
			}
			msg, err := escribirSidecar(destino, f)
			if err != nil {
				return falla("%v", err)
			}
			if msg != "" {
				fmt.Fprintf(stderr, "%s: %d citations → %s (%s)\n", r, len(f.Citations), w.Rel(absOr(destino)), msg)
			}
		}
	}
	if o.stdout {
		codificarJSON(stdout, envs)
	}
	if o.check {
		return salidaResolve(todas)
	}
	return 0
}

func absOr(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// escribirSidecar writes f, or removes an old sidecar of ours when f has no citations.
// Same bytes → not rewritten (mtime kept). Returns written | unchanged | removed | "".
func escribirSidecar(destino string, f indice.CitationsFile) (string, error) {
	viejo, errLeer := os.ReadFile(destino)
	if len(f.Citations) == 0 {
		var x struct{ Schema string }
		if errLeer == nil && json.Unmarshal(viejo, &x) == nil && x.Schema == indice.CitationsSchema {
			return "removed", os.Remove(destino)
		}
		return "", nil
	}
	var b bytes.Buffer
	if err := codificarJSON(&b, f); err != nil {
		return "", err
	}
	if errLeer == nil && bytes.Equal(viejo, b.Bytes()) {
		return estado(false), nil
	}
	return estado(true), atomicfs.WriteFile(destino, b.Bytes(), 0o644)
}

// fuentesExport: workspace-relative .lnd sources. No PATH = every indexed .lnd; a folder =
// the indexed .lnd under it; a file = that file (it must be a .lnd inside the workspace).
func fuentesExport(w *indice.Workspace, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return w.IndexedLND(".")
	}
	var out []string
	visto := map[string]bool{}
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		rel := w.Rel(abs)
		if rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
			return nil, fmt.Errorf("%s is outside the workspace", p)
		}
		st, err := os.Stat(abs)
		if err != nil {
			return nil, err
		}
		var rs []string
		if st.IsDir() {
			if rs, err = w.IndexedLND(rel); err != nil {
				return nil, err
			}
		} else if strings.HasSuffix(rel, ".lnd") {
			rs = []string{rel}
		} else {
			return nil, fmt.Errorf("%s is not a .lnd file", p)
		}
		for _, r := range rs {
			if !visto[r] {
				visto[r] = true
				out = append(out, r)
			}
		}
	}
	return out, nil
}
