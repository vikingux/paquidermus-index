// Package mcp expone el índice como servidor MCP por stdio (JSON-RPC 2.0, una línea por mensaje).
package mcp

import (
	"os"
	"path/filepath"

	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"paquidermus/internal/generar"
	"strings"
	"sync"
	"time"

	"paquidermus/esquema"
	"paquidermus/internal/digest"
	"paquidermus/internal/indice"
)

type req struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type herramienta struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func obj(props map[string]any, req ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": props}
	if len(req) > 0 {
		m["required"] = req
	}
	return m
}

var str = map[string]any{"type": "string"}

var (
	integer = map[string]any{"type": "integer"}
	boolean = map[string]any{"type": "boolean"}
	tokenP  = map[string]any{"type": "string", "description": "admin token (or env PAQUIDERMUS_TOKEN)"}
)

var herramientas = []herramienta{
	{"search", "Search .lnd blocks by text and filters. Hybrid (BM25 + vectors, RRF) when vectors exist for the configured model, else keyword; «mode» says which (hybrid-partial while only some blocks have vectors; «vectors» gives embedded/total). Returns path:line, type, id, title and excerpt. Read the full block with get. Hidden blocks (oculto: si / hidden: yes) are omitted unless include_hidden is true.",
		obj(map[string]any{"text": str, "type": str, "status": str, "file": str, "family": str, "max": integer, "keyword": boolean, "include_hidden": boolean})},
	{"get", "Exact .lnd text of a block by id, doc#id or anchor (PATH#ID@HASH). With an anchor it returns JSON with verified true/false, current_anchor and warning anchor-stale when the block changed. A hidden id looks like a missing one unless include_hidden is true.", obj(map[string]any{"id": str, "include_hidden": boolean}, "id")},
	{"resolve", "Batch-verify citations: for each anchor PATH#ID@HASH returns status ok|stale|missing|invalid and current_anchor (tombstone when deleted). Cite blocks by anchor and check them here. Hidden targets look missing unless include_hidden is true.",
		obj(map[string]any{"anchors": map[string]any{"type": "array", "items": str}, "include_hidden": boolean}, "anchors")},
	{"rel", "Outgoing and incoming relations of a block (depende_de, fuente, menciona…). Hidden targets look missing unless include_hidden is true.", obj(map[string]any{"id": str, "include_hidden": boolean}, "id")},
	{"context", "START HERE. Packs the blocks that answer a question (search hits, then 1-hop related blocks) into a token budget (default 2000). Returns ref file#id, type, status, score, content, omitted, mode, warnings. summaries=true packs each block as its 1–2 line extractive summary (title + first sentence) plus file summaries, so far more blocks fit (max_tokens is an alias of budget). format=\"lnd\" returns the same result as an lnd-1.1 document (blocks, then file summaries) instead of JSON. Hidden blocks are omitted unless include_hidden is true.",
		obj(map[string]any{"question": str, "budget": integer, "max_tokens": integer, "keyword": boolean, "summaries": boolean, "include_hidden": boolean, "format": str}, "question")},
	{"recall", "4-way Recall: BM25 + vector + graph (1-hop relations of the top hits) + temporal (dates in the query, or since/until as YYYY, YYYY-MM or YYYY-MM-DD; else newest first) lanes fused with Reciprocal Rank Fusion (k=60) and packed into max_tokens (default 2000). No LLM. The vector lane needs paquidermus-vec and embedded vectors; otherwise it is reported unavailable and the other lanes are fused. lanes: comma list to run a subset. Returns blocks (ref, anchor, type, rrf score, per-lane ranks, date, content), lanes (status, hits), used, omitted. Hidden blocks are omitted unless include_hidden is true.",
		obj(map[string]any{"query": str, "max_tokens": integer, "max": integer, "lanes": str, "since": str, "until": str, "include_hidden": boolean}, "query")},
	{"integrity_verify", "Read-only check of a signed integrity manifest (made by «paquidermus integrity build»; this tool never signs): Ed25519 signature, then the sha256 of every file and block against the disk. Returns status ok|modified|bad_signature|untrusted_key, trust (pinned, or self-signed = tamper-evident only), and changes (added/removed/modified files and blocks). public_key pins the signer (base64; default: config integrity_public_key). manifest is relative to the workspace (default .paquidermus/integrity.json). Hidden block ids show as (hidden) unless include_hidden is true.",
		obj(map[string]any{"manifest": str, "public_key": str, "include_hidden": boolean})},
	{"summary", "Extractive summaries, no LLM: per file its title and block counts by type; with blocks=true also each block's 1–2 line summary (title + first sentence of its description or body) and anchor. paths: optional files or folders (default all). Built from the indexed text, so Memory Defense redactions apply. Hidden blocks are left out unless include_hidden is true.",
		obj(map[string]any{"paths": map[string]any{"type": "array", "items": str}, "blocks": boolean, "include_hidden": boolean})},
	{"meta", "Metadata of indexed files, never content: path, size, mtime, MIME, profile, sha256, visible block count and types, hidden_blocks (a count only), Memory Defense redacted/blocked counts. paths: optional list of files or folders (default all). Hidden block types are counted in only when include_hidden is true.",
		obj(map[string]any{"paths": map[string]any{"type": "array", "items": str}, "include_hidden": boolean})},
	{"changes", "Changes after «since» (a cursor from a previous call, or an RFC3339 time; empty = from the start). Returns changes (deleted items have tombstone=true) and the next «cursor». Use it to stay current after context. Events of live hidden blocks are omitted unless include_hidden is true.",
		obj(map[string]any{"since": map[string]any{"type": []string{"string", "integer"}}, "max": integer, "include_hidden": boolean})},
	{"timeline", "Dated events of one block (e.g. a shipment) in date order: its own date fields (etd, eta…), blocks that point to it (milestones, customs, alerts), «event: DATE — text» lines of a @timeline, and with changes=true the index's change events. A hidden subject looks missing unless include_hidden is true.",
		obj(map[string]any{"id": str, "changes": boolean, "include_hidden": boolean}, "id")},
	{"stats", "Index stats: files, blocks, types, relations, schema; with vectors also «embeddings»: vectors embedded/total and, on a server, the embedding queue (pending new/changed and backfill, last error, fallback state).", obj(map[string]any{})},
	{"schema_diff", "Read-only. Compare two versions of one ontology pack (.lnd text in «old» and «new», each with exactly one @pack of the same id) and return proposed @schema-change operations (rename, add-alias, retire, move, change-relation) with content ids, plus notes for what the op set cannot express. «others»: the new versions of other packs, so a type that moved there is a move, not a retire. Nothing is written.",
		obj(map[string]any{"old": str, "new": str, "others": map[string]any{"type": "array", "items": str}}, "old", "new")},
	{"schema_impact", "Read-only. For the @schema-change blocks in «changes» (.lnd text), list per change the indexed blocks, files, packs, suggested views and citations it touches; stale_on_migrate marks citations that fmt --canonical would make stale. Also LND-CHG diagnostics. Nothing is applied.",
		obj(map[string]any{"changes": str, "include_hidden": boolean}, "changes")},
	{"inbox", "Read-only. Status of the inbox: each original under inbox/ (or inbox/«agent») with state processed | failed | waiting (dropped, not digested yet), its digest mode and digest path, and for failures the attempts and error. «state» filters, «max» caps the list (default 200). Nothing is digested or written: processing stays with `paquidermus inbox` or the server's watcher.",
		obj(map[string]any{"agent": str, "state": str, "max": integer})},
	// admin (need token)
	{"scan", "ADMIN (token). Reindex; fresh=true rebuilds from scratch.", obj(map[string]any{"fresh": boolean, "token": tokenP}, "token")},
	{"embed", "ADMIN (token). Incremental embeddings; regenerate=true rebuilds after a model change (paquidermus-vec only). On a server it queues the work and returns at once; search keeps working (keyword, then hybrid-partial, then hybrid).", obj(map[string]any{"regenerate": boolean, "token": tokenP}, "token")},
	{"schema_update", "ADMIN (token). Install a schema layer from a path or https URL and re-derive.", obj(map[string]any{"source": str, "token": tokenP}, "source", "token")},
	{"index", "ADMIN (token). Regenerate INDEX.lnd, AGENTS.md and llms.txt.", obj(map[string]any{"token": tokenP}, "token")},
	{"verify", "ADMIN (token). Rebuild from scratch in a temp file and compare with the incremental index.", obj(map[string]any{"token": tokenP}, "token")},
}

