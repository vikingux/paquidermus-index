package esquema

// Packs de ontología incluidos en el binario (borrador lnd-1.4 §6). No se cargan solos: un
// proyecto los activa con «paquidermus schema install ID», que copia el .lnd a
// .paquidermus/packs/, y «paquidermus schema lock», que fija su sha256 en pack.lock.

import (
	"embed"
	"path"
	"sort"
	"strings"

	"paquidermus/internal/lnd"
)

//go:embed packs/*.lnd
var packsFS embed.FS

// PackIncluido: un pack del binario.
type PackIncluido struct {
	ID      string   `json:"id"`
	Alias   []string `json:"alias,omitempty"`
	Version string   `json:"version"`
	Status  string   `json:"status,omitempty"`
	Spec    string   `json:"spec,omitempty"`
	Types   []string `json:"types"`
	Source  string   `json:"-"`
}

// PacksIncluidos devuelve los packs del binario, por id.
func PacksIncluidos() []PackIncluido {
	ents, _ := packsFS.ReadDir("packs")
	var out []PackIncluido
	for _, e := range ents {
		b, err := packsFS.ReadFile(path.Join("packs", e.Name()))
		if err != nil {
			continue
		}
		p := PackIncluido{ID: strings.TrimSuffix(e.Name(), ".lnd"), Source: string(b)}
		for _, bl := range lnd.Parse(p.Source).Bloques {
			switch bl.Canon {
			case "pack":
				if id := bl.Get("id"); id != "" {
					p.ID = id
				}
				p.Alias, p.Version, p.Status, p.Spec = bl.GetAll("alias"), bl.Get("version"), bl.Get("status"), bl.Get("spec")
			case "type":
				p.Types = append(p.Types, bl.Get("name"))
			}
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PackIncluidoPor busca un pack del binario por id o alias («logistica» → logistics).
func PackIncluidoPor(nombre string) (PackIncluido, bool) {
	nombre = strings.ToLower(strings.TrimSpace(nombre))
	for _, p := range PacksIncluidos() {
		if p.ID == nombre {
			return p, true
		}
		for _, a := range p.Alias {
			if strings.ToLower(a) == nombre {
				return p, true
			}
		}
	}
	return PackIncluido{}, false
}
