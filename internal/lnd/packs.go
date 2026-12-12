package lnd

// Packs de ontología · borrador lnd-1.4 §6 (lo mínimo para los fixtures L4 del kit).
// Igual que tools/lnd-packs.mjs: hash sin líneas «hash:», precedencia, nombre ambiguo con la
// misma precedencia = LND-ESQ-010, pack con hash que no coincide = LND-PACK-002 (no carga),
// «@retira nombre» quita el tipo después de componer.

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
)

// Pack es un pack de entrada: nombre y fuente .lnd.
type Pack struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

// ErrorPack es un error de carga.
type ErrorPack struct {
	Code   string `json:"code"`
	Pack   string `json:"pack"`
	Nombre string `json:"nombre,omitempty"`
}

// ResultadoPacks: tipo → pack que lo define, y errores.
type ResultadoPacks struct {
	Tipos   map[string]string `json:"tipos"`
	Errores []ErrorPack       `json:"errores"`
}

var reLineaHash = regexp.MustCompile(`(?i)^\s*hash\s*:`)

// HashPack: sha256 del pack sin las líneas «hash:» y sin líneas vacías finales (CRLF → LF).
func HashPack(src string) string {
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	var ls []string
	for _, l := range strings.Split(src, "\n") {
		if !reLineaHash.MatchString(l) {
			ls = append(ls, l)
		}
	}
	for len(ls) > 0 && ls[len(ls)-1] == "" {
		ls = ls[:len(ls)-1]
	}
	h := sha256.Sum256([]byte(strings.Join(ls, "\n")))
	return hex.EncodeToString(h[:])
}

// CargarPacks compone los packs. verificar=false salta la comprobación de hash.
func CargarPacks(packs []Pack, verificar bool) ResultadoPacks {
	type cargado struct {
		id   string
		ok   bool
		prec float64
		doc  *Doc
	}
	type def struct {
		pack string
		prec float64
	}
	res := ResultadoPacks{Tipos: map[string]string{}, Errores: []ErrorPack{}}
	var cs []cargado
	for _, p := range packs {
		d := ParseCon(p.Source, Opciones{Borrador14: true})
		var meta *Bloque
		for i := range d.Bloques {
			if d.Bloques[i].Canon == "pack" {
				meta = &d.Bloques[i]
				break
			}
		}
		if meta == nil {
			res.Errores = append(res.Errores, ErrorPack{Code: "LND-PACK-001", Pack: p.Name})
			continue
		}
		id := meta.Get("id")
		if id == "" {
			id = p.Name
		}
		ok := !verificar || meta.Get("hash") == HashPack(p.Source)
		if !ok {
			res.Errores = append(res.Errores, ErrorPack{Code: "LND-PACK-002", Pack: id})
		}
		prec, _ := strconv.ParseFloat(meta.Get("precedencia"), 64)
		cs = append(cs, cargado{id, ok, prec, d})
	}
	defs := map[string]def{}
	nombre := func(b *Bloque) string {
		if n := b.Get("nombre"); n != "" {
			return n
		}
		return b.ID
	}
	for _, c := range cs {
		if !c.ok {
			continue
		}
		for i := range c.doc.Bloques {
			b := &c.doc.Bloques[i]
			if b.Canon != "type" {
				continue
			}
			n := nombre(b)
			prev, hay := defs[n]
			if hay && prev.prec == c.prec && prev.pack != c.id {
				res.Errores = append(res.Errores, ErrorPack{Code: "LND-ESQ-010", Pack: c.id, Nombre: n})
			} else if !hay || c.prec > prev.prec {
				defs[n] = def{c.id, c.prec}
			}
		}
	}
	for _, c := range cs {
		if !c.ok {
			continue
		}
		for i := range c.doc.Bloques {
			if b := &c.doc.Bloques[i]; b.Canon == "retire" {
				delete(defs, nombre(b))
			}
		}
	}
	for k, v := range defs {
		res.Tipos[k] = v.pack
	}
	return res
}
