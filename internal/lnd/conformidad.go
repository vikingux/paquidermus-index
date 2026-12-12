package lnd

// Conformidad: observa lo que este parser hace con cada caso de tests/conformance/fixtures.json
// (el formato del kit Node). La comparación con lo esperado vive en Comparar, y el mismo
// formato de observación lo emiten los adaptadores Python y Node (conformidad.py).

import "strings"

// Caso de fixtures.json.
type Caso struct {
	ID     string         `json:"id"`
	Level  string         `json:"level"`
	Source string         `json:"source"`
	Verify *bool          `json:"verify,omitempty"`
	Packs  []Pack         `json:"packs,omitempty"`
	Expect map[string]any `json:"expect"`
}

// Fixtures es el archivo completo.
type Fixtures struct {
	Version int    `json:"version"`
	Profile string `json:"profile"`
	Cases   []Caso `json:"cases"`
}

// DiagObs: código y nivel.
type DiagObs struct {
	Code  string `json:"code"`
	Level string `json:"level"`
}

// Observacion de un caso.
type Observacion struct {
	Title   *string                   `json:"title"`
	Blocks  int                       `json:"blocks"`
	IDs     []string                  `json:"ids"`
	Diags   []DiagObs                 `json:"diagnostics"`
	Props   map[string]map[string]any `json:"props"`
	Hashes  map[string]string         `json:"hashes"`
	Resolve map[string]string         `json:"resolve"`
	Types   map[string]string         `json:"types"` // id → tipo canónico (inglés)
	Packs   *ResultadoPacks           `json:"packs,omitempty"`
}

// Observar parsea el caso con el borrador 1.4 activo si el archivo de fixtures declara lnd-1.4.
func Observar(c Caso, perfil string) Observacion {
	b14 := false
	if a, b, ok := PerfilNum(perfil); ok && (a > 1 || b >= 4) {
		b14 = true
	}
	d := ParseCon(c.Source, Opciones{Borrador14: b14})
	o := Observacion{IDs: []string{}, Diags: []DiagObs{}, Props: map[string]map[string]any{}, Hashes: map[string]string{}, Resolve: map[string]string{}, Types: map[string]string{}}
	if t := d.Titulo(); t != "" {
		o.Title = &t
	}
	for _, x := range append(append([]Diag{}, d.Diags...), d.Estructura()...) {
		o.Diags = append(o.Diags, DiagObs{x.Codigo, x.Nivel})
	}
	for i := range d.Bloques {
		b := &d.Bloques[i]
		if b.Tipo == "md" {
			continue
		}
		o.Blocks++
		k := b.ID
		o.IDs = append(o.IDs, k) // bloque sin id: "" (la clave sintética tipo-N es de «lnd: 2»)
		if _, ya := o.Props[k]; ya {
			continue // id duplicado: el primero manda, como en el kit
		}
		ps := map[string]any{}
		for _, p := range b.Props {
			var v any = p.V
			if p.Multi { // valor «clave::» como lista de líneas (forma del kit)
				v = strings.Split(p.V, "\n")
			}
			if old, ok := ps[p.K]; ok {
				if l, ok := old.([]any); ok {
					ps[p.K] = append(l, v)
				} else {
					ps[p.K] = []any{old, v}
				}
			} else {
				ps[p.K] = v
			}
		}
		o.Props[k] = ps
		o.Hashes[k] = d.HashAncla(b)
		o.Types[k] = b.Canon
	}
	if r, ok := c.Expect["resolve"].(map[string]any); ok {
		for cita := range r {
			o.Resolve[cita] = ResolverCita(d, "", cita)
		}
	}
	if c.Packs != nil {
		v := c.Verify == nil || *c.Verify
		r := CargarPacks(c.Packs, v)
		o.Packs = &r
	}
	return o
}

// Rechazados: casos que exigen algo de «lnd: 2» (descartado el 2026-11-11). Se
// corren y se informan, pero su fallo no rompe la conformidad. Si un caso así pasa, es que
// «lnd: 2» se coló en el parser.
var Rechazados = map[string]string{"L0-03-ids": "lnd: 2 (@tipo #id y clave sintética tipo-N, SPEC.md raíz del kit §4.1)"}

// Equivalencias de códigos entre los fixtures (borrador 1.4) y lnd-1.3 §9. Solo se usan en
// el modo «equivalente»; el modo «estricto» compara los códigos tal cual.
//
//	LND-STR-003 (fixture L0-05, multilínea sin cerrar) ≡ LND-SYN-002 (1.3)
//	LND-ESQ-010 (fixture L0-07, id duplicado)          ≡ LND-ESQ-001 (1.3)
//
// En 1.4 §5.2 ESQ-010 es «nombre ambiguo entre packs» y en 1.4 §22 ESQ-001 es «bloque
// desconocido»: los dos códigos chocan con 1.3. Ver NOTAS_crimeo_1111.lnd.
var Equivalencias = map[string]string{"LND-STR-003": "LND-SYN-002", "LND-ESQ-010": "LND-ESQ-001"}

