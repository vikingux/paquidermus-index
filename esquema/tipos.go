package esquema

// Nombres de tipo del registro: canónico inglés, español como alias. Generado desde la
// léxico único internal/lnd/lexico.json (go run ./esquema/gentipos esquema/lnd-esquema.lnd).

import (
	"strings"

	"paquidermus/internal/lnd"
)

// «nombre:» pasa al canónico inglés y el nombre español queda como primer «alias:».
// Conserva ids, familia, facetas, spec y los demás alias, en el mismo orden.
// ReescribirTipos es idempotente: correrla dos veces da el mismo texto.
func ReescribirTipos(src string) (string, int) {
	lines := strings.Split(src, "\n")
	var out []string
	n := 0
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, "canon: es") {
			out = append(out, "canon: en")
			continue
		}
		if !strings.HasPrefix(l, "@tipo ") {
			out = append(out, l)
			continue
		}
		j := i + 1
		for j < len(lines) && lines[j] != "@@" {
			j++
		}
		blk := lines[i+1 : j]
		var nombre string
		var alias []string
		for _, x := range blk {
			switch {
			case strings.HasPrefix(x, "nombre: "):
				nombre = strings.TrimSpace(x[len("nombre: "):])
			case strings.HasPrefix(x, "alias: "):
				alias = append(alias, strings.TrimSpace(x[len("alias: "):]))
			}
		}
		en := lnd.TipoCanon(nombre)
		es := lnd.TipoES(en)
		vistos := map[string]bool{en: true}
		var nuevos []string
		var deTabla []string
		for _, e := range lnd.TablaTipos {
			if e.EN == en {
				deTabla = e.Alias
			}
		}
		for _, a := range append(append([]string{es, nombre}, deTabla...), alias...) {
			if a != "" && !vistos[strings.ToLower(a)] && !lnd.EsReservado(a) { // «cita» deja de ser alias
				vistos[strings.ToLower(a)] = true
				nuevos = append(nuevos, a)
			}
		}
		// mismo orden que el original: los alias van donde estaba el primero (o tras familia)
		out = append(out, l)
		puestos := false
		poner := func() {
			if !puestos {
				for _, a := range nuevos {
					out = append(out, "alias: "+a)
				}
				puestos = true
			}
		}
		for k, x := range blk {
			switch {
			case strings.HasPrefix(x, "nombre: "):
				out = append(out, "nombre: "+en)
			case strings.HasPrefix(x, "alias: "):
				poner()
			default:
				out = append(out, x)
				if len(alias) == 0 && strings.HasPrefix(x, "familia: ") {
					poner()
				}
			}
			if k == len(blk)-1 {
				poner()
			}
		}
		if en != nombre || len(nuevos) != len(alias) {
			n++
		}
		i = j - 1
	}
	return strings.Join(out, "\n"), n
}
