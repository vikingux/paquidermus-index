// lnd (edición individual, Apache-2.0) — validación, formateo, @baul mono-destinatario y HTML con CSP hermética.
// Las funciones B2B/Gov/Teams (proyección por rol UCAN/Cerbos, multi-destinatario/HSM, DLP y firmado institucional) viven en paquidermus-core.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"paquidermus/internal/lnd"
)

const uso = `lnd (Apache-2.0, edición individual) — herramienta CLI para documentos LANDDY .lnd

Uso:
  lnd validate [--strict|--estricto] [--format text|json] [--hmac-key ARCHIVO] ARCHIVO...
  lnd validate --estricto-nuevo [--raiz DIR] ARCHIVO...   trinquete: perdona la deuda congelada en .lnd-baseline
  lnd arbol ARCHIVO...                                    árbol normalizado en JSON (ids canónicos)
  lnd links CARPETA                                       resuelve @(doc-id#bloque) entre los .lnd
  lnd keys --lang en|es|zh [-w] ARCHIVO...                reescribe palabras reservadas (o --verificar)
  lnd baseline --generar|--verificar [--raiz DIR] [--corte FECHA]
  lnd fmt [-w] [--check] [--indices] ARCHIVO...
  lnd baul seal --id ID --handle vault://... --politica "..." --recipient age1... --hmac-key ARCHIVO [--in ARCHIVO]
  lnd baul verify --hmac-key ARCHIVO ARCHIVO.lnd
  lnd export-html [--out ARCHIVO.html] ARCHIVO.lnd
  lnd render prompt [--catalog ARCHIVO.lnd]
  lnd render specstream [--format jsonl] ARCHIVO.lnd
  lnd render chat-cards --platform slack|teams ARCHIVO.lnd
  lnd render html [--out ARCHIVO.html] ARCHIVO.lnd
  lnd render init [--title TITULO] [ARCHIVO.lnd]
  lnd help
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(argv []string, out, errw io.Writer) int {
	if len(argv) == 0 || argv[0] == "help" || argv[0] == "-h" || argv[0] == "--help" {
		fmt.Fprint(out, uso)
		return 0
	}
	switch argv[0] {
	case "validate":
		return cmdValidate(argv[1:], out, errw)
	case "arbol":
		return cmdArbol(argv[1:], out, errw)
	case "links":
		return cmdLinks(argv[1:], out, errw)
	case "keys":
		return cmdKeys(argv[1:], out, errw)
	case "baseline":
		return cmdBaseline(argv[1:], out, errw)
	case "fmt":
		return cmdFmt(argv[1:], out, errw)
	case "baul":
		return cmdBaul(argv[1:], out, errw)
	case "export-html":
		return cmdExportHTML(argv[1:], out, errw)
	case "render":
		return cmdRender(argv[1:], out, errw)
	default:
		fmt.Fprintf(errw, "subcomando no disponible en edición individual: %s\n%s", argv[0], uso)
		return 2
	}
}

func readKeyFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return []byte(strings.TrimSpace(string(b))), nil
}

func cmdValidate(argv []string, out, errw io.Writer) int {
	strict, asJSON, estrictoNuevo := false, false, false
	raiz := "."
	var hmacKey []byte
	var files []string
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "--strict" || a == "--estricto":
			strict = true
		case a == "--estricto-nuevo":
			// trinquete: los avisos de archivos congelados en .lnd-baseline no
			// cuentan; lo nuevo o tocado sí. Un error nunca se perdona.
			strict, estrictoNuevo = true, true
		case a == "--raiz" && i+1 < len(argv):
			i++
			raiz = argv[i]
		case strings.HasPrefix(a, "--raiz="):
			raiz = strings.TrimPrefix(a, "--raiz=")
		case a == "--json":
			asJSON = true
		case a == "--format" && i+1 < len(argv):
			i++
			asJSON = argv[i] == "json"
		case strings.HasPrefix(a, "--format="):
			asJSON = strings.TrimPrefix(a, "--format=") == "json"
		case a == "--hmac-key" && i+1 < len(argv):
			i++
			k, err := readKeyFile(argv[i])
			if err != nil {
				fmt.Fprintf(errw, "hmac-key: %v\n", err)
				return 2
			}
			hmacKey = k
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(errw, "flag desconocido: %s\n", a)
			return 2
		default:
			files = append(files, a)
		}
	}
	if len(files) == 0 {
		fmt.Fprint(out, uso)
		return 2
	}
	results := make([]lnd.ValidateResult, 0, len(files))
	totalErrs := 0
	var base lnd.Baseline
	if estrictoNuevo {
		b, err := lnd.LeerBaseline(raiz)
		if err != nil {
			// sin baseline legible no hay trinquete: cuenta todo (fail-closed)
			fmt.Fprintf(errw, "aviso: %s ilegible (%v); el trinquete cuenta todo\n", lnd.NombreBaseline, err)
		}
		base = b
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintf(errw, "%s: %v\n", f, err)
			return 2
		}
		opts := lnd.ValidateOpts{Strict: strict, HMACKey: hmacKey}
		if estrictoNuevo {
			opts.Congelado = base.Congelado(f, raiz)
		}
		r := lnd.Validate(string(raw), opts)
		r.Archivo = f
		totalErrs += r.Errores
		results = append(results, r)
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", " ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(results); err != nil {
			fmt.Fprintf(errw, "json: %v\n", err)
			return 2
		}
	} else {
		for _, r := range results {
			for _, d := range r.Diagnosticos {
				fmt.Fprintf(out, "%s:%d:%d: %s %s %s\n", r.Archivo, d.Linea, d.Columna, d.Nivel, d.Codigo, d.Mensaje)
			}
			fmt.Fprintf(out, "%s: %d bloques · %d errores · %d avisos\n", r.Archivo, r.Bloques, r.Errores, r.Avisos)
		}
	}
	if totalErrs > 0 {
		return 1
	}
	return 0
}

func cmdBaul(argv []string, out, errw io.Writer) int {
	if len(argv) == 0 {
		fmt.Fprint(errw, uso)
		return 2
	}
	switch argv[0] {
	case "verify":
		var keyPath string
		var files []string
		for i := 1; i < len(argv); i++ {
			if argv[i] == "--hmac-key" && i+1 < len(argv) {
				i++
				keyPath = argv[i]
			} else if strings.HasPrefix(argv[i], "-") {
				fmt.Fprintf(errw, "flag desconocido: %s\n", argv[i])
				return 2
			} else {
				files = append(files, argv[i])
			}
		}
		if keyPath == "" || len(files) == 0 {
			fmt.Fprintln(errw, "uso: lnd baul verify --hmac-key ARCHIVO ARCHIVO.lnd")
			return 2
		}
		key, err := readKeyFile(keyPath)
		if err != nil {
			fmt.Fprintf(errw, "hmac-key: %v\n", err)
			return 2
		}
		code := 0
		for _, f := range files {
			raw, err := os.ReadFile(f)
			if err != nil {
				fmt.Fprintf(errw, "%s: %v\n", f, err)
				return 2
			}
			r := lnd.Validate(string(raw), lnd.ValidateOpts{Strict: true, HMACKey: key})
			for _, d := range r.Diagnosticos {
				if strings.HasPrefix(d.Codigo, "LND-BAUL-") {
					fmt.Fprintf(errw, "%s:%d: %s %s %s\n", f, d.Linea, d.Nivel, d.Codigo, d.Mensaje)
					if d.Nivel == "error" {
						code = 1
					}
				}
			}
		}
		if code == 0 {
			fmt.Fprintln(out, "ok")
		}
		return code
	case "seal":
		var id, handle, pol, recipient, keyPath, inPath string
		for i := 1; i < len(argv); i++ {
			switch argv[i] {
			case "--id":
				i++
				id = argv[i]
			case "--handle":
				i++
				handle = argv[i]
			case "--politica":
				i++
				pol = argv[i]
			case "--recipient", "-r":
				if recipient != "" {
					fmt.Fprintln(errw, "edición individual: solo se admite un --recipient")
					return 2
				}
				i++
				recipient = argv[i]
			case "--hmac-key":
				i++
				keyPath = argv[i]
			case "--in":
				i++
				inPath = argv[i]
			default:
				fmt.Fprintf(errw, "flag no disponible en edición individual: %s\n", argv[i])
				return 2
			}
		}
		if id == "" || handle == "" || recipient == "" || keyPath == "" {
			fmt.Fprintln(errw, "uso: lnd baul seal --id ID --handle vault://... --politica \"...\" --recipient age1... --hmac-key ARCHIVO [--in ARCHIVO]")
			return 2
		}
		key, err := readKeyFile(keyPath)
		if err != nil {
			fmt.Fprintf(errw, "hmac-key: %v\n", err)
			return 2
		}
		var plain []byte
		if inPath != "" {
			plain, err = os.ReadFile(inPath)
		} else {
			plain, err = io.ReadAll(os.Stdin)
		}
		if err != nil {
			fmt.Fprintf(errw, "leer entrada: %v\n", err)
			return 2
		}
		blk, err := lnd.SealBaulIndividual(id, handle, pol, recipient, plain, key)
		if err != nil {
			fmt.Fprintf(errw, "seal: %v\n", err)
			return 1
		}
		fmt.Fprint(out, blk)
		return 0
	default:
		fmt.Fprintf(errw, "subcomando baul desconocido: %s\n", argv[0])
		return 2
	}
}

func cmdFmt(argv []string, out, errw io.Writer) int {
	write, check, withIndices := false, false, true
	var files []string
	for _, a := range argv {
		switch a {
		case "-w", "--write":
			write = true
		case "--check":
			check = true
		case "--indices":
			withIndices = true
		case "--no-indices":
			withIndices = false
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(errw, "flag desconocido: %s\n", a)
				return 2
			}
			files = append(files, a)
		}
	}
	if len(files) == 0 {
		fmt.Fprint(out, uso)
		return 2
	}
	code := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintf(errw, "%s: %v\n", f, err)
			return 2
		}
		src := string(raw)
		got := lnd.Format(src, withIndices)
		if check {
			if got != src {
				fmt.Fprintln(out, f)
				code = 1
			}
			continue
		}
		if write {
			if got == src {
				continue
			}
			mode := os.FileMode(0o644)
			if st, err := os.Stat(f); err == nil {
				mode = st.Mode().Perm()
			}
			if err := os.WriteFile(f, []byte(got), mode); err != nil {
				fmt.Fprintf(errw, "%s: %v\n", f, err)
				return 1
			}
			continue
		}
		fmt.Fprint(out, got)
	}
	return code
}

func cmdExportHTML(argv []string, out, errw io.Writer) int {
	outPath := ""
	var files []string
	for i := 0; i < len(argv); i++ {
		switch argv[i] {
		case "--out", "-o":
			i++
			outPath = argv[i]
		default:
			if strings.HasPrefix(argv[i], "-") {
				fmt.Fprintf(errw, "flag no disponible en edición individual: %s\n", argv[i])
				return 2
			}
			files = append(files, argv[i])
		}
	}
	if len(files) != 1 {
		fmt.Fprintln(errw, "uso: lnd export-html [--out ARCHIVO.html] ARCHIVO.lnd")
		return 2
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		fmt.Fprintf(errw, "%s: %v\n", files[0], err)
		return 2
	}
	htmlOut := lnd.ExportHTML(string(raw))
	if outPath != "" {
		if err := os.WriteFile(outPath, []byte(htmlOut), 0o644); err != nil {
			fmt.Fprintf(errw, "%s: %v\n", outPath, err)
			return 1
		}
		return 0
	}
	fmt.Fprint(out, htmlOut)
	return 0
}

func cmdRender(argv []string, out, errw io.Writer) int {
	if len(argv) == 0 {
		fmt.Fprintln(errw, "uso: lnd render prompt|specstream|chat-cards|html|init ...")
		return 2
	}
	sub := argv[0]
	rest := argv[1:]
	switch sub {
	case "prompt":
		catPath := ""
		for i := 0; i < len(rest); i++ {
			if (rest[i] == "--catalog" || rest[i] == "--catalogo") && i+1 < len(rest) {
				i++
				catPath = rest[i]
			}
		}
		catSrc := ""
		if catPath != "" {
			b, err := os.ReadFile(catPath)
			if err != nil {
				fmt.Fprintf(errw, "%s: %v\n", catPath, err)
				return 2
			}
			catSrc = string(b)
		}
		fmt.Fprint(out, lnd.BuildRenderPrompt(lnd.RenderPromptOptions{CatalogSrc: catSrc}))
		return 0
	case "specstream":
		var file string
		for i := 0; i < len(rest); i++ {
			if rest[i] == "--format" && i+1 < len(rest) {
				i++
				continue
			}
			if !strings.HasPrefix(rest[i], "-") {
				file = rest[i]
			}
		}
		if file == "" {
			fmt.Fprintln(errw, "uso: lnd render specstream [--format jsonl] ARCHIVO.lnd")
			return 2
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			fmt.Fprintf(errw, "%s: %v\n", file, err)
			return 2
		}
		evs, ok := lnd.BuildSpecStream(string(raw))
		fmt.Fprint(out, lnd.FormatSpecStreamJSONL(evs))
		if !ok {
			return 1
		}
		return 0
	case "chat-cards":
		platform, file := "slack", ""
		for i := 0; i < len(rest); i++ {
			if rest[i] == "--platform" && i+1 < len(rest) {
				i++
				platform = rest[i]
			} else if !strings.HasPrefix(rest[i], "-") {
				file = rest[i]
			}
		}
		if file == "" {
			fmt.Fprintln(errw, "uso: lnd render chat-cards --platform slack|teams ARCHIVO.lnd")
			return 2
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			fmt.Fprintf(errw, "%s: %v\n", file, err)
			return 2
		}
		js, err := lnd.RenderChatCards(string(raw), platform)
		if err != nil {
			fmt.Fprintf(errw, "chat-cards: %v\n", err)
			return 2
		}
		fmt.Fprint(out, js)
		return 0
	case "html":
		return cmdExportHTML(rest, out, errw)
	case "init":
		title, target := "", ""
		for i := 0; i < len(rest); i++ {
			if rest[i] == "--title" && i+1 < len(rest) {
				i++
				title = rest[i]
			} else if !strings.HasPrefix(rest[i], "-") {
				target = rest[i]
			}
		}
		tmpl := lnd.RenderInitTemplate(title)
		if target != "" {
			if err := os.WriteFile(target, []byte(tmpl), 0o644); err != nil {
				fmt.Fprintf(errw, "%s: %v\n", target, err)
				return 1
			}
			fmt.Fprintf(out, "creado %s\n", target)
			return 0
		}
		fmt.Fprint(out, tmpl)
		return 0
	default:
		fmt.Fprintf(errw, "subcomando render desconocido: %s\n", sub)
		return 2
	}
}
