// Subcomandos de herramientas: arbol, links, keys y baseline.
// Son el equivalente en Go de los scripts de lnd-format (lnd_check_v12.py
// --arbol/--links, lnd_keys.py y lnd_baseline.py), para que todo el flujo del
// formato sea un solo binario sin Python.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"paquidermus/internal/lnd"
)

// ---- arbol ----

// NodoArbol es un bloque del árbol normalizado (ids canónicos, independiente
// del idioma de las claves): la base de la prueba de paridad.
type NodoArbol struct {
	Tipo        string                 `json:"tipo"`
	ID          string                 `json:"id"`
	Props       map[string]interface{} `json:"props"`
	Cuerpo      []string               `json:"body"`
	Comentarios []string               `json:"comments"`
}

// ArbolJSON es la salida de `lnd arbol`.
type ArbolJSON struct {
	Intro       []string    `json:"intro"`
	Comentarios []string    `json:"comments"`
	Items       []NodoArbol `json:"items"`
}

// Arbol construye el árbol normalizado de un documento.
func Arbol(src string) ArbolJSON {
	doc := lnd.Parse(src)
	out := ArbolJSON{
		Intro:       doc.Intro,
		Comentarios: doc.Comentarios,
		Items:       []NodoArbol{},
	}
	if out.Intro == nil {
		out.Intro = []string{}
	}
	if out.Comentarios == nil {
		out.Comentarios = []string{}
	}
	for _, b := range doc.Bloques {
		tipo := b.Canon
		if tipo == "" {
			tipo = b.Tipo
		}
		props := map[string]interface{}{}
		for _, p := range b.Props {
			clave := p.K
			if c := lnd.CampoCanon(p.K); c != "" {
				clave = c
			}
			if previo, ok := props[clave]; ok {
				if lista, es := previo.([]string); es {
					props[clave] = append(lista, p.V)
				} else {
					props[clave] = []string{fmt.Sprint(previo), p.V}
				}
				continue
			}
			props[clave] = p.V
		}
		cuerpo := b.Cuerpo
		if cuerpo == nil {
			cuerpo = []string{}
		}
		coms := b.Comentarios
		if coms == nil {
			coms = []string{}
		}
		out.Items = append(out.Items, NodoArbol{
			Tipo: tipo, ID: b.ID, Props: props, Cuerpo: cuerpo, Comentarios: coms,
		})
	}
	return out
}

func cmdArbol(argv []string, out, errw io.Writer) int {
	var files []string
	for _, a := range argv {
		if strings.HasPrefix(a, "-") {
			fmt.Fprintf(errw, "flag desconocido: %s\n", a)
			return 2
		}
		files = append(files, a)
	}
	if len(files) == 0 {
		fmt.Fprint(errw, "uso: lnd arbol ARCHIVO...\n")
		return 2
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintf(errw, "%s: %v\n", f, err)
			return 2
		}
		if err := enc.Encode(Arbol(string(raw))); err != nil {
			fmt.Fprintf(errw, "json: %v\n", err)
			return 2
		}
	}
	return 0
}

// ---- links ----

var (
	reIDComentario = regexp.MustCompile(`^\s*id[:：]\s*([\w.-]+)`)
	reEnlace       = regexp.MustCompile(`@\(([\w.-]+)(?:#([\w.-]+))?\)`)
)

type resultadoLinks struct {
	Archivo      string           `json:"archivo"`
	Bloques      int              `json:"bloques"`
	Errores      int              `json:"errores"`
	Diagnosticos []lnd.RichDiag   `json:"diagnosticos"`
}

// idsEnlazables son los ids por los que se puede enlazar un documento:
// «// id:», el nombre del archivo y <carpeta>-<nombre>.
func idsEnlazables(ruta string, doc *lnd.Doc, base string) map[string]bool {
	ids := map[string]bool{}
	for _, c := range doc.Comentarios {
		if m := reIDComentario.FindStringSubmatch(c); m != nil {
			ids[m[1]] = true
		}
	}
	sinExt := strings.TrimSuffix(filepath.Base(ruta), filepath.Ext(ruta))
	ids[sinExt] = true
	ids[strings.ToLower(sinExt)] = true
	ids[strings.ReplaceAll(strings.ToLower(sinExt), "_", "-")] = true
	if filepath.Dir(ruta) != base {
		ids[strings.ToLower(filepath.Base(filepath.Dir(ruta)))+"-"+strings.ToLower(sinExt)] = true
	}
	return ids
}

