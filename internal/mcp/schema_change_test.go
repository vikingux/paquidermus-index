package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"paquidermus/esquema"
	"paquidermus/internal/indice"
)

// schema_diff and schema_impact are read-only tools: no token, and also offered over HTTP.
func TestSchemaChangeTools(t *testing.T) {
	t.Setenv("PAQUIDERMUS_TOKEN", "")
	w := wsAuth(t, "")
	viejo := "@pack p\nid: p\n@@\n\n@type a\nname: widget\n@@\n"
	nuevo := "@pack p\nid: p\n@@\n\n@type a\nname: gizmo\nalias: widget\n@@\n"
	txt, err := llamar(w, "schema_diff", map[string]any{"old": viejo, "new": nuevo})
	if err != nil {
		t.Fatal(err)
	}
	var d esquema.ResultadoDiff
	if json.Unmarshal([]byte(txt), &d) != nil || len(d.Changes) != 1 || d.Changes[0].Op != "rename" {
		t.Fatalf("schema_diff: %s", txt)
	}
	txt, err = llamar(w, "schema_impact", map[string]any{"changes": "@schema-change c1\nop: rename\npack: p\ntarget: task\nnew: chore\n@@\n"})
	if err != nil {
		t.Fatal(err)
	}
	var im indice.ImpactReport
	if json.Unmarshal([]byte(txt), &im) != nil || len(im.Changes) != 1 || len(im.Changes[0].Blocks) != 1 || im.Changes[0].Blocks[0].ID != "t-1" {
		t.Fatalf("schema_impact: %s", txt)
	}
	// QA b14, b09: missing arguments and a non-pack input are errors, not empty successes
	for _, c := range []struct {
		tool string
		args map[string]any
	}{{"schema_diff", map[string]any{"old": "x"}}, {"schema_impact", map[string]any{}}, {"schema_diff", map[string]any{"old": viejo, "new": "# data\n\n@task t1\n@@\n"}}} {
		if txt, err := llamar(w, c.tool, c.args); err == nil {
			t.Fatalf("%s %v: no error: %s", c.tool, c.args, txt)
		}
	}
	n := 0
	for _, h := range toolsFor(true) {
		if strings.HasPrefix(h.Name, "schema_diff") || h.Name == "schema_impact" {
			n++
		}
		if admin[h.Name] && (h.Name == "schema_diff" || h.Name == "schema_impact") {
			t.Fatal("schema change tools must be read-only")
		}
	}
	if n != 2 {
		t.Fatalf("over HTTP: %d", n)
	}
}
