package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paquidermus/internal/indice"
)

const (
	mcpTokVis = "VISIBLE_LOTUS_TOKEN"
	mcpTokHid = "HIDDEN_ZEBRA_TOKEN"
)

func wsOculto(t *testing.T) *indice.Workspace {
	t.Helper()
	raiz := t.TempDir()
	src := `# Notes

// profile: lnd-1.1 · scope: demo · id: notes

---

@task t-vis
title: Visible lotus ` + mcpTokVis + `
status: pending
depends_on: t-hid
@@

@task t-hid
title: Hidden zebra ` + mcpTokHid + `
oculto: si
status: pending
depends_on: t-vis

HIDDEN_SECRET_BODY
@@
`
	if err := os.WriteFile(filepath.Join(raiz, "notes.lnd"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestMCPSearchOculto(t *testing.T) {
	w := wsOculto(t)
	out, err := llamar(w, "search", map[string]any{"text": "TOKEN"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, mcpTokHid) || strings.Contains(out, "HIDDEN_SECRET_BODY") {
		t.Fatalf("search leaked hidden: %s", out)
	}
	if !strings.Contains(out, "t-vis") {
		t.Fatalf("search missed visible: %s", out)
	}
	out, err = llamar(w, "search", map[string]any{"text": mcpTokHid})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, mcpTokHid) || strings.Contains(out, "HIDDEN_SECRET_BODY") || strings.Contains(out, `"id": "t-hid"`) {
		t.Fatalf("search of hidden-only term leaked: %s", out)
	}
	out, err = llamar(w, "search", map[string]any{"text": mcpTokHid, "include_hidden": true})
	if err != nil || !strings.Contains(out, "t-hid") {
		t.Fatalf("search include_hidden: %v %s", err, out)
	}
}

func TestMCPGetOculto(t *testing.T) {
	w := wsOculto(t)
	_, err := llamar(w, "get", map[string]any{"id": "t-hid"})
	if err == nil || !strings.Contains(err.Error(), `no block "t-hid"`) {
		t.Fatalf("get hidden without flag must look missing: %v", err)
	}
	out, err := llamar(w, "get", map[string]any{"id": "t-hid", "include_hidden": true})
	if err != nil || !strings.Contains(out, "@task t-hid") || !strings.Contains(out, mcpTokHid) {
		t.Fatalf("get include_hidden: %v %s", err, out)
	}
	out, err = llamar(w, "get", map[string]any{"id": "t-vis"})
	if err != nil || !strings.Contains(out, "@task t-vis") {
		t.Fatalf("get visible: %v %s", err, out)
	}
}

func TestMCPGetAnchorOculto(t *testing.T) {
	w := wsOculto(t)
	rs, _ := w.GetOpts("t-hid", indice.ReadOpts{IncludeHidden: true})
	if len(rs) != 1 || rs[0].Anchor == "" {
		t.Fatalf("need hidden anchor: %+v", rs)
	}
	a := rs[0].Anchor
	_, err := llamar(w, "get", map[string]any{"id": a})
	if err == nil {
		t.Fatal("get hidden anchor without flag must fail")
	}
	// Do not reveal that the block exists: same class of error as a missing anchor.
	if !strings.Contains(err.Error(), "no block") {
		t.Fatalf("get hidden anchor error: %v", err)
	}
	out, err := llamar(w, "get", map[string]any{"id": a, "include_hidden": true})
	if err != nil || !strings.Contains(out, `"status": "ok"`) {
		t.Fatalf("get hidden anchor include_hidden: %v %s", err, out)
	}
}

func TestMCPContextOculto(t *testing.T) {
	w := wsOculto(t)
	out, err := llamar(w, "context", map[string]any{"question": mcpTokVis, "budget": float64(2000), "keyword": true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, mcpTokHid) || strings.Contains(out, "HIDDEN_SECRET_BODY") {
		t.Fatalf("context leaked hidden: %s", out)
	}
	if !strings.Contains(out, "t-vis") {
		t.Fatalf("context missed visible: %s", out)
	}
	out, err = llamar(w, "context", map[string]any{"question": mcpTokHid, "budget": float64(2000), "keyword": true, "include_hidden": true})
	if err != nil || !strings.Contains(out, "t-hid") {
		t.Fatalf("context include_hidden: %v %s", err, out)
	}
}

func TestMCPRelOculto(t *testing.T) {
	w := wsOculto(t)
	out, err := llamar(w, "rel", map[string]any{"id": "t-hid"})
	if err != nil {
		t.Fatal(err)
	}
	var es []indice.Enlace
	if err := json.Unmarshal([]byte(out), &es); err != nil {
		t.Fatalf("json: %v %s", err, out)
	}
	if len(es) != 0 {
		t.Fatalf("rel of hidden id leaked: %s", out)
	}
	out, err = llamar(w, "rel", map[string]any{"id": "t-vis"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `"exists": true`) && strings.Contains(out, "t-hid") {
		t.Fatalf("rel of visible leaked hidden target as existing: %s", out)
	}
	out, err = llamar(w, "rel", map[string]any{"id": "t-hid", "include_hidden": true})
	if err != nil || !strings.Contains(out, "t-vis") {
		t.Fatalf("rel include_hidden: %v %s", err, out)
	}
}

func TestMCPResolveOculto(t *testing.T) {
	w := wsOculto(t)
	rs, _ := w.GetOpts("t-hid", indice.ReadOpts{IncludeHidden: true})
	a := rs[0].Anchor
	out, err := llamar(w, "resolve", map[string]any{"anchors": []any{a}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"status": "missing"`) || strings.Contains(out, mcpTokHid) || strings.Contains(out, "HIDDEN_SECRET") {
		t.Fatalf("resolve hidden without flag: %s", out)
	}
	out, err = llamar(w, "resolve", map[string]any{"anchors": []any{a}, "include_hidden": true})
	if err != nil || !strings.Contains(out, `"status": "ok"`) {
		t.Fatalf("resolve include_hidden: %v %s", err, out)
	}
}

func TestMCPTimelineOculto(t *testing.T) {
	w := wsOculto(t)
	_, err := llamar(w, "timeline", map[string]any{"id": "t-hid"})
	if err == nil || !strings.Contains(err.Error(), `no block "t-hid"`) {
		t.Fatalf("timeline hidden without flag must look missing: %v", err)
	}
	out, err := llamar(w, "timeline", map[string]any{"id": "t-hid", "include_hidden": true})
	if err != nil || !strings.Contains(out, `"id": "t-hid"`) {
		t.Fatalf("timeline include_hidden: %v %s", err, out)
	}
}

func TestMCPChangesOculto(t *testing.T) {
	w := wsOculto(t)
	src, err := os.ReadFile(filepath.Join(w.Raiz, "notes.lnd"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Raiz, "notes.lnd"), append(src, []byte("\n@task t-hid-new\ntitle: Later hidden\noculto: si\n@@\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	out, err := llamar(w, "changes", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `"id": "t-hid"`) || strings.Contains(out, `"id": "t-hid-new"`) {
		t.Fatalf("changes leaked hidden id: %s", out)
	}
	out, err = llamar(w, "changes", map[string]any{"include_hidden": true})
	if err != nil || !strings.Contains(out, `"id": "t-hid-new"`) {
		t.Fatalf("changes include_hidden: %v %s", err, out)
	}
}