func cmdLinks(argv []string, out, errw io.Writer) int {
	carpeta := "."
	for _, a := range argv {
		if !strings.HasPrefix(a, "-") {
			carpeta = a
		}
	}
	base, err := filepath.Abs(carpeta)
	if err != nil {
		fmt.Fprintf(errw, "links: %v\n", err)
		return 2
	}
	var fs []string
	filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(p), ".lnd") {
			fs = append(fs, p)
		}
		return nil
	})
	sort.Strings(fs)
	docs := map[string]*lnd.Doc{}
	idx := map[string]string{}
	for _, f := range fs {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		doc := lnd.Parse(string(raw))
		docs[f] = doc
		for id := range idsEnlazables(f, doc, base) {
			if _, ok := idx[id]; !ok {
				idx[id] = f
			}
		}
	}
	var out2 []resultadoLinks
	for _, f := range fs {
		doc := docs[f]
		res := resultadoLinks{Archivo: f, Diagnosticos: []lnd.RichDiag{}}
		local := map[string]bool{}
		for _, b := range doc.Bloques {
			if b.ID != "" {
				local[b.ID] = true
			}
			if b.Tipo != "md" {
				res.Bloques++
			}
		}
		for _, b := range doc.Bloques {
			texto := strings.Join(b.Cuerpo, "\n") + "\n"
			for _, p := range b.Props {
				texto += p.V + "\n"
			}
			for _, m := range reEnlace.FindAllStringSubmatch(texto, -1) {
				d, bl := m[1], m[2]
				if bl == "" && local[d] {
					continue
				}
				g, ok := idx[d]
				if !ok {
					res.Diagnosticos = append(res.Diagnosticos, lnd.RichDiag{
						Linea: b.Linea, Columna: 1, Nivel: "aviso", Codigo: "LND-REF-006",
						Mensaje: fmt.Sprintf("documento «%s» no está en la carpeta (enlace roto)", d),
					})
					continue
				}
				dg := docs[g]
				if mv := bloqueMoved(dg); mv != nil {
					nuevo := valorProp(mv, "moved_to")
					res.Diagnosticos = append(res.Diagnosticos, lnd.RichDiag{
						Linea: b.Linea, Columna: 1, Nivel: "info", Codigo: "LND-REF-008",
						Mensaje: fmt.Sprintf("«%s» es una lápida: apunta a «%s»", d, nuevo),
					})
					if g2, ok := idx[nuevo]; ok {
						g, dg = g2, docs[g2]
					}
				}
				if bl != "" && !tieneID(dg, bl) {
					rel, _ := filepath.Rel(base, g)
					res.Diagnosticos = append(res.Diagnosticos, lnd.RichDiag{
						Linea: b.Linea, Columna: 1, Nivel: "aviso", Codigo: "LND-REF-007",
						Mensaje: fmt.Sprintf("bloque «%s» no existe en «%s»", bl, rel),
					})
				}
			}
		}
		for _, d := range res.Diagnosticos {
			if d.Nivel == "error" {
				res.Errores++
			}
		}
		out2 = append(out2, res)
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", " ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(out2)
	errs := 0
	for _, r := range out2 {
		errs += r.Errores
	}
	if errs > 0 {
		return 1
	}
	return 0
}

func bloqueMoved(d *lnd.Doc) *lnd.Bloque {
	for i := range d.Bloques {
		if d.Bloques[i].Tipo == "moved" && valorProp(&d.Bloques[i], "moved_to") != "" {
			return &d.Bloques[i]
		}
	}
	return nil
}

func valorProp(b *lnd.Bloque, clave string) string {
	for _, p := range b.Props {
		if p.K == clave || lnd.CampoCanon(p.K) == clave {
			return strings.TrimSpace(p.V)
		}
	}
	return ""
}

func tieneID(d *lnd.Doc, id string) bool {
	for _, b := range d.Bloques {
		if b.ID == id {
			return true
		}
	}
	return false
}

// ---- keys ----

