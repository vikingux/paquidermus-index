package indice

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestFindCitations(t *testing.T) {
	src := "a: x.lnd#t-1@0123456789ab.\r\n`d/ñ.lnd#~2@abcdefABCDEF` [l](y.lnd#k@0123456789ab) «z.lnd#q@0123456789ab»\n" +
		"no: me#x@example.com, #tag@cafe, x.lnd#t@0123456789abz, x.lnd#t-1\nshort: x.lnd#t@abc"
	var got []string
	var pos []CitationPos
	for _, c := range findCitations(src) {
		got, pos = append(got, c.texto), append(pos, c.pos)
	}
	want := []string{"x.lnd#t-1@0123456789ab", "d/ñ.lnd#~2@abcdefABCDEF", "y.lnd#k@0123456789ab", "z.lnd#q@0123456789ab", "x.lnd#t@abc"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	if pos[0] != (CitationPos{1, 4}) || pos[1] != (CitationPos{2, 2}) || pos[3] != (CitationPos{2, 54}) || pos[4] != (CitationPos{4, 8}) {
		t.Fatalf("%+v", pos)
	}
	if SidecarPath("a/b.plan.lnd") != "a/b.plan.citations.json" {
		t.Fatal(SidecarPath("a/b.plan.lnd"))
	}
}

// The resolve result and change events serialize with English keys and change values only.
func TestJSONKeysEnglish(t *testing.T) {
	r := Resolution{Anchor: "a.lnd#x@0123456789ab", Status: AnchorMissing,
		Block:     &Resultado{Ruta: "a.lnd", Linea: 1, ID: "x", Tipo: "task", Familia: "f", Titulo: "t", Extracto: "e", Puntaje: 1, Texto: "s", Anchor: "a", AnchorStatus: "stale"},
		Tombstone: &Change{Evento: Evento{N: 1, Ruta: "a.lnd", ID: "x", Cambio: ChangeTombstone, TS: 1}, Tombstone: true, Anchor: "a", AnchorStatus: "stale"}}
	b, _ := json.Marshal(r)
	var x struct{ Block, Tombstone map[string]any }
	json.Unmarshal(b, &x)
	keys := func(o map[string]any) []string {
		var k []string
		for s := range o {
			k = append(k, s)
		}
		sort.Strings(k)
		return k
	}
	if got := keys(x.Block); !reflect.DeepEqual(got, []string{"anchor", "anchor_status", "excerpt", "family", "id", "line", "path", "score", "text", "title", "type"}) {
		t.Fatalf("block keys %v", got)
	}
	if got := keys(x.Tombstone); !reflect.DeepEqual(got, []string{"anchor", "anchor_status", "change", "id", "n", "path", "tombstone", "ts"}) {
		t.Fatalf("tombstone keys %v", got)
	}
	for es, en := range map[string]string{"archivo_alta": "file_added", "alta": "added", "cambio": "changed", "baja": "deleted", "archivo_baja": "file_deleted"} {
		if cambioPublico(es) != en {
			t.Fatalf("%s → %s", es, cambioPublico(es))
		}
	}
}

// Every JSON object the CLI and MCP print has English keys (round 2: rel, scan, stats, lane 0,
// embed, verify). Values from the schema or the data (families, relation types, status
// values used as map keys in lane 0 «state»/«counts») are not keys of the format and stay.
func TestJSONKeysEnglishRound2(t *testing.T) {
	spanish := map[string]bool{}
	for _, k := range strings.Fields("sentido tipo campo otro ruta linea existe anclas_viejas archivos bloques conid relaciones facetas eventos rotas portipo porfamilia desconocidos bytesdb esquemaversion esquemahash vectores nombre sincambios cambiados nuevos borrados avisos opcion puntaje pregunta estado elegida reabrir_si opciones candidatas respuestas titulo entrega prioridad fase texto valor unidad etiqueta iguales modelo duracion desdecero incremental_ origen objetivo relacion nota") {
		spanish[k] = true
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, y := range x {
				if spanish[strings.ToLower(k)] || k != strings.ToLower(k) {
					t.Errorf("%s: key %q", path, k)
				}
				if path == "lane0.state" || path == "lane0.counts" {
					k = "*" // status values as map keys
				}
				walk(path+"."+k, y)
			}
		case []any:
			for _, y := range x {
				walk(path, y)
			}
		}
	}
	check := func(name string, v any) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var x any
		json.Unmarshal(b, &x)
		walk(name, x)
	}
	check("rel", []Enlace{{Sentido: DirOut, Tipo: "t", Campo: "c", Otro: "o", Ruta: "r", Linea: 1, Existe: true, Anchor: "a", AnchorStatus: "s"}})
	check("stats", Estadisticas{AnclasViejas: 1, SchemaDiags: 1, PorTipo: []Conteo{{"task", 1}}, PorFamilia: []Conteo{{"f", 1}}, Desconocidos: []Conteo{{"x", 1}}})
	check("scan", Resumen{Eventos: []Evento{{N: 1}}, Avisos: []Warning{{File: "f", ID: "i", Code: "c", Message: "m"}}})
	check("embed", ResumenEmb{})
	check("verify", Verificacion{})
	d := C0Decision{ID: "d", Doc: "x", Pregunta: "q", Estado: "open", Elegida: "e", Puntaje: "1", ReabrirSi: "r", Opciones: []C0Opcion{{"a", "1"}}, Candidatas: []string{"a"}}
	check("lane0", Lane0Result{Counts: map[string]int{"hecho": 1}, State: map[string][]C0Task{"hecho": {{ID: "t"}}}, Decisions: []C0Decision{d}, OpenDecisions: []C0Decision{d},
		Conflicts: []C0Conflicto{{Pregunta: "q", Respuestas: []C0Respuesta{{ID: "i", Doc: "d", Elegida: "e", Puntaje: "1"}}}}, Next: &C0Next{ID: "n"}, Metrics: []C0Metrica{{ID: "m"}},
		Matches: []C0Match{{Doc: "d"}}, WithoutEvidence: []C0Ref{{ID: "i"}}})
	check("timeline", TimelineResult{Subject: Resultado{Author: &BlockAuthor{Commit: "c"}}, Entries: []TimelineEntry{{Date: "d"}}})
	check("schema_check", SchemaDiag{})
	check("changes", ChangesResult{Changes: []Change{{Author: &BlockAuthor{Name: "n"}}}})
}