// Deprecated Spanish tool names (one release).
var aliasTool = map[string]string{"buscar": "search", "leer_bloque": "get", "vecinos": "rel", "cambios": "changes"}

// Admin tools: run only with a valid token.
var admin = map[string]bool{"scan": true, "embed": true, "schema_update": true, "index": true, "verify": true}

// TokenFrom returns the presented token: tool param «token», else env PAQUIDERMUS_TOKEN.
// A future HTTP transport passes indice.BearerToken(r.Header.Get("Authorization")) instead.
func TokenFrom(a map[string]any) string {
	if t := s(a, "token"); t != "" {
		return t
	}
	return os.Getenv("PAQUIDERMUS_TOKEN")
}

// Authz decides read and admin access for one tool call (args = tool arguments).
type Authz struct {
	Read  func(args map[string]any) error
	Write func(args map[string]any) error
	// HTTP: the transport authenticates (Bearer); tools that read server paths are hidden.
	HTTP bool
	// Embed / Stats: set from Session hooks (serve): «embed» queues instead of blocking; stats adds the queue.
	Embed func(ws *indice.Workspace, regenerate bool) (string, error)
	Stats func(ws *indice.Workspace) any
}

// WorkspaceAuthz: stdio rules (mcp_auth_read/write of the workspace, token param or env).
func WorkspaceAuthz(ws *indice.Workspace) Authz {
	return Authz{
		Read:  func(a map[string]any) error { return ws.AuthorizeRead(TokenFrom(a)) },
		Write: func(a map[string]any) error { return ws.AuthorizeWrite(TokenFrom(a)) },
	}
}

