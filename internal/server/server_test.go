package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paquidermus/internal/lnd"
)

type env struct {
	t    *testing.T
	root string
	s    *Server
	ts   *httptest.Server
	tok  map[string]string
}

func setup(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	e := &env{t: t, root: root, tok: map[string]string{}}
	for _, x := range []struct{ name, ns, scope string }{
		{"reader-a", "alpha", ScopeRead},
		{"writer-a", "alpha", ScopeWrite},
		{"admin-a", "alpha", ScopeAdmin},
		{"writer-b", "beta", ScopeWrite},
		{"ops", "*", ScopeAdmin},
	} {
		tok, err := NewToken(root, x.name, []string{x.ns}, x.scope)
		if err != nil {
			t.Fatal(err)
		}
		e.tok[x.name] = tok
	}
	cfg, _ := os.ReadFile(filepath.Join(root, ConfigFile))
	for _, tok := range e.tok {
		if strings.Contains(string(cfg), tok) {
			t.Fatal("server.lnd must hold only hashes")
		}
	}
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	s.Log = io.Discard
	e.s = s
	e.ts = httptest.NewServer(s.Handler())
	t.Cleanup(func() { e.ts.Close(); s.Close() })
	return e
}

func (e *env) do(method, path, tok string, body io.Reader, ctype string) (int, string) {
	e.t.Helper()
	rq, _ := http.NewRequest(method, e.ts.URL+path, body)
	if tok != "" {
		rq.Header.Set("Authorization", "Bearer "+tok)
	}
	if ctype != "" {
		rq.Header.Set("Content-Type", ctype)
	}
	r, err := http.DefaultClient.Do(rq)
	if err != nil {
		e.t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func (e *env) put(ns, path, tok, content string) (int, string) {
	return e.do("PUT", "/ingest/"+ns+"/"+path, tok, strings.NewReader(content), "")
}

// tool calls an MCP tool and returns (text, isError).
func (e *env) tool(ns, tok, name string, args map[string]any) (string, bool, int) {
	e.t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	code, out := e.do("POST", "/mcp/"+ns, tok, bytes.NewReader(b), "application/json")
	if code != 200 {
		return out, true, code
	}
	var r struct {
		Result struct {
			Content []struct{ Text string } `json:"content"`
			IsError bool                    `json:"isError"`
		} `json:"result"`
	}
	json.Unmarshal([]byte(out), &r)
	if len(r.Result.Content) == 0 {
		e.t.Fatalf("bad MCP reply: %s", out)
	}
	return r.Result.Content[0].Text, r.Result.IsError, code
}

func TestAuthScopes(t *testing.T) {
	e := setup(t)
	if c, _ := e.put("alpha", "a.md", "", "x"); c != 401 {
		t.Fatalf("no token: %d", c)
	}
	if c, _ := e.put("alpha", "a.md", "pq_wrong", "x"); c != 401 {
		t.Fatalf("wrong token: %d", c)
	}
	if c, _ := e.put("alpha", "a.md", e.tok["reader-a"], "x"); c != 403 {
		t.Fatalf("read token must not upload: %d", c)
	}
	if c, out := e.put("alpha", "a.md", e.tok["writer-a"], "# Hello\n\nquokka facts"); c != 201 {
		t.Fatalf("write token upload: %d %s", c, out)
	}
	if txt, isErr, _ := e.tool("alpha", e.tok["reader-a"], "search", map[string]any{"text": "quokka"}); isErr || !strings.Contains(txt, "digest/a.md.lnd") {
		t.Fatalf("reader search: %v %s", isErr, txt)
	}
	for _, name := range []string{"reader-a", "writer-a"} {
		if txt, isErr, _ := e.tool("alpha", e.tok[name], "scan", nil); !isErr || !strings.Contains(txt, "admin scope") {
			t.Fatalf("%s must not run admin tools: %s", name, txt)
		}
	}
	if txt, isErr, _ := e.tool("alpha", e.tok["admin-a"], "scan", map[string]any{"fresh": true}); isErr {
		t.Fatalf("admin scan: %s", txt)
	}
	if txt, isErr, _ := e.tool("alpha", e.tok["admin-a"], "schema_update", map[string]any{"source": "/etc/passwd"}); !isErr || !strings.Contains(txt, "not available over HTTP") {
		t.Fatalf("schema_update must be off over HTTP: %s", txt)
	}
	// tools/list over HTTP has no token param and no schema_update
	code, out := e.do("POST", "/mcp/alpha", e.tok["reader-a"], strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), "application/json")
	if code != 200 || strings.Contains(out, `"token"`) || strings.Contains(out, "schema_update") {
		t.Fatalf("tools/list: %d %s", code, out)
	}
	// notifications → 202, GET → 405, foreign Origin → 403, single-ns token may use /mcp
	if c, _ := e.do("POST", "/mcp/alpha", e.tok["reader-a"], strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`), "application/json"); c != 202 {
		t.Fatalf("notification: %d", c)
	}
	if c, _ := e.do("GET", "/mcp/alpha", e.tok["reader-a"], nil, ""); c != 405 {
		t.Fatalf("GET: %d", c)
	}
	rq, _ := http.NewRequest("POST", e.ts.URL+"/mcp/alpha", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	rq.Header.Set("Authorization", "Bearer "+e.tok["reader-a"])
	rq.Header.Set("Origin", "https://evil.example")
	if r, _ := http.DefaultClient.Do(rq); r.StatusCode != 403 {
		t.Fatalf("origin: %d", r.StatusCode)
	}
	if c, out := e.do("POST", "/mcp", e.tok["reader-a"], strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`), ""); c != 200 {
		t.Fatalf("/mcp single namespace: %d %s", c, out)
	}
	if c, _ := e.do("POST", "/mcp", e.tok["ops"], strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`), ""); c != 400 {
		t.Fatalf("/mcp with a * token must ask for a namespace: %d", c)
	}
}

func TestNamespaceIsolation(t *testing.T) {
	e := setup(t)
	if c, out := e.put("beta", "secret.txt", e.tok["writer-b"], "the beta launch code is zebra42"); c != 201 {
		t.Fatalf("beta upload: %d %s", c, out)
	}
	e.put("alpha", "pub.txt", e.tok["writer-a"], "alpha public note")
	for _, name := range []string{"reader-a", "writer-a", "admin-a"} {
		tk := e.tok[name]
		if _, _, code := e.tool("beta", tk, "search", map[string]any{"text": "zebra42"}); code != 403 {
			t.Fatalf("%s reached beta MCP: %d", name, code)
		}
		if c, _ := e.do("GET", "/files/beta/inbox/secret.txt", tk, nil, ""); c != 403 {
			t.Fatalf("%s downloaded from beta: %d", name, c)
		}
		if c, _ := e.put("beta", "x.txt", tk, "x"); c != 403 {
			t.Fatalf("%s uploaded to beta: %d", name, c)
		}
		if txt, _, _ := e.tool("alpha", tk, "search", map[string]any{"text": "zebra42"}); strings.Contains(txt, "zebra42") {
			t.Fatalf("beta content leaked into alpha: %s", txt)
		}
	}
	// a token never creates or reaches a namespace outside its list
	if c, _ := e.put("gamma", "x.txt", e.tok["writer-a"], "x"); c != 403 {
		t.Fatalf("writer-a created gamma: %d", c)
	}
	if _, err := os.Stat(filepath.Join(e.root, "gamma")); err == nil {
		t.Fatal("gamma must not exist")
	}
	_, out := e.do("GET", "/namespaces", e.tok["writer-a"], nil, "")
	if strings.Contains(out, "beta") || !strings.Contains(out, "alpha") {
		t.Fatalf("namespaces list: %s", out)
	}
	// the * admin token sees both
	if txt, _, _ := e.tool("beta", e.tok["ops"], "search", map[string]any{"text": "zebra42"}); !strings.Contains(txt, "secret.txt") {
		t.Fatalf("ops on beta: %s", txt)
	}
	// hidden paths and traversal are refused
	for _, p := range []string{"/files/alpha/.paquidermus/config.lnd", "/files/alpha/inbox/..%2f..%2fbeta%2finbox%2fsecret.txt"} {
		if c, out := e.do("GET", p, e.tok["reader-a"], nil, ""); c == 200 {
			t.Fatalf("%s served: %s", p, out)
		}
	}
	for _, bad := range []string{"../x", "a/../../x", ".hidden", "a/.git/x", "a\\b"} {
		if _, err := cleanRel(bad); err == nil {
			t.Fatalf("cleanRel accepted %q", bad)
		}
	}
}

func TestIngestDigestQuery(t *testing.T) {
	e := setup(t)
	w := e.tok["writer-a"]
	md := "# Server notes\n\nThe pangolin protocol keeps embeddings private.\n\n@@\n@tarea fake-1\n---\n// not a comment\n  @@ indented\n"
	if c, out := e.put("alpha", "docs/notes.md", w, md); c != 201 || !strings.Contains(out, `"digest/docs/notes.md.lnd"`) {
		t.Fatalf("put md: %d %s", c, out)
	}
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	e.do("PUT", "/ingest/alpha/img/logo.png", w, bytes.NewReader(png), "")
	// multipart with two files and a dir
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	f1, _ := mw.CreateFormFile("file", "prices.csv")
	f1.Write([]byte("item,price\naxolotl,12\n"))
	f2, _ := mw.CreateFormFile("file", "data.json")
	f2.Write([]byte(`{"capybara": true}`))
	mw.Close()
	if c, out := e.do("POST", "/ingest/alpha?dir=batch", w, &buf, mw.FormDataContentType()); c != 201 || !strings.Contains(out, "inbox/batch/prices.csv") {
		t.Fatalf("multipart: %d %s", c, out)
	}
	// a dropped .lnd is indexed as is (no digest)
	e.put("alpha", "plan.lnd", w, "# Plan\n\n@tarea t-ocelot\ntitulo: Ocelot task\nestado: pendiente\n@@\n")

	nsDir := filepath.Join(e.root, "alpha")
	// originals untouched
	if b, _ := os.ReadFile(filepath.Join(nsDir, "inbox/docs/notes.md")); string(b) != md {
		t.Fatal("original changed")
	}
	if b, _ := os.ReadFile(filepath.Join(nsDir, "inbox/img/logo.png")); !bytes.Equal(b, png) {
		t.Fatal("binary original changed")
	}
	if _, err := os.Stat(filepath.Join(nsDir, "digest/plan.lnd.lnd")); err == nil {
		t.Fatal(".lnd must not be digested")
	}
	// the md digest parses as exactly @fuente + one @nota (LND syntax in the text is escaped)
	src, _ := os.ReadFile(filepath.Join(nsDir, "digest/docs/notes.md.lnd"))
	d := lnd.Parse(string(src))
	if len(d.Bloques) != 2 || d.Bloques[0].Tipo != "fuente" || d.Bloques[1].Tipo != "nota" {
		t.Fatalf("digest blocks: %+v\n%s", d.Bloques, src)
	}
	if body := strings.Join(d.Bloques[1].Cuerpo, "\n"); !strings.Contains(body, "\n@tarea fake-1\n") || !strings.Contains(body, "\n@@\n") {
		t.Fatalf("escaped text must read back verbatim:\n%s", body)
	}
	// binary → metadata only
	pngDigest, _ := os.ReadFile(filepath.Join(nsDir, "digest/img/logo.png.lnd"))
	if !strings.Contains(string(pngDigest), "mime: image/png") || !strings.Contains(string(pngDigest), "digest: meta") || !strings.Contains(string(pngDigest), "sha256: ") {
		t.Fatalf("png digest:\n%s", pngDigest)
	}
	r := e.tok["reader-a"]
	for word, want := range map[string]string{"pangolin": "digest/docs/notes.md.lnd", "axolotl": "digest/batch/prices.csv.lnd", "capybara": "digest/batch/data.json.lnd", "ocelot": "inbox/plan.lnd"} {
		txt, isErr, _ := e.tool("alpha", r, "search", map[string]any{"text": word})
		if isErr || !strings.Contains(txt, want) {
			t.Fatalf("search %s: want %s\n%s", word, want, txt)
		}
	}
	txt, _, _ := e.tool("alpha", r, "context", map[string]any{"question": "pangolin protocol"})
	if !strings.Contains(txt, "pangolin") {
		t.Fatalf("context: %s", txt)
	}
	// relations: the chunk points at its source block
	if txt, _, _ := e.tool("alpha", r, "rel", map[string]any{"id": "f-docs-notes-md"}); !strings.Contains(txt, "f-docs-notes-md-1") {
		t.Fatalf("rel: %s", txt)
	}
	// same content → unchanged; other content → renamed; overwrite=1 → replaced
	if _, out := e.put("alpha", "docs/notes.md", w, md); !strings.Contains(out, `"unchanged"`) {
		t.Fatalf("same upload: %s", out)
	}
	if _, out := e.put("alpha", "docs/notes.md", w, "v2"); !strings.Contains(out, "inbox/docs/notes-2.md") {
		t.Fatalf("rename: %s", out)
	}
	if _, out := e.do("PUT", "/ingest/alpha/docs/notes.md?overwrite=1", w, strings.NewReader("# Notes v3\n\nwombat"), ""); !strings.Contains(out, `"replaced"`) {
		t.Fatalf("overwrite: %s", out)
	}
	if txt, _, _ := e.tool("alpha", r, "search", map[string]any{"text": "pangolin"}); strings.Contains(txt, "notes.md.lnd") {
		t.Fatalf("stale digest still indexed: %s", txt)
	}
	// deleting an original removes its digest on the next pass
	os.Remove(filepath.Join(nsDir, "inbox/batch/prices.csv"))
	n, _ := e.s.Open("alpha")
	pr, _ := e.s.Process(n)
	if len(pr.Digest.Removed) != 1 {
		t.Fatalf("removed: %+v", pr.Digest)
	}
	// files API: listing and download
	if c, out := e.do("GET", "/files/alpha/inbox/docs/", r, nil, ""); c != 200 || !strings.Contains(out, "notes.md") {
		t.Fatalf("listing: %d %s", c, out)
	}
	if c, out := e.do("GET", "/files/alpha/VFS.md", r, nil, ""); c != 200 || !strings.Contains(out, "/inbox/") {
		t.Fatalf("VFS.md: %d %s", c, out)
	}
	// upload limit
	e.s.Cfg.MaxUploadMB = 1
	if c, _ := e.put("alpha", "big.txt", w, strings.Repeat("x", 2<<20)); c != 413 {
		t.Fatalf("limit: %d", c)
	}
}

func TestWatcherPicksUpDroppedFiles(t *testing.T) {
	e := setup(t)
	e.s.Cfg.Debounce = 100 * time.Millisecond
	e.s.Cfg.Poll = 0
	stop := make(chan struct{})
	ctx, cancel := contextWithStop(stop)
	defer cancel()
	go e.s.Watch(ctx)
	time.Sleep(200 * time.Millisecond)
	// another tool (copyparty, rsync, an agent with volume access) writes straight into the inbox
	os.MkdirAll(filepath.Join(e.root, "alpha", "inbox", "drop"), 0o755)
	os.WriteFile(filepath.Join(e.root, "alpha", "inbox", "drop", "memo.txt"), []byte("the narwhal budget is approved"), 0o644)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if txt, _, _ := e.tool("alpha", e.tok["reader-a"], "search", map[string]any{"text": "narwhal"}); strings.Contains(txt, "memo.txt") {
			close(stop)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("watcher did not index the dropped file")
}

func TestConfigParsing(t *testing.T) {
	t.Setenv("PQ_TEST_TOKEN", "pq_envtoken")
	c, _ := ParseConfig("@config server\nlisten: :9000\npoll: nope\nbogus: 1\n@@\n\n@token env-agent\nhash: secret://env/PQ_TEST_TOKEN\nnamespaces: alpha, BAD!\naccess: write\n@@\n\n@token plain\nhash: pq_plaintext\nnamespaces: alpha\n@@\n\n@token badscope\nhash: sha256:" + strings.Repeat("a", 64) + "\nnamespaces: alpha\nscope: root\n@@\n")
	if c.Listen != ":9000" || c.Poll != 60*time.Second {
		t.Fatalf("config: %+v", c)
	}
	if len(c.Tokens) != 1 || c.Lookup("pq_envtoken") == nil || c.Lookup("pq_plaintext") != nil {
		t.Fatalf("tokens: %+v", c.Tokens)
	}
	if got := fmt.Sprint(c.Tokens[0].Namespaces); got != "[alpha]" {
		t.Fatalf("namespaces: %s", got)
	}
	if len(c.Warnings) < 4 {
		t.Fatalf("warnings: %v", c.Warnings)
	}
}

// TestIngestP0Gate: un .lnd con errores P0 (bloque sin cerrar, id duplicado,
// secreto en claro) no entra en el índice; con solo avisos sí entra.
func TestIngestP0Gate(t *testing.T) {
	e := setup(t)
	w := e.tok["writer-a"]
	// P0: dos bloques con el mismo id
	dup := "# Plan\n\n@tarea t1\ntitulo: Una\n@@\n\n@tarea t1\ntitulo: Dos\n@@\n"
	if c, out := e.put("alpha", "malo.lnd", w, dup); c != 400 || !strings.Contains(out, "P0:") {
		t.Fatalf("duplicado debe ser rechazado: %d %s", c, out)
	}
	if _, err := os.Stat(filepath.Join(e.root, "alpha", "inbox/malo.lnd")); err == nil {
		t.Fatal("el .lnd rechazado no debe quedar en inbox")
	}
	// P0: secreto en claro
	sec := "# Plan\n\n@secret s1\nvalor: hunter2\n@@\n"
	if c, out := e.put("alpha", "sec.lnd", w, sec); c != 400 || !strings.Contains(out, "P0:") {
		t.Fatalf("secreto en claro debe ser rechazado: %d %s", c, out)
	}
	// Solo avisos (clave sin registrar + sin cierre): entra
	ok := "# Plan\n\n@nota n1\ntitulo: Con aviso\nseccion: 1\n@@\n"
	if c, out := e.put("alpha", "aviso.lnd", w, ok); c != 201 {
		t.Fatalf("un .lnd solo con avisos debe entrar: %d %s", c, out)
	}
	// Un .md sigue entrando aunque su texto parezca .lnd
	if c, out := e.put("alpha", "libre.md", w, dup); c != 201 {
		t.Fatalf("un .md no lo toca la puerta P0: %d %s", c, out)
	}
}
