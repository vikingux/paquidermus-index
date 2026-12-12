package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"paquidermus/internal/indice"
)

func TestMCPRecall(t *testing.T) {
	w := wsOculto(t)
	listed := false
	for _, h := range herramientas {
		if h.Name == "recall" {
			listed = true
		}
	}
	if !listed {
		t.Fatal("recall not in tools/list")
	}
	out, err := llamar(w, "recall", map[string]any{"query": "lotus", "max_tokens": float64(500)})
	if err != nil {
		t.Fatal(err)
	}
	var r indice.RecallResult
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if r.MaxTokens != 500 || r.K != 60 || len(r.Lanes) != 4 || len(r.Blocks) == 0 || !strings.HasSuffix(r.Blocks[0].Ref, "#t-vis") {
		t.Fatalf("recall: %s", out)
	}
	// t-vis depends on the hidden t-hid: the graph lane must not surface it
	if strings.Contains(out, mcpTokHid) || strings.Contains(out, "HIDDEN_SECRET_BODY") || strings.Contains(out, "#t-hid") {
		t.Fatalf("hidden leak: %s", out)
	}
	out, err = llamar(w, "recall", map[string]any{"query": "lotus", "include_hidden": true, "lanes": "bm25,graph"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "#t-hid") || !strings.Contains(out, `"status": "off"`) {
		t.Fatalf("include_hidden / lanes: %s", out)
	}
	if _, err := llamar(w, "recall", map[string]any{"query": "lotus", "since": "soon"}); err == nil {
		t.Fatal("bad since must fail")
	}
}
