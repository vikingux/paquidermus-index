// gentipos reescribe los bloques @tipo de esquema/lnd-esquema.lnd desde la tabla única
// internal/lnd/lexico.json: «nombre:» pasa al canónico inglés y el nombre español
// queda como primer «alias:». Conserva ids, familia, facetas, spec y los demás alias.
//
//	go run ./esquema/gentipos esquema/lnd-esquema.lnd
package main

import (
	"fmt"
	"os"

	"paquidermus/esquema"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "uso: gentipos RUTA/lnd-esquema.lnd")
		os.Exit(1)
	}
	src, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	out, n := esquema.ReescribirTipos(string(src))
	if err := os.WriteFile(os.Args[1], []byte(out), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%s: %d tipos reescritos\n", os.Args[1], n)
}
