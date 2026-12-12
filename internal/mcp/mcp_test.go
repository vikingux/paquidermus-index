package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/indice"
)

func TestMCP(t *testing.T) {
	raiz := t.TempDir()
	os.WriteFile(filepath.Join(raiz, "a.lnd"), []byte("# A\n\n@tarea t-1\ntitulo: Índice urgente\nestado: pendiente\n@@\n"), 0o644)
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.Scan(".", false)
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"buscar","arguments":{"texto":"indice","estado":"pending"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"leer_bloque","arguments":{"id":"t-1"}}}`,
	}, "\n")
	var out bytes.Buffer
	if err := Servir(w, strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("respuestas: %d\n%s", len(lines), out.String())
	}
	var r struct {
		Result struct {
			Content []struct{ Text string } `json:"content"`
		} `json:"result"`
	}
	json.Unmarshal([]byte(lines[2]), &r)
	if !strings.Contains(r.Result.Content[0].Text, `"t-1"`) {
		t.Fatalf("buscar: %s", lines[2])
	}
	json.Unmarshal([]byte(lines[3]), &r)
	if !strings.HasPrefix(strings.SplitN(r.Result.Content[0].Text, "\n", 2)[1], "@tarea t-1") {
		t.Fatalf("leer_bloque: %s", lines[3])
	}
}

func TestAuthAdmin(t *testing.T) {
	raiz := t.TempDir()
	os.WriteFile(filepath.Join(raiz, "a.lnd"), []byte("# A\n\n@tarea t-1\ntitulo: Uno\n@@\n"), 0o644)
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	t.Setenv("PAQUIDERMUS_TOKEN", "")
	// read-only open, admin disabled without token
	if _, err := llamar(w, "search", map[string]any{"text": "uno"}); err != nil {
		t.Fatal(err)
	}
	if _, err := llamar(w, "scan", nil); err != indice.ErrNoToken {
		t.Fatalf("no token configured: %v", err)
	}
	tok, err := w.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := os.ReadFile(filepath.Join(raiz, ".paquidermus", "config.lnd"))
	if strings.Contains(string(cfg), tok) || !strings.Contains(string(cfg), "mcp_token: sha256:"+indice.HashToken(tok)) {
		t.Fatalf("config must hold only the hash:\n%s", cfg)
	}
	for _, name := range []string{"scan", "index", "verify", "embed", "schema_update"} {
		if _, err := llamar(w, name, map[string]any{"token": "wrong"}); err != indice.ErrBadToken {
			t.Fatalf("%s with wrong token: %v", name, err)
		}
		if _, err := llamar(w, name, nil); err != indice.ErrBadToken {
			t.Fatalf("%s without token: %v", name, err)
		}
	}
	if _, err := llamar(w, "scan", map[string]any{"token": tok, "fresh": true}); err != nil {
		t.Fatalf("scan with token: %v", err)
	}
	t.Setenv("PAQUIDERMUS_TOKEN", tok)
	if out, err := llamar(w, "index", nil); err != nil || !strings.Contains(out, "INDEX.lnd") {
		t.Fatalf("index via env: %v %s", err, out)
	}
	// reopen: hash survives config reload; secret:// env reference; plain token refused
	w2, _ := indice.Abrir(raiz)
	defer w2.Cerrar()
	if err := w2.Authorize(tok); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PQ_ADMIN", "s3cret")
	w2.MCPToken = "secret://env/PQ_ADMIN"
	if w2.Authorize("s3cret") != nil || w2.Authorize("nope") == nil {
		t.Fatal("secret:// env")
	}
	w2.MCPToken = "s3cret"
	if w2.Authorize("s3cret") == nil {
		t.Fatal("plain token in config must be refused")
	}
	if indice.BearerToken("Bearer abc") != "abc" || indice.BearerToken("Basic x") != "" {
		t.Fatal("bearer")
	}
}

func TestSearchModeKeywordFallback(t *testing.T) {
	raiz := t.TempDir()
	os.WriteFile(filepath.Join(raiz, "a.lnd"), []byte("# A\n\n@tarea t-1\ntitulo: Uno\n@@\n"), 0o644)
	w, _ := indice.Init(raiz)
	defer w.Cerrar()
	w.Scan(".", false)
	out, err := llamar(w, "search", map[string]any{"text": "uno"})
	if err != nil || !strings.Contains(out, `"mode": "keyword"`) {
		t.Fatalf("%v %s", err, out)
	}
}

func TestMCPWarnings(t *testing.T) {
	raiz := t.TempDir()
	os.WriteFile(filepath.Join(raiz, "a.lnd"), []byte("# A\n\n@tarea t-1\ntitulo: Uno\n@@\n\n@tarea t-1\ntitulo: Otro\n@@\n"), 0o644)
	w, _ := indice.Init(raiz)
	defer w.Cerrar()
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search","arguments":{"text":"uno"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get","arguments":{"id":"a#t-1"}}}`
	var out bytes.Buffer
	Servir(w, strings.NewReader(in), &out)
	ls := strings.Split(strings.TrimSpace(out.String()), "\n")
	for i, l := range ls {
		if !strings.Contains(l, `duplicate-id`) || !strings.Contains(l, `warnings`) || strings.Contains(l, `"isError":true`) {
			t.Fatalf("resp %d: %s", i, l)
		}
	}
}