// Session holds the per-workspace refresh state shared by stdio and HTTP.
type Session struct {
	WS     *indice.Workspace
	Mu     sync.Mutex // serializes calls on WS (SQLite has one connection)
	ultimo time.Time
	avisos []indice.Warning
	// NoRefresh: the caller keeps the index fresh (serve has a watcher).
	NoRefresh bool
	// EmbedHook (serve): the «embed» tool queues work in the background. Called with Mu held.
	EmbedHook func(ws *indice.Workspace, regenerate bool) (string, error)
	// StatsHook (serve): extra «embeddings» object for the stats tool. Called with Mu held.
	StatsHook func(ws *indice.Workspace) any
}

func (s *Session) fresco() {
	if s.NoRefresh {
		return
	}
	if time.Since(s.ultimo) > 2*time.Second {
		s.avisos = s.WS.Refresh()
		s.ultimo = time.Now()
	}
}

// Handle answers one JSON-RPC message. It returns nil for notifications.
func (s *Session) Handle(raw []byte, az Authz) map[string]any {
	var q req
	if err := json.Unmarshal(raw, &q); err != nil {
		return map[string]any{"jsonrpc": "2.0", "id": json.RawMessage("null"), "error": map[string]any{"code": -32700, "message": "invalid JSON"}}
	}
	if len(q.ID) == 0 {
		return nil // notification
	}
	res := func(r any) map[string]any { return map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": r} }
	switch q.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(q.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		ins := "Workspace .lnd memory. Use search, then get; do not request whole files. Admin tools (scan, embed, schema_update, index, verify) need the token."
		if az.HTTP {
			ins = "Namespace .lnd memory (files dropped in inbox/ are digested into digest/*.lnd). Start with context or search, then get. Admin tools need an admin-scoped Bearer token."
		}
		return res(map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "paquidermus", "version": indice.Version},
			"instructions":    ins,
		})
	case "ping":
		return res(map[string]any{})
	case "tools/list":
		return res(map[string]any{"tools": toolsFor(az.HTTP)})
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		json.Unmarshal(q.Params, &p)
		s.Mu.Lock()
		defer s.Mu.Unlock()
		// the automatic refresh is a read: it runs only after read auth passes
		if az.Read(p.Arguments) == nil {
			s.fresco()
		}
		if az.Embed == nil {
			az.Embed = s.EmbedHook
		}
		if az.Stats == nil {
			az.Stats = s.StatsHook
		}
		txt, err := llamarCon(s.WS, p.Name, p.Arguments, az)
		if err == nil && len(s.avisos) > 0 && !admin[canon(p.Name)] {
			txt = conAvisos(canon(p.Name), txt, s.avisos)
		}
		if err != nil {
			return res(map[string]any{"content": []any{map[string]any{"type": "text", "text": err.Error()}}, "isError": true})
		}
		return res(map[string]any{"content": []any{map[string]any{"type": "text", "text": txt}}})
	}
	return map[string]any{"jsonrpc": "2.0", "id": q.ID, "error": map[string]any{"code": -32601, "message": "unknown method: " + q.Method}}
}

