// paquidermus: índice local y memoria portable de archivos LANDDY .lnd.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"paquidermus/internal/atomicfs"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"paquidermus/esquema"
	"paquidermus/internal/generar"
	"paquidermus/internal/indice"
	"paquidermus/internal/lnd"
	"paquidermus/internal/mcp"
)

const ayuda = `paquidermus — local index and portable memory for .lnd files

Usage: paquidermus [-C DIR] COMMAND [args]

  init [DIR]                     create DIR/.paquidermus/ (config.lnd, index.db) and index
  scan [DIR] [--fresh] [--git-blame [--git-email]]
                                 incremental indexing (skips same size+mtime); --git-blame (or
                                 «git_blame: yes» in config.lnd) stores each block's last commit, author
                                 name and date from git blame (shown by get --json, changes, MCP);
                                 e-mails only with --git-email / «git_blame_email: yes»; outside git: a warning
  watch [DIR] [--generate]       watch and reindex on change (300 ms debounce)
  inbox [--agent NAME] [--watch [--poll 5s]] [--json]
                                 digest dropped files from inbox/ (or inbox/NAME, one folder per agent)
                                 into digest/*.lnd without touching the originals: sha256 idempotent,
                                 text, code, PDF and Office/OpenDocument files; failures are kept in
                                 .paquidermus/inbox-state.json; exit 1 if any file failed
  inbox status [--json]          processed / failed state of every dropped file
  query [TEXT] [filters]         search: --type T[,T] --status S --file PATH|GLOB --id GLOB
                                 --family F --facet key=value --max N --fts
                                 --format text|json|lnd (or --json) [--include-hidden]
                                 hybrid (BM25 + vectors, RRF) by default when vectors exist
                                 for the configured model; --keyword forces BM25; --hybrid forces hybrid
                                 Hidden blocks (oculto: si / hidden: yes) are omitted unless --include-hidden
  embed [--regenerate] [--json]  incremental embeddings (paquidermus-vec only), batch by batch:
                                 safe while serve/mcp/query read the index; new or changed blocks first;
                                 --regenerate rebuilds all after a model or dimension change
  usage [--since YYYY-MM-DD] [--until YYYY-MM-DD] [--json]
                                 embeddings requests, inputs and tokens per day and provider (for billing)
  get ID|doc#ID|ANCHOR [--json] [--include-hidden]
                                 exact block text; an anchor PATH#ID@HASH is verified (stale → warning)
                                 A hidden id or anchor looks like a missing one unless --include-hidden
  resolve ANCHOR... [--json] [--include-hidden]
                                 batch-verify citations: ok | stale | missing | invalid (exit 5 if any stale/missing, 1 if only invalid)
  resolve --all [PATH...] [--json]
                                 every citation written in the indexed .lnd files (same as
                                 export citations --check, printed instead of written)
  export citations [PATH...] [--out FILE | --stdout] [--check] [--as-of YYYY-MM-DD]
                                 resolve every PATH#ID@HASH citation written in each .lnd file
                                 (default: all indexed .lnd; PATH may be a file or folder) and write
                                 name.citations.json next to name.lnd: {schema, source, source_sha256,
                                 generator, [as_of,] citations: [same objects as resolve --json],
                                 positions: [{line, column}]}. Deterministic (no timestamps unless
                                 --as-of); never touches .lnd files; a file without citations gets no
                                 sidecar (an old one is removed). --out/--stdout: one file / a JSON
                                 array, nothing written next to the sources. Exit 0; with --check
                                 nothing is written and the exit is resolve's (5 stale/missing, 1 invalid)
  rel ID [--json] [--include-hidden]
                                 outgoing and incoming relations (hidden targets look missing)
  timeline ID [--changes] [--json] [--include-hidden]
                                 dated events of a block (e.g. a shipment) in date order: its etd/eta…,
                                 blocks pointing to it (milestones, customs, alerts), «event: DATE — text»
                                 lines of a @timeline; --changes adds the index's change events
  conformance FIXTURES.json [--json] [--strict]
                                 run lnd conformance fixtures (L0-L4) against this parser;
                                 --json prints observations for cross-implementation parity
  version                        version, build kind (static/vec) and commit (also --version)
  fmt --canonical FILE [--check | --write]
                                 opt-in: rewrite block types and field keys to English canonical names
                                 (Spanish and Chinese aliases, former names); values, comments, ids,
                                 order and multiline bodies are kept; reserved @cita is left as is.
                                 Prints the result, or --check (exit 1 if it would change) or --write
                                 (in place; anchors to changed blocks go stale until scan --fresh)
  context "QUESTION" [--budget 2000] [--keyword] [--summaries] [--format text|json|lnd] [--include-hidden]
                                 best blocks for a question (+1-hop relations) packed into a token budget;
                                 --summaries: each block as its 1–2 line extractive summary, plus file summaries
  context [--lane 0] [WORDS] [--scope A,B | --all] [--as-of YYYY-MM-DD] [--max N] [--json] [--include-hidden]
                                 lane 0 (no question, or --lane 0): project state with no model or vectors;
                                 tasks by status, done without evidence, current decisions, conflicts first,
                                 next cta (roadmap first), metrics, keyword matches; deterministic per --as-of
  recall "QUESTION" [--max-tokens 2000] [--max 20] [--lanes bm25,vector,graph,temporal]
         [--since YYYY[-MM[-DD]]] [--until YYYY[-MM[-DD]]] [--json] [--include-hidden]
                                 4-way Recall: BM25 + vectors + graph (1-hop relations of the top hits)
                                 + temporal (window from --since/--until or dates in the question, else
                                 newest first) fused with RRF (k=60) and packed into --max-tokens; no LLM.
                                 Static build: the vector lane is «unavailable» and the other 3 are fused
  defense [--json]               Memory Defense: mode (config «memory_defense: off|redact|block», per workspace
                                 or server namespace) and the ledger of redacted / blocked blocks (file, line,
                                 id, kinds and counts, never the values); see README «Memory Defense»
  integrity keygen --out FILE    New Ed25519 signing key (base64 seed, 0600, must be outside the workspace)
  integrity build [--key FILE|secret://env/VAR] [--out PATH]
                                 Signed manifest (default .paquidermus/integrity.json) of the sha256 of every
                                 .lnd file and block; key also from PAQUIDERMUS_INTEGRITY_KEY or config
                                 «integrity_key: secret://env/VAR»; never stored in the workspace
  integrity verify [--manifest PATH] [--pub BASE64|FILE] [--json] [--include-hidden]
                                 Check signature and content: added / removed / modified files and blocks.
                                 Pin the signer with --pub or config «integrity_public_key» (else the
                                 embedded key: tamper-evident only). Exit 3 bad/untrusted signature, 4 changed
  summary [PATH...] [--blocks] [--json] [--include-hidden]
                                 Extractive summaries (no LLM): file title + block counts; --blocks adds each
                                 block's title + first sentence with its anchor
  meta [PATH...] [--json] [--include-hidden]
                                 Metadata only, never content: size, mtime, MIME, profile, sha256, block
                                 counts by type, hidden count, Memory Defense counts
  changes [--since CURSOR|RFC3339] [--max N] [--json] [--include-hidden]
                                 changes after a cursor; prints the next cursor (deleted = tombstone)
  index [--output PATH]          write INDEX.lnd
  agents [--budget 2000] [--llms 500] [--skills]
                                 write AGENTS.md and llms.txt (and the skill in .agents/skills/)
  viewer --from FOLDER           copy an .lnd viewer into .paquidermus/viewer/
  schema [show|export|update PATH|URL|remove|lock|packs|install ID|check [--json]]
                                 packs: built-in ontology packs (experimental, lnd-1.4 draft);
                                 install ID: copy one (id or alias, e.g. logistics|logistica) into
                                 .paquidermus/packs/ (opt-in; then run lock); check: blocks whose
                                 fields or values break their pack type (LND-ESQ-020/021; exit 1 if any)
                                 lock: write .paquidermus/packs/pack.lock (id@version sha256:…) for the
                                 ontology packs in .paquidermus/packs/*.lnd; a pack whose hash no longer
                                 matches the lock is indexed and searched but not validated (LND-PACK-002)
  schema diff OLD NEW [--json]   two versions of a pack (files or built-in id) as proposed
                                 @schema-change blocks: rename, add-alias, retire, move, change-relation
  schema apply FILE [--dry-run] [--json]
                                 apply the approved @schema-change blocks of FILE to the installed packs
                                 and pack.lock (atomic, idempotent); never rewrites user .lnd files;
                                 lists what fmt --canonical would migrate (exit 1 on LND-CHG errors)
  schema check [--strict] [--impact FILE] [--json]
                                 deprecated or retired names warn (LND-CHG-101/102, exit 0); --strict
                                 fails on uses of a retired name added after its retire date; --impact:
                                 blocks, files, packs, views and citations each change in FILE touches
  verify                         incremental == from scratch (same hash)
  stats [--json]
  token new [--read]             create the MCP write token, or with --read the read-only token
                                 (printed once; only its sha256 is stored)
  mcp                            MCP server over stdio (admin tools need the token)
  serve [--root DIR] [--listen :8080] [--license FILE]
                                 multi-namespace server: MCP over HTTP (POST /mcp/NS, Bearer),
                                 file ingest (PUT /ingest/NS/PATH, POST /ingest/NS multipart),
                                 digest of inbox/ into digest/*.lnd, watcher (root: env PAQUIDERMUS_ROOT);
                                 licensed builds need a valid license: --license, env PAQUIDERMUS_LICENSE
                                 (the JSON), PAQUIDERMUS_LICENSE_FILE or ROOT/license.json (offline Ed25519)
  serve token new NAME --ns A[,B|*] --access read|write|admin
                                 add a scoped server token to ROOT/server.lnd (printed once)
  serve ns new NAME              create ROOT/NAME (inbox/, digest/, VFS.md, index)
  healthcheck [--url URL]        exit 0 if the server answers /healthz (for Docker HEALTHCHECK)
  version

Spanish names (indice, esquema actualizar, verificar, --hibrido…) still work for one release, with a warning.
`