func wsAuth(t *testing.T, cfg string) *indice.Workspace {
	t.Helper()
	raiz := t.TempDir()
	os.WriteFile(filepath.Join(raiz, "a.lnd"), []byte("# A\n\n@tarea t-1\ntitulo: Uno\n@@\n"), 0o644)
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	w.Cerrar()
	p := filepath.Join(raiz, ".paquidermus", "config.lnd")
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(b), "@config paquidermus\n", "@config paquidermus\n"+cfg, 1)), 0o644)
	w, err = indice.Abrir(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	if !strings.Contains(cfg, "nofill") {
		w.Scan(".", false)
	}
	return w
}

func TestAuthConfigurable(t *testing.T) {
	t.Setenv("PAQUIDERMUS_TOKEN", "")
	const W, R = "write-tok", "read-tok"
	hw, hr := "sha256:"+indice.HashToken(W), "sha256:"+indice.HashToken(R)
	type caso struct {
		name, cfg         string
		tok               string
		readOK, writeOK   bool
		readErr, writeErr error
	}
	casos := []caso{
		{"defaults, no token", "", "", true, false, nil, indice.ErrNoToken},
		{"defaults, write token", "mcp_token: " + hw + "\n", W, true, true, nil, nil},
		{"defaults, wrong token", "mcp_token: " + hw + "\n", "x", true, false, nil, indice.ErrBadToken},
		{"read token level, nothing configured", "mcp_auth_read: token\n", "", false, false, indice.ErrReadDisabled, indice.ErrNoToken},
		{"read token level, read token", "mcp_auth_read: token\nmcp_token_read: " + hr + "\nmcp_token: " + hw + "\n", R, true, false, nil, indice.ErrBadToken},
		{"read token level, write token reads too", "mcp_auth_read: token\nmcp_token_read: " + hr + "\nmcp_token: " + hw + "\n", W, true, true, nil, nil},
		{"read token level, only write token configured", "mcp_auth_read: token\nmcp_token: " + hw + "\n", W, true, true, nil, nil},
		{"read token level, no token presented", "mcp_auth_read: token\nmcp_token_read: " + hr + "\n", "", false, false, indice.ErrBadToken, indice.ErrNoToken},
		{"write none", "mcp_auth_write: none\n", "", true, true, nil, nil},
		{"read token + write none, no token", "mcp_auth_read: token\nmcp_auth_write: none\nmcp_token_read: " + hr + "\n", "", false, true, indice.ErrBadToken, nil},
		{"read none explicit + write token, read token cannot write", "mcp_auth_read: none\nmcp_token_read: " + hr + "\nmcp_token: " + hw + "\n", R, true, false, nil, indice.ErrBadToken},
		{"unknown level falls back to token", "mcp_auth_write: maybe\n", "", true, false, nil, indice.ErrNoToken},
	}
	for _, c := range casos {
		t.Run(c.name, func(t *testing.T) {
			w := wsAuth(t, c.cfg)
			args := map[string]any{"text": "uno", "id": "t-1"}
			if c.tok != "" {
				args["token"] = c.tok
			}
			for _, tool := range []string{"search", "get", "rel", "changes", "stats"} {
				_, err := llamar(w, tool, args)
				if (err == nil) != c.readOK || (c.readErr != nil && err != c.readErr) {
					t.Fatalf("%s: %v", tool, err)
				}
			}
			_, err := llamar(w, "verify", args)
			if (err == nil) != c.writeOK || (c.writeErr != nil && err != c.writeErr) {
				t.Fatalf("verify: %v", err)
			}
		})
	}
}