func cmdKeys(argv []string, out, errw io.Writer) int {
	lang, escribir, verificar := "es", false, false
	var files []string
	for i := 0; i < len(argv); i++ {
		switch a := argv[i]; {
		case a == "--lang" && i+1 < len(argv):
			i++
			lang = strings.ToLower(argv[i])
		case strings.HasPrefix(a, "--lang="):
			lang = strings.ToLower(strings.TrimPrefix(a, "--lang="))
		case a == "-w" || a == "--write":
			escribir = true
		case a == "--verificar" || a == "--verify":
			verificar = true
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(errw, "flag desconocido: %s\n", a)
			return 2
		default:
			files = append(files, a)
		}
	}
	if len(files) == 0 {
		fmt.Fprint(errw, "uso: lnd keys --lang es|en|zh [-w] ARCHIVO... | lnd keys --verificar ARCHIVO...\n")
		return 2
	}
	if lang != "es" && lang != "en" && lang != "zh" {
		fmt.Fprintf(errw, "lnd keys: idioma no soportado %q (es|en|zh)\n", lang)
		return 2
	}
	salida := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintf(errw, "%s: %v\n", f, err)
			return 2
		}
		src := string(raw)
		if verificar {
			ok, detalle := verificarKeys(src)
			if !ok {
				fmt.Fprintf(out, "%s: %s\n", f, detalle)
				salida = 1
			} else {
				fmt.Fprintf(out, "%s: ok · idéntico\n", f)
			}
			continue
		}
		nuevo := rewrite(src, lang)
		if escribir {
			if err := os.WriteFile(f, []byte(nuevo), 0o644); err != nil {
				fmt.Fprintf(errw, "%s: %v\n", f, err)
				return 2
			}
			fmt.Fprintf(out, "%s: reescrito en %s\n", f, lang)
		} else {
			fmt.Fprint(out, nuevo)
		}
	}
	return salida
}

// verificarKeys hace la ida y vuelta es→en→zh→es byte a byte y comprueba que
// el árbol normalizado no cambia en ninguna de las versiones.
func verificarKeys(src string) (bool, string) {
	base := Arbol(src)
	x := rewrite(src, idiomaDeClaves(src))
	for _, lg := range []string{"es", "en", "zh", "es"} {
		x = rewrite(x, lg)
		if !igualArbol(base, Arbol(x)) {
			return false, "árbol distinto en " + lg
		}
	}
	if x != rewrite(src, idiomaDeClaves(src)) {
		return false, "la ida y vuelta no es idéntica byte a byte"
	}
	return true, ""
}

func idiomaDeClaves(src string) string {
	return lnd.DominantLanguage(src)
}

// rewrite lleva las palabras reservadas al idioma pedido (es|en|zh). Si algo
// falla, devuelve el texto tal cual: el llamante compara y lo detecta.
func rewrite(src, lang string) string {
	salida, _, err := lnd.Rewrite(src, lang)
	if err != nil {
		return src
	}
	return salida
}

func igualArbol(a, b ArbolJSON) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// ---- baseline ----

func cmdBaseline(argv []string, out, errw io.Writer) int {
	raiz, corte := ".", ""
	generar, verificar := false, false
	for i := 0; i < len(argv); i++ {
		switch a := argv[i]; {
		case a == "--generar" || a == "--generate":
			generar = true
		case a == "--verificar" || a == "--verify":
			verificar = true
		case a == "--raiz" && i+1 < len(argv):
			i++
			raiz = argv[i]
		case strings.HasPrefix(a, "--raiz="):
			raiz = strings.TrimPrefix(a, "--raiz=")
		case a == "--corte" && i+1 < len(argv):
			i++
			corte = argv[i]
		case strings.HasPrefix(a, "--corte="):
			corte = strings.TrimPrefix(a, "--corte=")
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(errw, "flag desconocido: %s\n", a)
			return 2
		}
	}
	if generar {
		if corte == "" {
			corte = time.Now().Format("2006-01-02")
		}
		b, err := lnd.GenerarBaseline(raiz, corte)
		if err != nil {
			fmt.Fprintf(errw, "baseline: %v\n", err)
			return 2
		}
		total := 0
		for _, m := range b.Archivos {
			total += m.Estricto
		}
		fmt.Fprintf(out, "%s: %d archivos con deuda, corte %s\n  total de avisos congelados: %d\n",
			lnd.NombreBaseline, len(b.Archivos), corte, total)
		return 0
	}
	if verificar {
		b, err := lnd.LeerBaseline(raiz)
		if err != nil {
			fmt.Fprintf(errw, "baseline: %v\n", err)
			return 2
		}
		tocados, err := b.VerificarBaseline(raiz)
		if err != nil {
			fmt.Fprintf(errw, "baseline: %v\n", err)
			return 2
		}
		for _, t := range tocados {
			fmt.Fprintf(out, "deuda heredada tocada: %s (estaba en el baseline y cambió)\n", t)
		}
		if len(tocados) > 0 {
			return 1
		}
		fmt.Fprintf(out, "%s: %d archivos congelados, ninguno cambió\n", lnd.NombreBaseline, len(b.Archivos))
		return 0
	}
	fmt.Fprint(errw, "uso: lnd baseline --generar|--verificar [--raiz DIR] [--corte FECHA]\n")
	return 2
}

var _ = sha256.Sum256
var _ = hex.EncodeToString