// httpHidden: tools not offered over HTTP (schema_update reads server paths).
var httpHidden = map[string]bool{"schema_update": true}

func toolsFor(http bool) []herramienta {
	if !http {
		return herramientas
	}
	var out []herramienta
	for _, h := range herramientas {
		if httpHidden[h.Name] {
			continue
		}
		props := map[string]any{}
		for k, v := range h.InputSchema["properties"].(map[string]any) {
			if k != "token" {
				props[k] = v
			}
		}
		var reqd []string
		if r, ok := h.InputSchema["required"].([]string); ok {
			for _, x := range r {
				if x != "token" {
					reqd = append(reqd, x)
				}
			}
		}
		h.InputSchema = obj(props, reqd...)
		out = append(out, h)
	}
	return out
}

// Servir atiende MCP en r/w hasta EOF.
func Servir(ws *indice.Workspace, r io.Reader, w io.Writer) error {
	for _, m := range ws.StartupWarnings() {
		fmt.Fprintln(os.Stderr, m)
	}
	ses := &Session{WS: ws}
	az := WorkspaceAuthz(ws)
	enc := json.NewEncoder(w)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if m := ses.Handle([]byte(line), az); m != nil {
			enc.Encode(m)
		}
	}
	return sc.Err()
}

func canon(n string) string {
	if c, ok := aliasTool[n]; ok {
		return c
	}
	return n
}

// conAvisos adds «warnings»: inside the JSON object for search/stats, as a trailing JSON line for the rest.
func conAvisos(tool, txt string, av []indice.Warning) string {
	var m map[string]any
	if json.Unmarshal([]byte(txt), &m) == nil {
		m["warnings"] = av
		return js(m)
	}
	return strings.TrimRight(txt, "\n") + "\n\n" + js(map[string]any{"warnings": av})
}

func s(a map[string]any, k string) string {
	if v, ok := a[k].(string); ok {
		return v
	}
	return ""
}

func n(a map[string]any, k string) int {
	if v, ok := a[k].(float64); ok {
		return int(v)
	}
	return 0
}

// strs: a string array argument.
func strs(a map[string]any, k string) []string {
	var out []string
	if l, ok := a[k].([]any); ok {
		for _, x := range l {
			if v, ok := x.(string); ok {
				out = append(out, v)
			}
		}
	}
	return out
}

func flag(a map[string]any, k string) bool {
	switch v := a[k].(type) {
	case bool:
		return v
	case string:
		s := strings.ToLower(strings.TrimSpace(v))
		return s == "si" || s == "sí" || s == "true" || s == "yes" || s == "1"
	default:
		return false
	}
}

func readOpts(a map[string]any) indice.ReadOpts {
	return indice.ReadOpts{IncludeHidden: flag(a, "include_hidden")}
}

func js(v any) string {
	b, _ := json.MarshalIndent(v, "", " ")
	return string(b)
}

func llamar(ws *indice.Workspace, nombre string, a map[string]any) (string, error) {
	return llamarCon(ws, nombre, a, WorkspaceAuthz(ws))
}

