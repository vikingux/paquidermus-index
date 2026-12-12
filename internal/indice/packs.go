package indice

// Packs de ontología como capa del esquema (borrador lnd-1.4 §6). El esquema efectivo es:
//
//	esquema embebido → packs de .paquidermus/packs/*.lnd por precedencia (menor primero; a
//	igual precedencia, por id) → .paquidermus/esquema.lnd (la capa del usuario manda).
//
// Cada pack pasa por lnd.CargarPacks (cabecera «@pack», «hash:» propio = sha256 sin esa
// línea; si no coincide no carga, LND-PACK-002, como el kit). Después se compara con
// .paquidermus/packs/pack.lock («id@version  sha256:HEX» por línea, §6.3): si el lock no
// coincide, el pack falla cerrado: sus tipos se indexan y se buscan, pero quedan en
// Esquema.NoValidables y se informa LND-PACK-002. Sin lock, el pack carga y se avisa
// «pack-lock-missing» hasta «paquidermus schema lock». El estado de los packs entra en el
// hash del esquema compuesto (meta esquema_hash), así que cambiar un pack o el lock re-deriva
// el índice sin re-parsear los .lnd. Los nombres de tipo de un pack se canonizan (inglés).

import (
	"fmt"
	"os"
	"paquidermus/internal/atomicfs"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"paquidermus/esquema"
	"paquidermus/internal/lnd"
)

const (
	PacksDir = "packs"
	LockPack = "pack.lock"

	LockOK       = "ok"
	LockSin      = "missing"  // sin línea en pack.lock (o sin pack.lock)
	LockDistinto = "mismatch" // LND-PACK-002: se indexa, no se valida
)

// EstadoPack: un pack del workspace tal como quedó cargado.
type EstadoPack struct {
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Archivo     string   `json:"file"`
	Sha256      string   `json:"sha256"`
	Precedencia float64  `json:"precedence"`
	Carga       bool     `json:"loaded"`
	Lock        string   `json:"lock"`
	Validable   bool     `json:"validatable"`
	Tipos       []string `json:"types,omitempty"` // canónicos (inglés) que este pack define
	Codigos     []string `json:"codes,omitempty"` // LND-PACK-001/002, LND-ESQ-010
	// Colisiones: aliases of this pack left unbound because the name already means something
	// else (registry, lexicon or another pack); they come with LND-ESQ-010.
	Colisiones []string `json:"alias_collisions,omitempty"`
}

// LeerLock: «id@version  sha256:HEX» → id@version → HEX. Líneas vacías y «#…» se ignoran.
func LeerLock(src string) map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || strings.HasPrefix(f[0], "#") {
			continue
		}
		out[f[0]] = strings.TrimPrefix(f[1], "sha256:")
	}
	return out
}

func clavePack(p EstadoPack) string { return p.ID + "@" + p.Version }

type packLeido struct {
	EstadoPack
	src string
}

// leerPacks lee y compone los packs del workspace; no escribe nada.
func leerPacks(raiz string) ([]packLeido, error) {
	dir := filepath.Join(raiz, Dir, PacksDir)
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var ps []packLeido
	var entrada []lnd.Pack
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".lnd") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		src := string(b)
		p := packLeido{src: src, EstadoPack: EstadoPack{Archivo: e.Name(), ID: strings.TrimSuffix(e.Name(), ".lnd"), Sha256: lnd.HashPack(src)}}
		for _, bl := range lnd.ParseCon(src, lnd.Opciones{Borrador14: true}).Bloques {
			if bl.Canon == "pack" {
				if id := bl.Get("id"); id != "" {
					p.ID = id
				}
				p.Version = bl.Get("version")
				p.Precedencia, _ = strconv.ParseFloat(bl.Get("precedencia"), 64)
				break
			}
		}
		ps = append(ps, p)
		entrada = append(entrada, lnd.Pack{Name: p.ID, Source: src})
	}
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].Precedencia != ps[j].Precedencia {
			return ps[i].Precedencia < ps[j].Precedencia
		}
		return ps[i].ID < ps[j].ID
	})
	res := lnd.CargarPacks(entrada, true)
	noCarga := map[string]string{} // LND-ESQ-010 se calcula en CargarEsquema, con nombres canónicos
	for _, e := range res.Errores {
		if e.Code == "LND-PACK-001" || e.Code == "LND-PACK-002" {
			noCarga[e.Pack] = e.Code
		}
	}
	lock := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(dir, LockPack)); err == nil {
		lock = LeerLock(string(b))
	}
	for i := range ps {
		p := &ps[i]
		otra := false // pack.lock pins this pack at another version (C7: 0.2.0 installed, lock at 0.1.0)
		for k := range lock {
			otra = otra || strings.HasPrefix(k, p.ID+"@")
		}
		switch h, ok := lock[clavePack(p.EstadoPack)]; {
		case !ok && otra:
			p.Lock = LockDistinto
		case !ok:
			p.Lock = LockSin
		case h == p.Sha256:
			p.Lock = LockOK
		default:
			p.Lock = LockDistinto
		}
		if c, ok := noCarga[p.ID]; ok { // «hash:» propio ausente o distinto: no carga (kit, L4)
			p.Codigos = append(p.Codigos, c)
			continue
		}
		p.Carga, p.Validable = true, p.Lock != LockDistinto
		if !p.Validable {
			p.Codigos = append(p.Codigos, "LND-PACK-002")
		}
	}
	return ps, nil
}