func TestAuthReadGatesRefresh(t *testing.T) {
	w := wsAuth(t, "mcp_auth_read: token\nmcp_token_read: sha256:"+indice.HashToken("r")+"\n// nofill\n")
	os.WriteFile(filepath.Join(w.Raiz, "b.lnd"), []byte("# B\n\n@tarea t-9\ntitulo: Nueve\n@@\n"), 0o644)
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"stats","arguments":{}}}`
	var out bytes.Buffer
	Servir(w, strings.NewReader(in), &out)
	if !strings.Contains(out.String(), "unauthorized") {
		t.Fatal(out.String())
	}
	if w.Stats().Archivos != 0 {
		t.Fatal("refresh scan must not run without read auth")
	}
	out.Reset()
	Servir(w, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"stats","arguments":{"token":"r"}}}`), &out)
	if w.Stats().Archivos != 2 {
		t.Fatalf("refresh with read token: %s", out.String())
	}
}

func TestNewReadToken(t *testing.T) {
	w := wsAuth(t, "mcp_auth_read: token\n")
	tok, err := w.NewReadToken()
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := os.ReadFile(filepath.Join(w.Raiz, ".paquidermus", "config.lnd"))
	if strings.Contains(string(cfg), tok) || !strings.Contains(string(cfg), "mcp_token_read: sha256:") {
		t.Fatal(string(cfg))
	}
	w2, _ := indice.Abrir(w.Raiz)
	defer w2.Cerrar()
	if w2.AuthorizeRead(tok) != nil || w2.AuthorizeWrite(tok) == nil {
		t.Fatal("read token: reads yes, writes no")
	}
	if len(w2.StartupWarnings()) != 0 {
		t.Fatal("no warning with write=token")
	}
	w2.MCPAuthWrite = indice.AuthNone
	if len(w2.StartupWarnings()) != 1 {
		t.Fatal("write none must warn")
	}
}

func TestContextAndChangesTools(t *testing.T) {
	w := wsAuth(t, "")
	out, err := llamar(w, "context", map[string]any{"question": "uno", "budget": float64(500)})
	if err != nil || !strings.Contains(out, `"ref": "a.lnd#t-1"`) || !strings.Contains(out, `"omitted"`) {
		t.Fatal(out, err)
	}
	out, err = llamar(w, "changes", map[string]any{})
	if err != nil || !strings.Contains(out, `"cursor"`) {
		t.Fatal(out, err)
	}
	var r struct{ Cursor string }
	json.Unmarshal([]byte(out), &r)
	out, _ = llamar(w, "changes", map[string]any{"since": r.Cursor})
	if !strings.Contains(out, `"changes": []`) {
		t.Fatal(out)
	}
}

func TestResolveAndGetAnchorTools(t *testing.T) {
	w := wsAuth(t, "")
	rs, _ := w.Get("t-1")
	a := rs[0].Anchor
	out, err := llamar(w, "get", map[string]any{"id": a})
	if err != nil || !strings.Contains(out, `"verified": true`) {
		t.Fatal(out, err)
	}
	stale := a[:len(a)-12] + "000000000000"
	out, _ = llamar(w, "get", map[string]any{"id": stale})
	if !strings.Contains(out, `"verified": false`) || !strings.Contains(out, "anchor-stale") || !strings.Contains(out, `"current_anchor": "`+a) {
		t.Fatal(out)
	}
	if _, err := llamar(w, "get", map[string]any{"id": "a.lnd#t-404@000000000000"}); err == nil {
		t.Fatal("missing must error")
	}
	out, err = llamar(w, "resolve", map[string]any{"anchors": []any{a, stale, "a.lnd#zz@000000000000"}})
	if err != nil || strings.Count(out, `"status": "ok"`) != 1 || strings.Count(out, `"status": "stale"`) != 1 || strings.Count(out, `"status": "missing"`) != 1 {
		t.Fatal(out, err)
	}
	// resolve is a read tool: gated by read auth
	w2 := wsAuth(t, "mcp_auth_read: token\nmcp_token_read: sha256:"+indice.HashToken("r")+"\n")
	if _, err := llamar(w2, "resolve", map[string]any{"anchors": []any{a}}); err == nil {
		t.Fatal("resolve must need the read token")
	}
}
