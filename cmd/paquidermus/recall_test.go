package main

import (
	"strings"
	"testing"
)

func TestRecallFlags(t *testing.T) {
	a := parse([]string{"recall", "pump", "maintenance", "--max-tokens", "50", "--lanes", "bm25,graph", "--since", "2026-03", "--json"})
	if strings.Join(a.pos, " ") != "recall pump maintenance" || a.n("max-tokens", 0) != 50 || a.s("lanes", "") != "bm25,graph" || a.s("since", "") != "2026-03" || !a.b("json") {
		t.Fatalf("parse: %+v", a)
	}
	if !strings.Contains(ayuda, "recall \"QUESTION\" [--max-tokens 2000]") {
		t.Fatal("recall missing from help")
	}
	if needsVec("recall", parse([]string{"recall", "x"}), t.TempDir()) {
		t.Fatal("recall without embeddings must not need vec")
	}
}