// CargarEsquema compone el esquema del workspace (embebido + packs + capa del usuario).
func CargarEsquema(raiz string) (*esquema.Esquema, []EstadoPack, error) {
	ps, err := leerPacks(raiz)
	capas := []string{esquema.Defecto}
	var estado []string
	for _, p := range ps {
		if p.Carga {
			capas = append(capas, p.src)
		}
		estado = append(estado, fmt.Sprintf("%s %s %s %v", clavePack(p.EstadoPack), p.Sha256, p.Lock, p.Carga))
	}
	if b, err := os.ReadFile(filepath.Join(raiz, Dir, "esquema.lnd")); err == nil {
		capas = append(capas, string(b))
	}
	if len(estado) > 0 { // el estado de los packs (lock incluido) entra en el hash compuesto
		capas = append(capas, "// packs: "+strings.Join(estado, " · ")+"\n")
	}
	e := esquema.Cargar(capas...)
	for i := range ps {
		p := &ps[i]
		if !p.Carga {
			continue
		}
		for _, bl := range lnd.Parse(p.src).Bloques {
			if bl.Canon != "type" {
				continue
			}
			n := bl.Get("nombre")
			if n == "" {
				n = bl.ID
			}
			c := e.TipoCanon(n)
			p.Tipos = append(p.Tipos, c)
			if !p.Validable {
				e.NoValidables[c] = p.ID
			}
		}
	}
	// LND-ESQ-010: dos packs de igual precedencia definen el mismo tipo. No se elige
	// (1.4 §5.2): ambos llevan el código y el tipo queda sin validar.
	for i := range ps {
		for j := i + 1; j < len(ps); j++ {
			a, b := &ps[i], &ps[j]
			if !a.Carga || !b.Carga || a.Precedencia != b.Precedencia {
				continue
			}
			for _, q := range a.Tipos {
				if slices.Contains(b.Tipos, q) {
					e.NoValidables[q] = a.ID + "," + b.ID
					for _, x := range []*packLeido{a, b} {
						if !slices.Contains(x.Codigos, "LND-ESQ-010") {
							x.Codigos = append(x.Codigos, "LND-ESQ-010")
						}
					}
				}
			}
		}
	}
	// LND-ESQ-010 also for an alias that would rebind a name (backlog «pack alias scoping»)
	for _, c := range e.Colisiones {
		for i := range ps {
			if ps[i].ID == c.Pack {
				ps[i].Colisiones = append(ps[i].Colisiones, c.String())
				if !slices.Contains(ps[i].Codigos, "LND-ESQ-010") {
					ps[i].Codigos = append(ps[i].Codigos, "LND-ESQ-010")
				}
			}
		}
	}
	out := make([]EstadoPack, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.EstadoPack)
	}
	return e, out, err
}

// EscribirLock escribe .paquidermus/packs/pack.lock con los packs que cargan (idempotente:
// mismo contenido ⇒ no reescribe). Devuelve las líneas escritas.
func EscribirLock(raiz string) ([]string, bool, error) {
	ps, err := leerPacks(raiz)
	if err != nil {
		return nil, false, err
	}
	var ls []string
	for _, p := range ps {
		if p.Carga {
			ls = append(ls, fmt.Sprintf("%s  sha256:%s", clavePack(p.EstadoPack), p.Sha256))
		}
	}
	sort.Strings(ls)
	txt := "# pack.lock · paquidermus schema lock · lnd-1.4 §6.3\n" + strings.Join(ls, "\n") + "\n"
	ruta := filepath.Join(raiz, Dir, PacksDir, LockPack)
	if b, err := os.ReadFile(ruta); err == nil && string(b) == txt {
		return ls, false, nil
	}
	if len(ps) == 0 {
		return nil, false, nil
	}
	return ls, true, atomicfs.WriteFile(ruta, []byte(txt), 0o644)
}
