package main

// schema diff / apply / check --impact: schema changes as @schema-change blocks
// (docs/schema_change.lnd). diff needs no workspace; apply writes only pack files and
// pack.lock; check --impact is read-only.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paquidermus/esquema"
	"paquidermus/internal/indice"
)

// leerPackOFichero: a file path, or the id or alias of a built-in pack.
func leerPackOFichero(s string) (string, error) {
	if b, err := os.ReadFile(s); err == nil {
		return string(b), nil
	} else if p, ok := esquema.PackIncluidoPor(s); ok {
		return p.Source, nil
	} else {
		return "", err
	}
}

// packsDe: the .lnd sources in dir (the new versions of the other packs, for move detection).
func packsDe(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".lnd") {
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				return nil, err
			}
			out = append(out, string(b))
		}
	}
	return out, nil
}

// schemaDiff: 0 ok (even with no changes), 2 usage, unreadable input or inputs that are not
// two versions of one pack (LND-CHG-014). otros: other packs' sources (move detection).
func schemaDiff(rest []string, otros []string, asJSON bool, out, errw io.Writer) int {
	if len(rest) != 2 {
		fmt.Fprintln(errw, "usage: paquidermus schema diff OLD NEW [--packs DIR] [--json]   (files, or a built-in pack id for either; DIR: the other packs, default the workspace's installed packs)")
		return 2
	}
	var src [2]string
	for i, p := range rest {
		s, err := leerPackOFichero(p)
		if err != nil {
			fmt.Fprintln(errw, "error:", err)
			return 2
		}
		src[i] = s
	}
	d, err := esquema.Diff(src[0], src[1], otros...)
	if err != nil {
		fmt.Fprintln(errw, "error:", err)
		return 2
	}
	if asJSON {
		codificarJSON(out, d)
		return 0
	}
	intro := "Proposed by `paquidermus schema diff`. Review each block, set `status: approved` or `rejected`, check the impact with `paquidermus schema check --impact FILE`, then run `paquidermus schema apply FILE`."
	for _, n := range d.Notes {
		intro += "\n- " + n
	}
	pack := d.Pack
	if pack == "" {
		pack = "schema"
	}
	fmt.Fprint(out, esquema.FormatoCambios("Schema changes: "+pack, intro, "schema-change-"+pack, d.Changes))
	return 0
}

func imprimirDiagsCambio(w io.Writer, ds []esquema.DiagCambio) {
	for _, d := range ds {
		id := d.ID
		if id == "" {
			id = "·"
		}
		fmt.Fprintf(w, "line %d  %s  %s %s  %s\n", d.Line, id, d.Level, d.Code, d.Message)
	}
}