func llamarCon(ws *indice.Workspace, nombre string, a map[string]any, az Authz) (string, error) {
	if a == nil {
		a = map[string]any{}
	}
	if nn, ok := aliasTool[nombre]; ok {
		nombre = nn
	}
	if az.HTTP && httpHidden[nombre] {
		return "", fmt.Errorf("%s is not available over HTTP: run it with the CLI on the server", nombre)
	}
	if admin[nombre] {
		if err := az.Write(a); err != nil {
			return "", err
		}
	} else if err := az.Read(a); err != nil {
		return "", err
	}
	switch nombre {
	case "search":
		f := indice.Filtro{Texto: s(a, "text") + s(a, "texto"), Archivo: s(a, "file"), Familia: s(a, "family"), Max: n(a, "max"), IncludeHidden: flag(a, "include_hidden"), Facetas: map[string]string{}}
		if t := s(a, "type"); t != "" {
			f.Tipo = strings.Split(t, ",")
		}
		if e := s(a, "status") + s(a, "estado"); e != "" {
			f.Facetas["estado"] = e
		}
		kw, _ := a["keyword"].(bool)
		res, mode, err := ws.Search(context.Background(), ws.NuevoCliente(), f, kw, false)
		if err != nil {
			return "", err
		}
		if res == nil {
			res = []indice.Resultado{}
		}
		out := map[string]any{"mode": mode, "results": res}
		if v := ws.VectorsLabel(); v != "" {
			out["vectors"] = v
		}
		return js(out), nil
	case "resolve":
		var as []string
		if l, ok := a["anchors"].([]any); ok {
			for _, x := range l {
				if v, ok := x.(string); ok {
					as = append(as, v)
				}
			}
		}
		if len(as) == 0 {
			return "", fmt.Errorf("resolve: «anchors» is empty")
		}
		return js(ws.ResolveAllOpts(as, readOpts(a))), nil
	case "get":
		o := readOpts(a)
		if indice.LooksLikeAnchor(s(a, "id")) {
			r := ws.ResolveOpts(s(a, "id"), true, o)
			if r.Status == indice.AnchorMissing {
				return "", fmt.Errorf("%s%s", r.Error, tumba(r))
			}
			return js(r), nil
		}
		res, err := ws.GetOpts(s(a, "id"), o)
		if err != nil {
			return "", err
		}
		if len(res) == 0 {
			return "", fmt.Errorf("no block %q", s(a, "id"))
		}
		var b strings.Builder
		for _, r := range res {
			au := ""
			if r.Author != nil && r.Author.Uncommitted {
				au = " author=uncommitted"
			} else if r.Author != nil && r.Author.Commit != "" {
				au = fmt.Sprintf(" commit=%s author=%q date=%s", r.Author.Commit, r.Author.Name, r.Author.Date)
			}
			fmt.Fprintf(&b, "// %s:%d anchor=%s%s\n%s\n\n", r.Ruta, r.Linea, r.Anchor, au, r.Texto)
		}
		return b.String(), nil
	case "timeline":
		ch, _ := a["changes"].(bool)
		r, ok, err := ws.TimelineOpts(s(a, "id"), ch, readOpts(a))
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("no block %q", s(a, "id"))
		}
		return js(r), nil
	case "schema_diff":
		if err := requeridos(a, "old", "new"); err != nil {
			return "", err
		}
		var otros []string
		if xs, ok := a["others"].([]any); ok {
			for _, x := range xs {
				if v, ok := x.(string); ok {
					otros = append(otros, v)
				}
			}
		}
		d, err := esquema.Diff(s(a, "old"), s(a, "new"), otros...)
		if err != nil {
			return "", err
		}
		return js(d), nil
	case "schema_impact":
		if err := requeridos(a, "changes"); err != nil {
			return "", err
		}
		r, err := ws.ImpactOpts(s(a, "changes"), readOpts(a))
		if err != nil {
			return "", err
		}
		return js(r), nil
	case "rel":
		e, err := ws.RelsOpts(s(a, "id"), readOpts(a))
		if err != nil {
			return "", err
		}
		return js(e), nil
	case "changes":
		c := ""
		for _, k := range []string{"since", "desde"} {
			switch v := a[k].(type) {
			case string:
				c = v
			case float64:
				c = fmt.Sprintf("%d", int64(v))
			}
		}
		r, err := ws.ChangesSinceOpts(c, n(a, "max"), readOpts(a))
		if err != nil {
			return "", err
		}
		return js(r), nil
	case "context":
		kw, _ := a["keyword"].(bool)
		b := n(a, "budget")
		if b <= 0 {
			b = n(a, "max_tokens")
		}
		r, err := ws.ContextWith(context.Background(), ws.NuevoCliente(), s(a, "question"), b, kw, readOpts(a), flag(a, "summaries"))
		if err != nil {
			return "", err
		}
		if s(a, "format") == "lnd" {
			return r.LND(), nil
		}
		return js(r), nil
	case "recall":
		o := indice.RecallOpts{Query: s(a, "query"), MaxTokens: n(a, "max_tokens"), Max: n(a, "max"), Since: s(a, "since"), Until: s(a, "until"), IncludeHidden: readOpts(a).IncludeHidden}
		if l := s(a, "lanes"); l != "" {
			o.Lanes = []string{l}
		}
		r, err := ws.Recall(context.Background(), ws.NuevoCliente(), o)
		if err != nil {
			return "", err
		}
		return js(r), nil
	case "integrity_verify":
		p, err := ws.ManifiestoDentro(s(a, "manifest"))
		if err != nil {
			return "", err
		}
		r, err := ws.VerifyIntegrity(p, s(a, "public_key"), readOpts(a).IncludeHidden)
		if err != nil {
			return "", err
		}
		return js(r), nil
	case "summary":
		r, err := ws.Summaries(strs(a, "paths"), flag(a, "blocks"), readOpts(a).IncludeHidden)
		if err != nil {
			return "", err
		}
		return js(map[string]any{"files": r}), nil
	case "meta":
		r, err := ws.FilesMeta(strs(a, "paths"), readOpts(a).IncludeHidden)
		if err != nil {
			return "", err
		}
		return js(map[string]any{"files": r}), nil
	case "inbox":
		st, err := digest.ReadStatus(ws.Raiz, s(a, "agent"))
		if err != nil {
			return "", err
		}
		max := n(a, "max")
		if max <= 0 {
			max = 200
		}
		filtro := strings.TrimSpace(s(a, "state"))
		files := []digest.StatusFile{}
		for _, f := range st.Files {
			if filtro != "" && f.State != filtro {
				continue
			}
			f.Error = ws.RedactarTexto(f.Error)
			files = append(files, f)
		}
		total := len(files)
		if len(files) > max {
			files = files[:max]
		}
		return js(map[string]any{"files": files, "total": total, "processed": st.Processed, "failed": st.Failed, "waiting": st.Waiting, "read_only": true}), nil
	case "stats":
		var emb any
		if az.Stats != nil {
			emb = az.Stats(ws)
		} else if v := ws.VectorsLabel(); v != "" {
			emb = map[string]any{"vectors": v}
		}
		if emb == nil {
			return js(ws.Stats()), nil
		}
		var m map[string]any
		b, _ := json.Marshal(ws.Stats())
		json.Unmarshal(b, &m)
		m["embeddings"] = emb // added key; the rest of the object is unchanged
		return js(m), nil
	case "scan":
		fresh, _ := a["fresh"].(bool)
		r, err := ws.Scan(".", fresh)
		if err != nil {
			return "", err
		}
		return r.String(), nil
	case "embed":
		reg, _ := a["regenerate"].(bool)
		if az.Embed != nil {
			return az.Embed(ws, reg)
		}
		r, err := ws.Embeber(context.Background(), ws.Embedder(), reg)
		if err != nil {
			return "", err
		}
		return r.String(), nil
	case "schema_update":
		src, err := indice.ReadSource(s(a, "source"))
		if err != nil {
			return "", err
		}
		k, nw, err := indice.SchemaUpdate(ws.Raiz, src, s(a, "source"))
		if err != nil {
			return "", err
		}
		ws.Cerrar()
		*ws = *nw
		return fmt.Sprintf("schema %s (%s) · %d definitions", ws.Esq.Version, ws.Esq.Hash, k), nil
	case "index":
		var out []string
		txt, err := generar.Indice(ws)
		if err != nil {
			return "", err
		}
		ag, err := generar.Agents(ws, 2000)
		if err != nil {
			return "", err
		}
		ll, err := generar.LlmsTxt(ws, 500)
		if err != nil {
			return "", err
		}
		for _, x := range [][2]string{{"INDEX.lnd", txt}, {"AGENTS.md", ag}, {"llms.txt", ll}} {
			ok, err := generar.Escribir(filepath.Join(ws.Raiz, x[0]), x[1])
			if err != nil {
				return "", err
			}
			st := "unchanged"
			if ok {
				st = "written"
			}
			out = append(out, st+" "+x[0])
		}
		return strings.Join(out, "\n"), nil
	case "verify":
		v, err := ws.Verificar()
		if err != nil {
			return "", err
		}
		return js(v), nil
	}
	return "", fmt.Errorf("unknown tool: %s", nombre)
}

func tumba(r indice.Resolution) string {
	if r.Tombstone == nil {
		return ""
	}
	return fmt.Sprintf(" (deleted: change #%d %s)", r.Tombstone.N, r.Tombstone.Cambio)
}

// requeridos: the named string arguments must be present and not blank (QA b14); the error
// becomes an isError result.
func requeridos(a map[string]any, ks ...string) error {
	for _, k := range ks {
		if strings.TrimSpace(s(a, k)) == "" {
			return fmt.Errorf("missing required argument «%s»", k)
		}
	}
	return nil
}
