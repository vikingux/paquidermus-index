package indice

// Timeline: the events of one block (e.g. a shipment) in date order, from the index only.
// Sources, all generic (no type is hard-coded except the field names below):
//   - the block's own date fields (etd, atd, eta, eta_original, ata);
//   - every block that points to it with a relation (not a mere mention): its «date:», plus
//     its «event:» / «location:» when it has them (a @milestone, a @customs, an alert…);
//   - each «event: DATE — text» line of a block that points to it (a @timeline);
//   - with changes, the index's change events of all those blocks (scan time).
// Entries without a date go last. The order is stable: date, then source, then id.

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"time"

	"paquidermus/internal/lnd"
)

// TimelineEntry: one dated item.
type TimelineEntry struct {
	Date     string `json:"date"`
	Kind     string `json:"kind"` // field | milestone | event | change | the block type
	Event    string `json:"event,omitempty"`
	Text     string `json:"text,omitempty"`
	Location string `json:"location,omitempty"`
	ID       string `json:"id,omitempty"`
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Anchor   string `json:"anchor,omitempty"`
}

// TimelineResult: the subject and its entries.
type TimelineResult struct {
	Subject Resultado       `json:"subject"`
	Entries []TimelineEntry `json:"entries"`
}

var camposFechaPropios = []string{"etd", "atd", "eta_original", "eta", "ata"}

var reFechaLinea = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}(?:[ T]\d{2}:\d{2})?)\s*(?:—|–|-|:|·)?\s*(.*)$`)

// fechaDe: the leading ISO date (and time) of v, or "".
func fechaDe(v string) string {
	if m := reFechaLinea.FindStringSubmatch(strings.TrimSpace(v)); m != nil {
		return strings.Replace(m[1], "T", " ", 1)
	}
	return ""
}

type propsTL []lnd.Prop

// get: first value whose key is «want» (English canonical) by the lexicon or by the schema.
func (w *Workspace) getTL(ps propsTL, want string) string {
	vs := w.allTL(ps, want)
	if len(vs) == 0 {
		return ""
	}
	return vs[0]
}

func (w *Workspace) allTL(ps propsTL, want string) []string {
	var out []string
	for _, p := range ps {
		if lnd.CampoCanon(p.K) == want || w.Esq.CampoCanon(p.K) == w.Esq.CampoCanon(want) {
			out = append(out, strings.TrimSpace(p.V))
		}
	}
	return out
}

// Timeline builds the timeline of block id («doc#id» also works). withChanges adds the index's
// change events. ok=false if no such block.
func (w *Workspace) Timeline(id string, withChanges bool) (TimelineResult, bool, error) {
	return w.TimelineOpts(id, withChanges, ReadOpts{})
}

// TimelineOpts is Timeline with shared read options. A hidden subject looks missing.
func (w *Workspace) TimelineOpts(id string, withChanges bool, o ReadOpts) (TimelineResult, bool, error) {
	res := TimelineResult{Entries: []TimelineEntry{}}
	bs, err := w.GetOpts(id, o)
	if err != nil || len(bs) == 0 {
		return res, false, err
	}
	res.Subject = bs[0]
	sub := res.Subject
	var sp string
	w.DB.QueryRow("SELECT props FROM bloque WHERE ruta=? AND linea=?", sub.Ruta, sub.Linea).Scan(&sp)
	var ps propsTL
	json.Unmarshal([]byte(sp), &ps)
	for _, k := range camposFechaPropios {
		for _, v := range w.allTL(ps, k) {
			if d := fechaDe(v); d != "" {
				res.Entries = append(res.Entries, TimelineEntry{Date: d, Kind: "field", Event: k, ID: sub.ID, File: sub.Ruta, Line: sub.Linea})
			}
		}
	}
	type rel struct {
		ruta, id, tipo, props, titulo, ancla string
		linea                                int
	}
	rows, err := w.DB.Query(`SELECT DISTINCT b.ruta, coalesce(b.id,''), b.tipo, b.props, coalesce(b.titulo,''), coalesce(b.ancla,''), b.linea
		FROM rel r JOIN bloque b ON b.n = r.n
		WHERE r.tipo <> 'menciona' AND (r.destino = ? OR r.destino LIKE ? ESCAPE '\')`+andVis(o.IncludeHidden, "b")+` ORDER BY b.ruta, b.linea`, sub.ID, "%#"+escLike(sub.ID))
	if err != nil {
		return res, true, err
	}
	var rels []rel
	for rows.Next() {
		var x rel
		rows.Scan(&x.ruta, &x.id, &x.tipo, &x.props, &x.titulo, &x.ancla, &x.linea)
		rels = append(rels, x)
	}
	rows.Close()
	ids := map[string]bool{sub.Ruta + "\x00" + sub.ID: true}
	for _, x := range rels {
		if x.ruta == sub.Ruta && x.id == sub.ID {
			continue
		}
		ids[x.ruta+"\x00"+x.id] = true
		var p propsTL
		json.Unmarshal([]byte(x.props), &p)
		anc := ""
		if x.id != "" {
			anc = x.ruta + "#" + x.id + "@" + x.ancla
		}
		evs := w.allTL(p, "event")
		fecha := fechaDe(w.getTL(p, "date"))
		lineas := 0
		for _, ev := range evs { // «event: DATE — text» lines (a @timeline)
			if m := reFechaLinea.FindStringSubmatch(ev); m != nil {
				lineas++
				res.Entries = append(res.Entries, TimelineEntry{Date: strings.Replace(m[1], "T", " ", 1), Kind: "event", Text: m[2], ID: x.id, File: x.ruta, Line: x.linea, Anchor: anc})
			}
		}
		if lineas > 0 && fecha == "" {
			continue
		}
		e := TimelineEntry{Date: fecha, Kind: x.tipo, Text: x.titulo, Location: w.getTL(p, "location"), ID: x.id, File: x.ruta, Line: x.linea, Anchor: anc}
		if len(evs) > 0 && lineas == 0 {
			e.Event = evs[0]
		}
		res.Entries = append(res.Entries, e)
	}
	if withChanges {
		rows, err := w.DB.Query("SELECT n, ruta, coalesce(id,''), cambio, ts FROM evento ORDER BY n")
		if err != nil {
			return res, true, err
		}
		for rows.Next() {
			var e Evento
			rows.Scan(&e.N, &e.Ruta, &e.ID, &e.Cambio, &e.TS)
			e.Cambio = cambioPublico(e.Cambio)
			if e.ID != "" && ids[e.Ruta+"\x00"+e.ID] {
				res.Entries = append(res.Entries, TimelineEntry{Date: time.Unix(e.TS, 0).Format("2006-01-02 15:04"), Kind: "change", Event: e.Cambio, ID: e.ID, File: e.Ruta})
			}
		}
		rows.Close()
	}
	orden := map[string]int{"field": 0, "event": 2, "change": 3}
	rank := func(k string) int {
		if r, ok := orden[k]; ok {
			return r
		}
		return 1
	}
	sort.SliceStable(res.Entries, func(i, j int) bool {
		a, z := res.Entries[i], res.Entries[j]
		if (a.Date == "") != (z.Date == "") {
			return a.Date != ""
		}
		if a.Date != z.Date {
			return a.Date < z.Date
		}
		if rank(a.Kind) != rank(z.Kind) {
			return rank(a.Kind) < rank(z.Kind)
		}
		if a.ID != z.ID {
			return a.ID < z.ID
		}
		return a.Line < z.Line
	})
	return res, true, nil
}