type args struct {
	pos   []string
	flags map[string][]string
}

var conValor = map[string]bool{"packs": true, "lane": true, "as-of": true, "type": true, "status": true, "file": true, "id": true, "family": true, "facet": true, "max": true,
	"format": true, "output": true, "budget": true, "llms": true, "since": true, "from": true, "debounce": true, "C": true,
	"out": true, "agent": true, "poll": true, "license": true, "root": true, "listen": true, "ns": true, "scope": true, "access": true, "url": true, "until": true, "impact": true}

// Deprecated Spanish aliases (kept for one release).
var aliasFlag = map[string]string{"tipo": "type", "estado": "status", "archivo": "file", "familia": "family", "faceta": "facet",
	"formato": "format", "salida": "output", "presupuesto": "budget", "desde": "since", "generar": "generate", "regenerar": "regenerate",
	"hibrido": "hybrid", "sin-scan": "no-scan", "incluir-ocultos": "include-hidden"}

var aliasCmd = map[string]string{"ayuda": "help", "buscar": "query", "cambios": "changes", "contexto": "context", "resolver": "resolve", "indice": "index", "visor": "viewer",
	"esquema": "schema", "verificar": "verify"}

var aliasSub = map[string]string{"mostrar": "show", "exportar": "export", "quitar": "remove", "actualizar": "update", "nuevo": "new"}

func avisar(viejo, nuevo string) {
	fmt.Fprintf(os.Stderr, "warning: %q is deprecated, use %q\n", viejo, nuevo)
}

func parse(in []string) args {
	a := args{flags: map[string][]string{}}
	for i := 0; i < len(in); i++ {
		x := in[i]
		if x == "--" {
			a.pos = append(a.pos, in[i+1:]...)
			break
		}
		if strings.HasPrefix(x, "-") && len(x) > 1 {
			k := strings.TrimLeft(x, "-")
			v := ""
			if j := strings.Index(k, "="); j >= 0 {
				k, v = k[:j], k[j+1:]
			}
			if nk, ok := aliasFlag[k]; ok {
				avisar("--"+k, "--"+nk)
				k = nk
			}
			if !strings.Contains(x, "=") {
				if conValor[k] && i+1 < len(in) {
					i++
					v = in[i]
				} else {
					v = "1"
				}
			}
			a.flags[k] = append(a.flags[k], v)
			continue
		}
		a.pos = append(a.pos, x)
	}
	return a
}

