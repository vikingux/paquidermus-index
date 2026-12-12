package indice

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrefijosPorModelo(t *testing.T) {
	w := &Workspace{Raiz: t.TempDir(), Emb: configEmbDefecto()}
	casos := []struct{ modelo, doc, query string }{
		{"nomic-embed-text", "search_document: ", "search_query: "},
		{"nomic-embed-text:latest", "search_document: ", "search_query: "},
		{"nomic-ai/nomic-embed-text-v2-moe", "search_document: ", "search_query: "},
		{"Nomic-Embed-Text:V1.5", "search_document: ", "search_query: "},
		{"embeddinggemma:300m", "title: none | text: ", "task: search result | query: "},
		{"google/embeddinggemma-300m", "title: none | text: ", "task: search result | query: "},
		{"intfloat/multilingual-e5-large", "passage: ", "query: "},
		{"jeffh/intfloat-multilingual-e5-large:f16", "passage: ", "query: "},
		{"bge-m3", "", ""},
		{"BAAI/bge-m3", "", ""},
		{"qwen3-embedding:0.6b", "", "Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery:"},
		{"Qwen/Qwen3-Embedding-8B", "", "Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery:"},
		{"mxbai-embed-large:335m", "", "Represent this sentence for searching relevant passages: "},
		{"mixedbread-ai/mxbai-embed-large-v1", "", "Represent this sentence for searching relevant passages: "},
		{"snowflake-arctic-embed:l", "", "Represent this sentence for searching relevant passages: "},
		{"Snowflake/snowflake-arctic-embed-m-v1.5", "", "Represent this sentence for searching relevant passages: "},
		{"snowflake-arctic-embed2", "", "query: "},
		{"Snowflake/snowflake-arctic-embed-l-v2.0", "", "query: "},
		{"nomic-embed-text@http://localhost:11434", "search_document: ", "search_query: "},
		{"modelo-desconocido", "", ""},
	}
	for _, c := range casos {
		p := w.Prefijos(c.modelo)
		if p.Doc != c.doc || p.Query != c.query {
			t.Errorf("%s: got %q / %q, want %q / %q", c.modelo, p.Doc, p.Query, c.doc, c.query)
		}
	}
	if _, ok := buscarPrefijos(tablaDefecto(), "modelo-desconocido"); ok {
		t.Error("unknown model should not match")
	}
}

func TestPrefijosOverrides(t *testing.T) {
	raiz := t.TempDir()
	os.MkdirAll(filepath.Join(raiz, Dir), 0o755)
	os.WriteFile(filepath.Join(raiz, Dir, "config.lnd"), []byte("@config c\nembeddings_prefix_document: none\nembeddings_prefix_query: \"q: \"\n@@\n"), 0o644)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.leerConfig()
	p := w.Prefijos("nomic-embed-text")
	if p.Doc != "" || p.Query != "q: " {
		t.Fatalf("overrides: %+v", p)
	}
	// workspace table layer wins over the embedded one
	os.WriteFile(filepath.Join(raiz, Dir, "embedding-modelos.lnd"), []byte("@nota x\npattern: bge-m3*\ndocument: \"d: \"\nquery: none\n@@\n"), 0o644)
	w.Emb.PrefDoc, w.Emb.PrefQuery = nil, nil
	if p := w.Prefijos("bge-m3:latest"); p.Doc != "d: " || p.Query != "" {
		t.Fatalf("workspace layer: %+v", p)
	}
	for in, want := range map[string]string{"none": "", "NONE": "", "": "", `"a: "`: "a: ", "raw": "raw", `"x\ny"`: "x\ny"} {
		if got := leerPrefijo(in); got != want {
			t.Errorf("leerPrefijo(%q)=%q", in, got)
		}
	}
}
