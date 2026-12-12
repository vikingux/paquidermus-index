package main

import (
	"fmt"
	"strings"
)

func cmdSummary(cwd string, rest []string, a args) {
	w := abrir(cwd)
	refrescar(w)
	fs, err := w.Summaries(rest, a.b("blocks"), a.b("include-hidden"))
	if err != nil {
		fallar(err)
	}
	if len(fs) == 0 && len(rest) > 0 {
		fallar(fmt.Errorf("no indexed file matches %s", strings.Join(rest, " ")))
	}
	if a.b("json") {
		imprimirJSON(fs)
		return
	}
	for _, f := range fs {
		fmt.Printf("%s\n  %s\n", f.Path, strings.ReplaceAll(f.Summary, "\n", "\n  "))
		for _, b := range f.BlockSummaries {
			fmt.Printf("    %s [%s]\n      %s\n", b.Anchor, b.Type, strings.ReplaceAll(b.Summary, "\n", "\n      "))
		}
	}
}