func (a args) s(k, def string) string {
	if v := a.flags[k]; len(v) > 0 {
		return v[len(v)-1]
	}
	return def
}

func (a args) b(k string) bool { return len(a.flags[k]) > 0 }

func (a args) n(k string, def int) int {
	if v, err := strconv.Atoi(a.s(k, "")); err == nil {
		return v
	}
	return def
}

func fallar(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

// codificarJSON: the one JSON encoder of the CLI (resolve --json and export citations share it).
func codificarJSON(o io.Writer, v any) error {
	e := json.NewEncoder(o)
	e.SetIndent("", "  ")
	e.SetEscapeHTML(false)
	return e.Encode(v)
}

func imprimirJSON(v any) { codificarJSON(os.Stdout, v) }

func abrir(dir string) *indice.Workspace {
	raiz, err := indice.Buscar(dir)
	if err != nil {
		fallar(err)
	}
	w, err := indice.Abrir(raiz)
	if err != nil {
		fallar(err)
	}
	return w
}

// subRuta convierte un DIR (relativo al cwd) en ruta relativa a la raíz.
func subRuta(w *indice.Workspace, dir string) string {
	if dir == "" {
		return "."
	}
	abs, _ := filepath.Abs(dir)
	return w.Rel(abs)
}

func main() {
	a := parse(os.Args[1:])
	if a.b("version") {
		fmt.Println(versionLine())
		return
	}
	if len(a.pos) == 0 {
		fmt.Print(ayuda)
		return
	}
	cwd := a.s("C", ".")
	cmd, rest := a.pos[0], a.pos[1:]
	if nc, ok := aliasCmd[cmd]; ok {
		avisar(cmd, nc)
		cmd = nc
	}
	if len(rest) > 0 && (cmd == "schema" || cmd == "token") {
		if ns, ok := aliasSub[rest[0]]; ok {
			avisar(rest[0], ns)
			rest[0] = ns
		}
	}
	arg0 := func() string {
		if len(rest) > 0 {
			return rest[0]
		}
		return ""
	}
	delegar(cmd, a, cwd)
	t0 := time.Now()
	switch cmd {
	case "version":
		fmt.Println(versionLine())
	case "help", "-h":
		fmt.Print(ayuda)
	case "conformance":
		os.Exit(conformance(arg0(), a.b("json"), a.b("strict")))
	case "fmt":
		os.Exit(fmtCanonical(rest, a.b("canonical"), a.b("check"), a.b("write"), os.Stdout, os.Stderr))
	case "init":
		dir := arg0()
		if dir == "" {
			dir = cwd
		}
		w, err := indice.Init(dir)
		if err != nil {
			fallar(err)
		}
		r, err := w.Scan(".", false)
		if err != nil {
			fallar(err)
		}
		fmt.Printf("workspace: %s\n%s (%s)\n", w.Raiz, r, time.Since(t0).Round(time.Millisecond))
	case "scan":
		w := abrir(cwd)
		w.GitBlame = w.GitBlame || a.b("git-blame")
		w.GitBlameEmail = w.GitBlameEmail || a.b("git-email")
		r, err := w.Scan(subRuta(w, arg0()), a.b("fresh"))
		if err != nil {
			fallar(err)
		}
		if a.b("json") {
			imprimirJSON(r)
			return
		}
		fmt.Printf("%s (%s)\n", r, time.Since(t0).Round(time.Millisecond))
		embedSiPide(w)
		for i, e := range r.Eventos {
			if i >= 20 {
				fmt.Printf("  … %d eventos más\n", len(r.Eventos)-20)
				break
			}
			fmt.Printf("  #%d %s %s %s\n", e.N, e.Cambio, e.Ruta, e.ID)
		}
	case "watch":
		watch(abrir(cwd), a)
	case "inbox":
		cmdInbox(cwd, rest, a)
	case "query", "q", "search":
		w := abrir(cwd)
		if !a.b("no-scan") {
			refrescar(w)
		}
		f := indice.Filtro{Texto: strings.Join(rest, " "), Archivo: a.s("file", ""), ID: a.s("id", ""), Familia: a.s("family", ""),
			Max: a.n("max", 20), Crudo: a.b("fts"), IncludeHidden: a.b("include-hidden"), Facetas: map[string]string{}}
		for _, t := range a.flags["type"] {
			f.Tipo = append(f.Tipo, strings.Split(t, ",")...)
		}
		if e := a.s("status", ""); e != "" {
			f.Facetas["estado"] = e
		}
		for _, kv := range a.flags["facet"] {
			if k, v, ok := strings.Cut(kv, "="); ok {
				f.Facetas[k] = v
			}
		}
		formato := a.s("format", "text")
		if a.b("json") {
			formato = "json"
		}
		f.ConTexto = formato == "lnd"
		if a.b("hybrid") {
			embedSiPide(w)
		}
		res, modo, err := w.Search(context.Background(), w.NuevoCliente(), f, a.b("keyword"), a.b("hybrid"))
		if err != nil {
			fallar(err)
		}
		switch formato {
		case "json":
			if res == nil {
				res = []indice.Resultado{}
			}
			out := map[string]any{"mode": modo, "n": len(res), "results": res, "warnings": avisosCLI}
			if v := w.VectorsLabel(); v != "" {
				out["vectors"] = v
			}
			imprimirJSON(out)
		case "lnd":
			for _, r := range res {
				fmt.Printf("// %s:%d\n%s\n\n", r.Ruta, r.Linea, r.Texto)
			}
		default:
			for _, r := range res {
				id := r.ID
				if id == "" {
					id = "·"
				}
				fmt.Printf("%s:%d  @%s %s  %s\n", r.Ruta, r.Linea, r.Tipo, id, r.Titulo)
				if r.Extracto != "" {
					fmt.Printf("    %s\n", r.Extracto)
				}
			}
			nota := ""
			if strings.HasPrefix(modo, indice.ModeKeywordAny) {
				nota = " (no result matched all words: showing any)"
			}
			if v := w.VectorsLabel(); v != "" {
				nota += " · vectors " + v
			}
			fmt.Fprintf(os.Stderr, "%d results · mode %s%s · %s\n", len(res), modo, nota, time.Since(t0).Round(time.Microsecond*100))
		}
	case "get":
		w := abrir(cwd)
		if !a.b("no-scan") {
			refrescar(w)
		}
		hid := indice.ReadOpts{IncludeHidden: a.b("include-hidden")}
		if indice.LooksLikeAnchor(arg0()) {
			r := w.ResolveOpts(arg0(), true, hid)
			if a.b("json") {
				imprimirJSON(r)
			} else if r.Block != nil {
				if !r.Verified {
					fmt.Fprintf(os.Stderr, "warning: anchor-stale: block changed; current anchor %s\n", r.CurrentAnchor)
				}
				fmt.Println(r.Block.Texto)
			}
			if r.Status == indice.AnchorMissing || r.Status == indice.AnchorInvalid {
				msg := r.Error
				if r.Tombstone != nil {
					msg += fmt.Sprintf(" (deleted: change #%d %s %s)", r.Tombstone.N, r.Tombstone.Cambio, time.Unix(r.Tombstone.TS, 0).Format("2006-01-02 15:04"))
				}
				fmt.Fprintln(os.Stderr, msg)
				os.Exit(1)
			}
			return
		}
		res, err := w.GetOpts(arg0(), hid)
		if err != nil {
			fallar(err)
		}
		if len(res) == 0 {
			fmt.Fprintf(os.Stderr, "no block %q\n", arg0())
			os.Exit(1)
		}
		if a.b("json") {
			imprimirJSON(res)
			return
		}
		for i, r := range res {
			if len(res) > 1 {
				if i > 0 {
					fmt.Println()
				}
				fmt.Printf("// %s:%d\n", r.Ruta, r.Linea)
			}
			fmt.Println(r.Texto)
		}
	case "rel":
		w := abrir(cwd)
		refrescar(w)
		es, err := w.RelsOpts(arg0(), indice.ReadOpts{IncludeHidden: a.b("include-hidden")})
		if err != nil {
			fallar(err)
		}
		if a.b("json") {
			imprimirJSON(es)
			return
		}
		for _, e := range es {
			flecha, marca := "→", ""
			if e.Sentido == indice.DirIn {
				flecha = "←"
			}
			if !e.Existe {
				marca = "  (missing)"
			}
			fmt.Printf("%s %-12s %s  [%s:%d]%s\n", flecha, e.Tipo, e.Otro, e.Ruta, e.Linea, marca)
		}
		if len(es) == 0 {
			fmt.Fprintln(os.Stderr, "no relations")
		}
	case "timeline":
		w := abrir(cwd)
		refrescar(w)
		r, ok, err := w.TimelineOpts(arg0(), a.b("changes"), indice.ReadOpts{IncludeHidden: a.b("include-hidden")})
		if err != nil {
			fallar(err)
		}
		if !ok {
			fmt.Fprintf(os.Stderr, "no block %q\n", arg0())
			os.Exit(1)
		}
		if a.b("json") {
			imprimirJSON(r)
			return
		}
		fmt.Printf("@%s %s · %s  [%s:%d]\n", r.Subject.Tipo, r.Subject.ID, r.Subject.Titulo, r.Subject.Ruta, r.Subject.Linea)
		for _, e := range r.Entries {
			d := e.Date
			if d == "" {
				d = "(no date)"
			}
			s := fmt.Sprintf("%-16s  %-9s", d, e.Kind)
			if e.Event != "" {
				s += " " + e.Event
			}
			if e.Text != "" {
				s += " · " + e.Text
			}
			if e.Location != "" {
				s += " @ " + e.Location
			}
			if e.ID != "" && e.Kind != "field" {
				s += "  (" + e.ID + ")"
			}
			fmt.Println(s)
		}
	case "changes":
		w := abrir(cwd)
		refrescar(w)
		r, err := w.ChangesSinceOpts(a.s("since", ""), a.n("max", 200), indice.ReadOpts{IncludeHidden: a.b("include-hidden")})
		if err != nil {
			fallar(err)
		}
		if a.b("json") {
			imprimirJSON(r)
			return
		}
		for _, e := range r.Changes {
			m := ""
			if e.Tombstone {
				m = " (tombstone)"
			}
			if e.Author != nil && e.Author.Uncommitted {
				m += " · uncommitted"
			} else if e.Author != nil && e.Author.Commit != "" {
				m += fmt.Sprintf(" · last commit %s by %s", e.Author.Commit[:min(7, len(e.Author.Commit))], e.Author.Name)
			}
			fmt.Printf("#%d %s %s %s %s%s\n", e.N, time.Unix(e.TS, 0).Format("2006-01-02 15:04"), e.Cambio, e.Ruta, e.ID, m)
		}
		fmt.Printf("cursor: %s\n", r.Cursor)
	case "resolve":
		w := abrir(cwd)
		refrescar(w)
		if a.b("all") {
			// alias: every citation written in the indexed .lnd files, resolve exit codes
			os.Exit(exportCitations(w, rest, exportOpts{all: true, json: a.b("json"), check: true}, os.Stdout, os.Stderr))
		}
		if len(rest) == 0 {
			fallar(fmt.Errorf("usage: paquidermus resolve ANCHOR... | resolve --all [PATH...] [--json]"))
		}
		rs := w.ResolveAllOpts(rest, indice.ReadOpts{IncludeHidden: a.b("include-hidden")})
		if a.b("json") {
			imprimirJSON(rs)
		} else {
			for _, r := range rs {
				fmt.Printf("%-7s %s", r.Status, r.Anchor)
				if r.CurrentAnchor != "" && r.CurrentAnchor != r.Anchor {
					fmt.Printf(" -> %s", r.CurrentAnchor)
				}
				if r.Error != "" {
					fmt.Printf("  (%s)", r.Error)
				}
				fmt.Println()
			}
		}
		os.Exit(salidaResolve(rs))
	case "export":
		if arg0() != "citations" {
			fmt.Fprintf(os.Stderr, "usage: paquidermus export citations [PATH...] [--out FILE | --stdout] [--check] [--as-of YYYY-MM-DD]\n")
			os.Exit(2)
		}
		w := abrir(cwd)
		refrescar(w)
		os.Exit(exportCitations(w, rest[1:], exportOpts{out: a.s("out", ""), stdout: a.b("stdout"), check: a.b("check"), asOf: a.s("as-of", "")}, os.Stdout, os.Stderr))
	case "context", "ctx":
		w := abrir(cwd)
		refrescar(w)
		if a.s("lane", "") == "0" || len(rest) == 0 {
			o := indice.Lane0Opts{Query: strings.Join(rest, " "), Limit: a.n("max", 8), AsOf: a.s("as-of", time.Now().Format("2006-01-02")), IncludeHidden: a.b("include-hidden")}
			if a.b("all") {
				o.Scope = []string{"*"}
			} else if sc := a.s("scope", ""); sc != "" {
				o.Scope = strings.Split(sc, ",")
			}
			r, err := w.Lane0(o)
			if err != nil {
				fallar(err)
			}
			if a.s("format", "text") == "json" || a.b("json") {
				imprimirJSON(r)
			} else {
				fmt.Print(r.Text(a.b("all-metrics")))
			}
			break
		}
		r, err := w.ContextWith(context.Background(), w.NuevoCliente(), strings.Join(rest, " "), a.n("budget", a.n("max-tokens", indice.DefaultBudget)), a.b("keyword"), indice.ReadOpts{IncludeHidden: a.b("include-hidden")}, a.b("summaries"))
		if err != nil {
			fallar(err)
		}
		switch f := a.s("format", "text"); {
		case f == "json" || a.b("json"):
			imprimirJSON(r)
		case f == "lnd":
			fmt.Print(r.LND())
		default:
			fmt.Print(r.Text())
		}
	case "defense", "defensa":
		w := abrir(cwd)
		refrescar(w)
		imprimirDefensa(w.DefensaEstado(true), a.b("json"))
	case "integrity":
		cmdIntegrity(cwd, rest, a)
	case "meta":
		cmdMeta(cwd, rest, a)
	case "summary":
		cmdSummary(cwd, rest, a)
	case "recall":
		w := abrir(cwd)
		refrescar(w)
		o := indice.RecallOpts{Query: strings.Join(rest, " "), MaxTokens: a.n("max-tokens", indice.DefaultBudget), Max: a.n("max", 20),
			Lanes: a.flags["lanes"], Since: a.s("since", ""), Until: a.s("until", ""), IncludeHidden: a.b("include-hidden")}
		r, err := w.Recall(context.Background(), w.NuevoCliente(), o)
		if err != nil {
			fallar(err)
		}
		if a.s("format", "text") == "json" || a.b("json") {
			imprimirJSON(r)
		} else {
			fmt.Print(r.Text())
		}
	case "index":
		w := abrir(cwd)
		w.Scan(".", false)
		txt, err := generar.Indice(w)
		if err != nil {
			fallar(err)
		}
		salida := a.s("output", filepath.Join(w.Raiz, "INDEX.lnd"))
		ok, err := generar.Escribir(salida, txt)
		if err != nil {
			fallar(err)
		}
		fmt.Printf("%s %s\n", estado(ok), salida)
	case "agents":
		w := abrir(cwd)
		w.Scan(".", false)
		ag, err := generar.Agents(w, a.n("budget", 2000))
		if err != nil {
			fallar(err)
		}
		ll, err := generar.LlmsTxt(w, a.n("llms", 500))
		if err != nil {
			fallar(err)
		}
		for _, x := range [][2]string{{"AGENTS.md", ag}, {"llms.txt", ll}} {
			ok, err := generar.Escribir(filepath.Join(w.Raiz, x[0]), x[1])
			if err != nil {
				fallar(err)
			}
			fmt.Printf("%s %s (~%d tokens)\n", estado(ok), x[0], int(float64(len([]rune(x[1])))/3.5))
		}
		if a.b("skills") {
			p := filepath.Join(w.Raiz, ".agents", "skills", "lnd-paquidermus", "SKILL.md")
			ok, err := generar.Escribir(p, generar.Skill)
			if err != nil {
				fallar(err)
			}
			fmt.Printf("%s %s\n", estado(ok), w.Rel(p))
		}
	case "viewer":
		w := abrir(cwd)
		desde := a.s("from", a.s("since", ""))
		if desde == "" {
			fallar(fmt.Errorf("missing --from FOLDER (the .lnd viewer folder)"))
		}
		n, err := copiarDir(desde, filepath.Join(w.Raiz, indice.Dir, "viewer"))
		if err != nil {
			fallar(err)
		}
		fmt.Printf("viewer: %d files in %s/viewer\n", n, indice.Dir)
	case "schema":
		cmdEsquema(cwd, rest, a)
	case "verify":
		w := abrir(cwd)
		v, err := w.Verificar()
		if err != nil {
			fallar(err)
		}
		fmt.Printf("incremental:  %s\nfrom scratch: %s\n", v.Incremental[:16], v.DesdeCero[:16])
		if !v.Iguales {
			fmt.Println("DIFFERENT: run «paquidermus scan --fresh»")
			os.Exit(1)
		}
		fmt.Printf("equal ✓ (%s)\n", v.Duracion.Round(time.Millisecond))
	case "stats":
		w := abrir(cwd)
		refrescar(w)
		s := w.Stats()
		if a.b("json") {
			imprimirJSON(s)
			return
		}
		fmt.Printf("files %d · blocks %d (with id %d) · relations %d (%d dangling) · facets %d · events %d\n", s.Archivos, s.Bloques, s.ConID, s.Relaciones, s.Rotas, s.Facetas, s.Eventos)
		vec := ""
		if s.Vectores != "" {
			vec = " · sqlite-vec " + s.Vectores
		}
		fmt.Printf("index.db %.1f KB · schema %s (%s) · %s%s\n", float64(s.BytesDB)/1024, s.EsquemaVersion, s.EsquemaHash, s.Build, vec)
		fmt.Print("families:")
		for _, c := range s.PorFamilia {
			fmt.Printf(" %s %d ·", c.Nombre, c.N)
		}
		fmt.Print("\ntypes:")
		for i, c := range s.PorTipo {
			if i >= 15 {
				fmt.Print(" …")
				break
			}
			fmt.Printf(" %s %d ·", c.Nombre, c.N)
		}
		fmt.Println()
		for _, p := range w.Packs {
			if p.Lock != indice.LockOK || !p.Carga {
				fmt.Printf("pack %s@%s: lock %s, loaded %v %s (see `paquidermus schema show`)\n", p.ID, p.Version, p.Lock, p.Carga, strings.Join(p.Codigos, ","))
			}
		}
		if d := s.Defensa; d != nil {
			fmt.Printf("memory defense: %s · %d blocks redacted · %d blocked (see `paquidermus defense`)\n", d.Mode, d.Redacted, d.Blocked)
		}
		if s.SchemaDiags > 0 {
			fmt.Printf("schema diagnostics: %d (see `paquidermus schema check`)\n", s.SchemaDiags)
		}
		if s.AnclasViejas > 0 {
			fmt.Printf("anchors: %d blocks indexed with the old anchor hash; their anchors resolve stale until `paquidermus scan --fresh`\n", s.AnclasViejas)
		}
		if len(s.Desconocidos) > 0 {
			fmt.Print("types outside the schema (indexed anyway):")
			for _, c := range s.Desconocidos {
				fmt.Printf(" %s %d", c.Nombre, c.N)
			}
			fmt.Println()
		}
	case "embed":
		if !indice.VecDisponible {
			fallar(indice.ErrSinVec)
		}
		w := abrir(cwd)
		if !a.b("no-scan") {
			w.Scan(".", false)
		}
		w.Progreso = os.Stderr
		r, err := w.Embeber(context.Background(), w.Embedder(), a.b("regenerate"))
		if err != nil {
			fallar(err)
		}
		if a.b("json") {
			imprimirJSON(r)
			return
		}
		fmt.Printf("%s (%s)\n", r, r.Duracion.Round(time.Millisecond))
	case "token":
		if arg0() != "new" {
			fallar(fmt.Errorf("usage: paquidermus token new"))
		}
		w := abrir(cwd)
		nuevo, campo := w.NewToken, "mcp_token"
		if a.b("read") {
			nuevo, campo = w.NewReadToken, "mcp_token_read"
		}
		tok, err := nuevo()
		if err != nil {
			fallar(err)
		}
		fmt.Fprintf(os.Stderr, "stored as %s (sha256)\n", campo)
		fmt.Printf("%s\n", tok)
		fmt.Fprintln(os.Stderr, "Shown once. Only its sha256 is stored in .paquidermus/config.lnd. Pass it as PAQUIDERMUS_TOKEN or the MCP «token» param.")
	case "usage":
		w := abrir(cwd)
		since, until := a.s("since", ""), a.s("until", "")
		rep, err := indice.ReadUsage(w.Raiz, since, until)
		if err != nil {
			fallar(err)
		}
		if a.b("json") {
			imprimirJSON(rep)
			return
		}
		fmt.Printf("%-10s  %-8s  %-28s  %-8s  %8s  %6s  %8s  %10s  %10s\n", "day", "provider", "endpoint", "kind", "requests", "failed", "inputs", "tokens_est", "tokens_rep")
		for _, r := range append(rep.Rows, rep.Totals) {
			fmt.Printf("%-10s  %-8s  %-28s  %-8s  %8d  %6d  %8d  %10d  %10d\n", r.Day, r.Provider, r.Endpoint, r.Kind, r.Requests, r.Failed, r.Inputs, r.TokensEst, r.TokensReported)
		}
	case "serve":
		cmdServe(a, rest)
	case "healthcheck":
		healthcheck(a.s("url", "http://127.0.0.1:8080/healthz"))
	case "mcp":
		w := abrir(cwd) // no startup scan: the refresh runs per call, after read auth
		if err := mcp.Servir(w, os.Stdin, os.Stdout); err != nil {
			fallar(err)
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n%s", cmd, ayuda)
		os.Exit(2)
	}
}

// embedSiPide: con «embeddings: si» en config.lnd y build vec, embebe en incremental; si falla, avisa y sigue.
func embedSiPide(w *indice.Workspace) {
	if !w.Emb.Activo || !indice.VecDisponible {
		return
	}
	r, err := w.Embeber(context.Background(), w.Embedder(), false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning:", err)
		return
	}
	if r.Nuevos+r.Borrados > 0 {
		fmt.Fprintf(os.Stderr, "%s (%s)\n", r, r.Duracion.Round(time.Millisecond))
	}
}

// avisosCLI: warnings from the last automatic refresh (also printed to stderr).
var avisosCLI = []indice.Warning{}

// refrescar: incremental refresh before a read; prints inconsistencies to stderr and logs them; never blocks.
func refrescar(w *indice.Workspace) {
	avisosCLI = w.Refresh()
	for _, x := range avisosCLI {
		id := ""
		if x.ID != "" {
			id = "#" + x.ID
		}
		fmt.Fprintf(os.Stderr, "warning: %s%s %s: %s\n", x.File, id, x.Code, x.Message)
	}
}

func estado(escribio bool) string {
	if escribio {
		return "written"
	}
	return "unchanged"
}

func cmdEsquema(cwd string, rest []string, a args) {
	asJSON := a.b("json")
	sub := "show"
	if len(rest) > 0 {
		sub = rest[0]
	}
	if sub == "diff" { // two pack versions: no workspace needed
		dir := a.s("packs", "")
		if dir == "" {
			if raiz, err := indice.Buscar(cwd); err == nil {
				dir = filepath.Join(raiz, indice.Dir, indice.PacksDir)
			}
		}
		var otros []string
		if dir != "" {
			var err error
			if otros, err = packsDe(dir); err != nil && a.s("packs", "") != "" {
				fallar(err)
			}
		}
		os.Exit(schemaDiff(rest[1:], otros, asJSON, os.Stdout, os.Stderr))
	}
	if sub == "packs" { // built-in packs: no workspace needed
		ps := esquema.PacksIncluidos()
		if asJSON {
			imprimirJSON(ps)
			return
		}
		for _, p := range ps {
			fmt.Printf("%s@%s · %s · %s · alias %s · types %s\n", p.ID, p.Version, p.Status, p.Spec, strings.Join(p.Alias, ","), strings.Join(p.Types, ","))
		}
		return
	}
	raiz, err := indice.Buscar(cwd)
	if err != nil {
		fallar(err)
	}
	capa := filepath.Join(raiz, indice.Dir, "esquema.lnd")
	switch sub {
	case "install":
		if len(rest) < 2 {
			fallar(fmt.Errorf("usage: paquidermus schema install ID (see `paquidermus schema packs`)"))
		}
		p, cambio, err := indice.InstalarPack(raiz, rest[1])
		if err != nil {
			fallar(err)
		}
		fmt.Printf("%s %s (%s@%s, %s)\n", estado(cambio), filepath.Join(indice.Dir, indice.PacksDir, p.ID+".lnd"), p.ID, p.Version, p.Status)
		fmt.Println("next: `paquidermus schema lock` to pin its sha256 in pack.lock")
	case "apply":
		os.Exit(schemaApply(raiz, rest[1:], a.b("dry-run"), a.b("force"), asJSON, os.Stdout, os.Stderr))
	case "check":
		w, err := indice.Abrir(raiz)
		if err != nil {
			fallar(err)
		}
		w.Refresh() // its warnings are the diagnostics listed below
		if f := a.s("impact", ""); f != "" {
			os.Exit(schemaImpact(w, f, asJSON, a.b("include-hidden"), os.Stdout, os.Stderr))
		}
		ds, err := w.SchemaDiags()
		if err != nil {
			fallar(err)
		}
		var nuevos []indice.NewRetiredUse
		if a.b("strict") {
			if nuevos, err = w.NewRetiredUses(); err != nil {
				fallar(err)
			}
		}
		legado, err := w.LegacyBaselines()
		if err != nil {
			fallar(err)
		}
		if asJSON {
			m := map[string]any{"packs": w.Packs, "diagnostics": ds, "legacy_baselines": legado}
			if a.b("strict") {
				m["new_retired_uses"] = nuevos
			}
			imprimirJSON(m)
		} else {
			imprimirPacks(w.Packs, w.Esq.Retirados, w.Esq.Reemplazos)
			for _, d := range ds {
				id := d.ID
				if id == "" {
					id = "·"
				}
				fmt.Printf("%s:%d  @%s %s  %s %s\n", d.File, d.Line, d.Type, id, d.Code, d.Message)
			}
			fmt.Printf("%d diagnostics\n", len(ds))
			for _, l := range legado {
				fmt.Printf("warning %s  %s\n", l.Code, l.Message)
			}
			for _, u := range nuevos {
				fmt.Printf("%s:%d  @%s  new use of a retired name (retired %s; %s#%s is not in the tombstone's baseline): %s\n", u.File, u.Line, u.Type, u.RetiredAt, u.File, u.Anchor, u.Message)
			}
		}
		bad := len(nuevos) > 0
		for _, d := range ds {
			bad = bad || grave(d.Code)
		}
		for _, p := range w.Packs {
			bad = bad || len(p.Codigos) > 0 // LND-PACK-001/002, LND-ESQ-010: its types are not validated
		}
		if bad {
			os.Exit(1)
		}
	case "show":
		w, err := indice.Abrir(raiz)
		if err != nil {
			fallar(err)
		}
		e := w.Esq
		origen := "embedded"
		if _, err := os.Stat(capa); err == nil {
			origen = "embedded + " + indice.Dir + "/esquema.lnd"
		}
		if n := len(w.Packs); n > 0 {
			origen += fmt.Sprintf(" + %d pack(s) in %s/%s/", n, indice.Dir, indice.PacksDir)
		}
		fmt.Printf("schema %s · hash %s · %s\nspec: %s\ntypes %d · fields %d\n", e.Version, e.Hash, origen, e.Spec, len(e.Tipos), len(e.Campos))
		imprimirPacks(w.Packs, e.Retirados, e.Reemplazos)
	case "lock":
		ls, cambio, err := indice.EscribirLock(raiz)
		if err != nil {
			fallar(err)
		}
		if len(ls) == 0 {
			fmt.Println("no packs in " + indice.Dir + "/" + indice.PacksDir + "/")
			return
		}
		fmt.Printf("%s %s\n", estado(cambio), filepath.Join(indice.Dir, indice.PacksDir, indice.LockPack))
		for _, l := range ls {
			fmt.Println("  " + l)
		}
	case "export":
		fmt.Print(esquema.Defecto)
	case "remove":
		os.Remove(capa)
		w, err := indice.Abrir(raiz)
		if err != nil {
			fallar(err)
		}
		fmt.Printf("layer removed · schema %s (%s)\n", w.Esq.Version, w.Esq.Hash)
	case "update":
		if len(rest) < 2 {
			fallar(fmt.Errorf("usage: paquidermus schema update PATH|URL"))
		}
		src, err := indice.ReadSource(rest[1])
		if err != nil {
			fallar(err)
		}
		t0 := time.Now()
		n, w, err := indice.SchemaUpdate(raiz, src, rest[1])
		if err != nil {
			fallar(err)
		}
		fmt.Printf("schema %s (%s) · %d definitions · re-derived in %s\n", w.Esq.Version, w.Esq.Hash, n, time.Since(t0).Round(time.Millisecond))
	default:
		fallar(fmt.Errorf("schema: use show, export, update, remove, lock, packs, install, check, diff or apply"))
	}
}

// imprimirPacks: estado de cada pack (1.4 §6): carga, lock y si sus tipos se validan.
func imprimirPacks(ps []indice.EstadoPack, retirados []string, reemplazos map[string]string) {
	for _, p := range ps {
		v := "validated"
		switch {
		case !p.Carga:
			v = "not loaded"
		case !p.Validable:
			v = "indexed, not validated"
		}
		cod := ""
		if len(p.Codigos) > 0 {
			cod = " · " + strings.Join(p.Codigos, ",")
		}
		fmt.Printf("pack %s@%s · precedence %g · lock %s · %s%s · types %s\n", p.ID, p.Version, p.Precedencia, p.Lock, v, cod, strings.Join(p.Tipos, ","))
		for _, c := range p.Colisiones {
			fmt.Printf("  LND-ESQ-010 %s\n", c)
		}
	}
	// QA b22: a type retired with replaced_by redirects; only the others parse as generic
	var genericos, redir []string
	for _, r := range retirados {
		if n := reemplazos[r]; n != "" {
			redir = append(redir, r+" → "+n)
		} else {
			genericos = append(genericos, r)
		}
	}
	if len(redir) > 0 {
		fmt.Println("retired, redirected: " + strings.Join(redir, ", "))
	}
	if len(genericos) > 0 {
		fmt.Println("retired (parsed as generic): " + strings.Join(genericos, ","))
	}
}

func copiarDir(desde, hacia string) (int, error) {
	n := 0
	err := filepath.Walk(desde, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(desde, p)
		if info.IsDir() {
			if info.Name() == ".git" || info.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(hacia, rel), 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		n++
		return atomicfs.WriteFile(filepath.Join(hacia, rel), b, 0o644)
	})
	return n, err
}

func watch(w *indice.Workspace, a args) {
	deb, err := time.ParseDuration(a.s("debounce", "300ms"))
	if err != nil {
		deb = 300 * time.Millisecond
	}
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		fallar(err)
	}
	defer fw.Close()
	agregar := func(raiz string) {
		filepath.WalkDir(raiz, func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if p != w.Raiz && esIgnorado(w, p) {
				return filepath.SkipDir
			}
			fw.Add(p)
			return nil
		})
	}
	agregar(w.Raiz)
	r, err := w.Scan(".", false)
	if err != nil {
		fallar(err)
	}
	fmt.Printf("watching %s · %s\n", w.Raiz, r)
	embedSiPide(w)
	generarSiPide := func() {
		if !a.b("generate") {
			return
		}
		if txt, err := generar.Indice(w); err == nil {
			generar.Escribir(filepath.Join(w.Raiz, "INDEX.lnd"), txt)
		}
		if ag, err := generar.Agents(w, 2000); err == nil {
			generar.Escribir(filepath.Join(w.Raiz, "AGENTS.md"), ag)
		}
		if ll, err := generar.LlmsTxt(w, 500); err == nil {
			generar.Escribir(filepath.Join(w.Raiz, "llms.txt"), ll)
		}
	}
	generarSiPide()
	var timer *time.Timer
	disparo := make(chan struct{}, 1)
	for {
		select {
		case ev, ok := <-fw.Events:
			if !ok {
				return
			}
			if ev.Op&fsnotify.Create != 0 {
				if st, err := os.Stat(ev.Name); err == nil && st.IsDir() && !esIgnorado(w, ev.Name) {
					agregar(ev.Name)
				}
			}
			if timer != nil {
				timer.Stop()
			}
			timer = time.AfterFunc(deb, func() {
				select {
				case disparo <- struct{}{}:
				default:
				}
			})
		case err := <-fw.Errors:
			fmt.Fprintln(os.Stderr, "watch:", err)
		case <-disparo:
			t0 := time.Now()
			r, err := w.Scan(".", false)
			if err != nil {
				fmt.Fprintln(os.Stderr, "scan:", err)
				continue
			}
			if r.Nuevos+r.Cambiados+r.Borrados == 0 {
				continue
			}
			fmt.Printf("%s %s (%s)\n", time.Now().Format("15:04:05"), r, time.Since(t0).Round(time.Millisecond))
			for _, e := range r.Eventos {
				fmt.Printf("  #%d %s %s %s\n", e.N, e.Cambio, e.Ruta, e.ID)
			}
			embedSiPide(w)
			generarSiPide()
		}
	}
}