// codigosParseo: lo que un caso L0 (parseo, 1.3 §1–§5) puede exigir en modo equivalente.
func codigoDeParseo(c string) bool {
	return strings.HasPrefix(c, "LND-SYN-") || strings.HasPrefix(c, "LND-STR-") ||
		c == "LND-ESQ-001" || c == "LND-ESQ-003" || c == "LND-ESQ-004" || c == "LND-ESQ-010"
}

func ordenados(xs []string) string {
	c := append([]string{}, xs...)
	for i := range c {
		for j := i + 1; j < len(c); j++ {
			if c[j] < c[i] {
				c[i], c[j] = c[j], c[i]
			}
		}
	}
	return strings.Join(c, ",")
}

func igualJSON(a, b any) bool {
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		if !ok {
			if ys, ok2 := b.([]string); ok2 {
				y = make([]any, len(ys))
				for i := range ys {
					y[i] = ys[i]
				}
			} else {
				return false
			}
		}
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if !igualJSON(x[i], y[i]) {
				return false
			}
		}
		return true
	case []string:
		y := make([]any, len(x))
		for i := range x {
			y[i] = x[i]
		}
		return igualJSON(b, y)
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case nil:
		return b == nil
	}
	return false
}

// Comparar devuelve las diferencias entre lo esperado y lo observado. estricto=false aplica
// Equivalencias y, en casos L0, ignora diagnósticos fuera del parseo; info nunca cuenta.
func Comparar(c Caso, o Observacion, estricto bool) []string {
	var f []string
	e := c.Expect
	mapa := func(x string) string {
		if !estricto {
			if y, ok := Equivalencias[x]; ok {
				return y
			}
		}
		return x
	}
	if v, ok := e["title"].(string); ok && (o.Title == nil || *o.Title != v) {
		f = append(f, "title")
	}
	if v, ok := e["blocks"].(float64); ok && int(v) != o.Blocks {
		f = append(f, "blocks")
	}
	if v, ok := e["ids"].([]any); ok && !igualJSON(v, o.IDs) {
		f = append(f, "ids")
	}
	if v, ok := e["diagnostics"].([]any); ok {
		var want, got []string
		for _, x := range v {
			want = append(want, mapa(x.(string)))
		}
		for _, x := range o.Diags {
			if x.Level == "info" || (!estricto && c.Level == "L0" && !codigoDeParseo(x.Code)) {
				continue
			}
			got = append(got, mapa(x.Code))
		}
		if ordenados(want) != ordenados(got) {
			f = append(f, "diagnostics: got ["+ordenados(got)+"] want ["+ordenados(want)+"]")
		}
	}
	if v, ok := e["props"].(map[string]any); ok {
		for id, pv := range v {
			for k, want := range pv.(map[string]any) {
				if !igualJSON(want, o.Props[id][k]) {
					f = append(f, "props "+id+"."+k)
				}
			}
		}
	}
	if v, ok := e["hashes"].(map[string]any); ok {
		for id, h := range v {
			if o.Hashes[id] != h {
				f = append(f, "hash "+id+": "+o.Hashes[id])
			}
		}
	}
	if v, ok := e["types"].(map[string]any); ok {
		for id, t := range v {
			if o.Types[id] != t {
				f = append(f, "type "+id+": "+o.Types[id])
			}
		}
	}
	if v, ok := e["resolve"].(map[string]any); ok {
		for cita, st := range v {
			if o.Resolve[cita] != st {
				f = append(f, "resolve «"+cita+"»: "+o.Resolve[cita])
			}
		}
	}
	if c.Packs != nil {
		var want, got []string
		if v, ok := e["errors"].([]any); ok {
			for _, x := range v {
				want = append(want, x.(string))
			}
		}
		if o.Packs != nil {
			for _, x := range o.Packs.Errores {
				got = append(got, x.Code)
			}
		}
		if ordenados(want) != ordenados(got) {
			f = append(f, "errors: ["+ordenados(got)+"]")
		}
		if v, ok := e["tipos"].(map[string]any); ok {
			if o.Packs == nil || len(v) != len(o.Packs.Tipos) {
				f = append(f, "tipos")
			} else {
				for k, p := range v {
					if o.Packs.Tipos[k] != p {
						f = append(f, "tipos "+k)
					}
				}
			}
		}
	}
	return f
}
