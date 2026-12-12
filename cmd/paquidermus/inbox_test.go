package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paquidermus/internal/indice"
)

func TestInboxPasadaIndexesWithoutTouchingOriginals(t *testing.T) {
	raiz := t.TempDir()
	w, err := indice.Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	orig := filepath.Join(raiz, "inbox", "agent-a", "memo.txt")
	os.MkdirAll(filepath.Dir(orig), 0o755)
	os.WriteFile(orig, []byte("the zebracorn meeting notes"), 0o644)
	os.WriteFile(filepath.Join(raiz, "inbox", "broken.docx"), []byte("junk"), 0o644)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(orig, old, old)

	r, err := inboxPasada(w, "agent-a", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Written) != 1 || len(r.Failed) != 0 {
		t.Fatalf("agent-a run: %+v", r)
	}
	hits, _, err := w.Consulta(indice.Filtro{Texto: "zebracorn", Max: 5})
	if err != nil || len(hits) == 0 {
		t.Fatalf("the digest must be searchable right away: %v %v", hits, err)
	}
	if b, _ := os.ReadFile(orig); string(b) != "the zebracorn meeting notes" {
		t.Fatal("original modified")
	}

	r, _ = inboxPasada(w, "", 0)
	if len(r.Failed) != 1 || r.Failed[0] != "broken.docx" {
		t.Fatalf("full run must report the broken file: %+v", r)
	}
	if lg, _ := os.ReadFile(filepath.Join(raiz, indice.Dir, "log.lnd")); !strings.Contains(string(lg), "archivo: inbox/broken.docx") || !strings.Contains(string(lg), "codigo: "+indice.CodeInboxFailed) {
		t.Fatalf("the failure must be in log.lnd:\n%s", lg)
	}
	var out bytes.Buffer
	inboxEstado(&out, w, false)
	s := out.String()
	if !strings.Contains(s, "processed") || !strings.Contains(s, "failed") || !strings.Contains(s, "broken.docx") {
		t.Fatalf("status output:\n%s", s)
	}
}
