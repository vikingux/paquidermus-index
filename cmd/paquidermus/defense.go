package main

import (
	"fmt"
	"sort"
	"strings"

	"paquidermus/internal/indice"
)

func imprimirDefensa(e indice.EstadoDefensa, json bool) {
	if json {
		imprimirJSON(e)
		return
	}
	fmt.Printf("memory defense: %s · kinds: %s\n", e.Mode, strings.Join(e.Kinds, ","))
	fmt.Printf("ledger: %d blocks redacted · %d blocked (not indexed)\n", e.Redacted, e.Blocked)
	for _, it := range e.Items {
		ks := make([]string, 0, len(it.Kinds))
		for k, n := range it.Kinds {
			ks = append(ks, fmt.Sprintf("%s×%d", k, n))
		}
		sort.Strings(ks)
		id := it.ID
		if id != "" {
			id = " #" + id
		}
		fmt.Printf("  %s %s:%d%s  %s\n", it.Action, it.File, it.Line, id, strings.Join(ks, " "))
	}
	if e.Mode == indice.DefensaOff && len(e.Items) == 0 {
		fmt.Println("off: set «memory_defense: redact» (or block) inside @config in .paquidermus/config.lnd to enable it")
	}
}