func esIgnorado(w *indice.Workspace, abs string) bool {
	rel := w.Rel(abs)
	for _, p := range append(indice.IgnorarDefecto, w.Ignorar...) {
		if p == filepath.Base(abs) || p == rel || strings.HasPrefix(rel, p+"/") {
			return true
		}
	}
	return false
}

// conformance: exit 0 if every case passes (equivalent mode, or --strict), 1 otherwise, 3 if no cases.
// Cases in lnd.Rechazados (they need the rejected «lnd: 2») are reported as skip and must fail.
func conformance(path string, asJSON, strict bool) int {
	if path == "" {
		fallar(fmt.Errorf("usage: paquidermus conformance FIXTURES.json [--json] [--strict]"))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		fallar(err)
	}
	var fx lnd.Fixtures
	if err := json.Unmarshal(raw, &fx); err != nil {
		fallar(err)
	}
	if len(fx.Cases) == 0 {
		return 3
	}
	type fila struct {
		ID          string          `json:"id"`
		Level       string          `json:"level"`
		Obs         lnd.Observacion `json:"obs"`
		Equivalente []string        `json:"equivalent"`
		Estricto    []string        `json:"strict"`
		Rechazado   string          `json:"rejected,omitempty"`
	}
	var filas []fila
	bad := 0
	for _, c := range fx.Cases {
		o := lnd.Observar(c, fx.Profile)
		f := fila{c.ID, c.Level, o, lnd.Comparar(c, o, false), lnd.Comparar(c, o, true), lnd.Rechazados[c.ID]}
		fallo := (strict && len(f.Estricto) > 0) || (!strict && len(f.Equivalente) > 0)
		if f.Rechazado != "" {
			fallo = len(f.Equivalente) == 0 // si pasa, se coló lo rechazado
		}
		if fallo {
			bad++
		}
		filas = append(filas, f)
	}
	if asJSON {
		imprimirJSON(map[string]any{"impl": "go", "reader": lnd.Lector, "profile": fx.Profile, "cases": filas})
	} else {
		for _, f := range filas {
			st := "ok   "
			if f.Rechazado != "" {
				st = "skip "
				f.Equivalente = append(f.Equivalente, "rejected: "+f.Rechazado)
			} else if len(f.Equivalente) > 0 {
				st = "FAIL "
			} else if len(f.Estricto) > 0 {
				st = "ok~  "
			}
			fmt.Printf("%s %-22s %s %v\n", st, f.ID, f.Level, append(f.Equivalente, f.Estricto...))
		}
		rech := 0
		for _, f := range filas {
			if f.Rechazado != "" {
				rech++
			}
		}
		fmt.Printf("\n%d/%d cases (%s) · %d rejected (lnd: 2) · reader %s · fixtures %s\n", len(filas)-bad-rech, len(filas)-rech, map[bool]string{true: "strict", false: "equivalent"}[strict], rech, lnd.Lector, fx.Profile)
	}
	if bad > 0 {
		return 1
	}
	return 0
}

// salidaResolve: 1.3 §13 y §15. 0 si todas verifican; 5 si alguna está «stale» o «missing»
// (verificación fallida); 1 si solo hay anclas mal formadas («invalid» = error de uso).
func salidaResolve(rs []indice.Resolution) int {
	code := 0
	for _, r := range rs {
		switch r.Status {
		case indice.AnchorStale, indice.AnchorMissing:
			return 5
		case indice.AnchorInvalid:
			code = 1
		}
	}
	return code
}