// schemaApply: 0 applied (or nothing to apply), 1 errors (nothing written), 2 usage.
func schemaApply(raiz string, rest []string, dry, force, asJSON bool, out, errw io.Writer) int {
	if len(rest) != 1 {
		fmt.Fprintln(errw, "usage: paquidermus schema apply FILE [--dry-run] [--force] [--json]")
		return 2
	}
	b, err := os.ReadFile(rest[0])
	if err != nil {
		fmt.Fprintln(errw, "error:", err)
		return 2
	}
	rep, err := indice.ApplyChanges(raiz, string(b), indice.ApplyOptions{Dry: dry, Now: time.Now(), Force: force})
	if err != nil {
		fmt.Fprintln(errw, "error:", err)
		return 1
	}
	code := 0
	if rep.Errores() {
		code = 1
	}
	if asJSON {
		codificarJSON(out, rep)
		return code
	}
	for _, r := range rep.Results {
		fmt.Fprintf(out, "%s  %s  %s  %s\n", r.ID, r.Op, r.Status, r.Result)
	}
	imprimirDiagsCambio(out, rep.Diags)
	if code != 0 {
		fmt.Fprintln(out, "nothing applied (errors above)")
		return code
	}
	verbo := "written"
	if dry {
		verbo = "would write"
	}
	if len(rep.Changed) == 0 {
		fmt.Fprintln(out, "no pack changes")
	}
	for _, id := range rep.Changed {
		fmt.Fprintf(out, "%s pack %s\n", verbo, id)
	}
	for _, l := range rep.Lock {
		fmt.Fprintf(out, "  lock %s\n", l)
	}
	for _, m := range rep.BaselineMigrations {
		if m.Migrated {
			fmt.Fprintf(out, "baseline %s: retired %s %s: %s → %s#%s\n", m.Pack, m.Kind, m.Name, m.Hash, m.Files[0], m.Hash)
		} else {
			fmt.Fprintf(out, "baseline %s: retired %s %s: %s left without path (%d files have it) — warning %s\n", m.Pack, m.Kind, m.Name, m.Hash, len(m.Files), esquema.ChgBaseLegado)
		}
	}
	for _, m := range rep.FmtMigrate {
		id := m.ID
		if id == "" {
			id = "·"
		}
		fmt.Fprintf(out, "fmt --canonical would migrate %s:%d  @%s %s  %s %s → %s\n", m.File, m.Line, m.Type, id, m.Kind, m.Old, m.New)
	}
	if rep.Hint != "" {
		fmt.Fprintln(out, rep.Hint)
	}
	return code
}

// schemaImpact: 0 ok, 1 the change file has errors, 2 usage.
func schemaImpact(w *indice.Workspace, file string, asJSON, includeHidden bool, out, errw io.Writer) int {
	b, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(errw, "error:", err)
		return 2
	}
	rep, err := w.ImpactOpts(string(b), indice.ReadOpts{IncludeHidden: includeHidden})
	if err != nil {
		fmt.Fprintln(errw, "error:", err)
		return 1
	}
	code := 0
	for _, d := range rep.Diagnostics {
		if d.Level == "error" {
			code = 1
		}
	}
	if asJSON {
		codificarJSON(out, rep)
		return code
	}
	imprimirDiagsCambio(out, rep.Diagnostics)
	for _, c := range rep.Changes {
		fmt.Fprintf(out, "%s  %s %s %s (pack %s, %s)  %s\n", c.ID, c.Op, c.Kind, c.Target, c.Pack, c.Status, c.Effect)
		for _, kv := range [][2]string{{"rationale", c.Rationale}, {"predicted", c.PredictedImpact}, {"observed", c.ObservedImpact}} {
			if kv[1] != "" {
				fmt.Fprintf(out, "  %s: %s\n", kv[0], kv[1])
			}
		}
		for _, bl := range c.Blocks {
			id := bl.ID
			if id == "" {
				id = "·"
			}
			fmt.Fprintf(out, "  block %s:%d  @%s %s\n", bl.File, bl.Line, bl.Type, id)
		}
		if len(c.Packs) > 0 {
			fmt.Fprintf(out, "  packs %s\n", strings.Join(c.Packs, ", "))
		}
		for _, v := range c.Views {
			fmt.Fprintf(out, "  views %s: %s\n", v.File, strings.Join(v.Views, ", "))
		}
		for _, ct := range c.Citations {
			st := ""
			if ct.StaleOnMigrate {
				st = " · stale after fmt --canonical"
			}
			fmt.Fprintf(out, "  citation %s:%d:%d  %s (%s%s)\n", ct.File, ct.Line, ct.Column, ct.Anchor, ct.Status, st)
		}
	}
	for _, g := range rep.Problems {
		fmt.Fprintf(out, "problem %s: %s\n", g.Problem, strings.Join(g.Changes, ", "))
	}
	return code
}

// grave: a schema check finding that fails the check. Deprecation warnings (LND-CHG-101/102)
// never do; under --strict, new uses of a retired name are reported apart and do.
func grave(code string) bool {
	return code != esquema.DiagObsoleto && code != esquema.DiagRetirado
}
