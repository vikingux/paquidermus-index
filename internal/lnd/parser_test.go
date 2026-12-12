package lnd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBasico(t *testing.T) {
	src := "# T\nintro\n\n// perfil: lnd-1.1 · id: doc-x\n\n---\n\n@tarea t-1\nestado: hecho\ndepende: t-0\nnotas::\nuno\n.@@ dos\n::\n\nCuerpo @(t-0 ver)\n// oculto\n.@@\n@@\n\nsuelto\n\n@cosa-nueva z\n@@\n@@\n"
	d := Parse(src)
	if len(d.Bloques) != 3 {
		t.Fatalf("bloques=%d", len(d.Bloques))
	}
	b := d.Bloques[0]
	if b.Tipo != "tarea" || b.ID != "t-1" || b.Get("estado") != "hecho" || b.Get("notas") != "uno\n@@ dos" {
		t.Fatalf("bloque mal: %+v", b)
	}
	if strings.Join(b.Cuerpo, "|") != "Cuerpo @(t-0 ver)|@@" || len(b.Comentarios) != 1 {
		t.Fatalf("cuerpo mal: %q", b.Cuerpo)
	}
	if d.Bloques[1].Tipo != "md" || d.Bloques[2].Tipo != "cosa-nueva" {
		t.Fatalf("tipos: %s %s", d.Bloques[1].Tipo, d.Bloques[2].Tipo)
	}
	if d.DocID() != "doc-x" || d.Perfil() != "lnd-1.1" || d.Titulo() != "T" {
		t.Fatal("cabecera")
	}
	if !strings.HasPrefix(d.Texto(&b), "@tarea t-1") || !strings.HasSuffix(d.Texto(&b), "@@") {
		t.Fatalf("texto: %q", d.Texto(&b))
	}
	if len(d.Diags) != 1 || d.Diags[0].Codigo != "LND-SYN-001" {
		t.Fatalf("diags %+v", d.Diags)
	}
}

func TestTipoDesconocidoNuncaFalla(t *testing.T) {
	d := Parse("@xyz-raro a1\nfoo: bar\n@@\n@经验 e1\n@@\n")
	if len(d.Bloques) != 2 || d.Bloques[0].Tipo != "xyz-raro" || d.Bloques[1].ID != "e1" {
		t.Fatalf("%+v", d.Bloques)
	}
}

// árbol crudo con la misma forma que tools/paridad.py
func arbolCrudo(d *Doc) map[string]any {
	items := []any{}
	for _, b := range d.Bloques {
		props := map[string]any{}
		for _, p := range b.Props {
			if v, ok := props[p.K]; ok {
				if l, ok := v.([]any); ok {
					props[p.K] = append(l, p.V)
				} else {
					props[p.K] = []any{v, p.V}
				}
			} else {
				props[p.K] = p.V
			}
		}
		var id any
		if b.ID != "" {
			id = b.ID
		}
		items = append(items, map[string]any{"tipo": b.Tipo, "id": id, "props": props, "body": nz(b.Cuerpo), "comments": nz(b.Comentarios), "linea": b.Linea})
	}
	return map[string]any{"intro": nz(d.Intro), "comments": nz(d.Comentarios), "items": items}
}

func nz(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// TestParidad compara con lnd_check_v12.py si está disponible (LND_CHECK o ruta por defecto).
func TestParidad(t *testing.T) {
	chk := os.Getenv("LND_CHECK")
	if chk == "" {
		chk = os.Getenv("LND_CHECK")
	}
	if _, err := os.Stat(chk); err != nil {
		t.Skip("sin lnd_check_v12.py")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("sin python3")
	}
	base := filepath.Dir(filepath.Dir(chk))
	var files []string
	filepath.Walk(base, func(p string, i os.FileInfo, err error) error {
		if err == nil && strings.HasSuffix(p, ".lnd") {
			files = append(files, p)
		}
		return nil
	})
	if extra := os.Getenv("LND_PARIDAD_EXTRA"); extra != "" {
		for _, dir := range filepath.SplitList(extra) {
			filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
				if err == nil && i.IsDir() && (i.Name() == "node_modules" || i.Name() == ".git") {
					return filepath.SkipDir
				}
				if err == nil && strings.HasSuffix(p, ".lnd") {
					files = append(files, p)
				}
				return nil
			})
		}
	}
	ok := 0
	for _, f := range files {
		out, err := exec.Command("python3", "../../tools/paridad.py", chk, f).Output()
		if err != nil {
			t.Errorf("%s: python: %v", f, err)
			continue
		}
		var want any
		json.Unmarshal(out, &want)
		src, _ := os.ReadFile(f)
		gb, _ := json.Marshal(arbolCrudo(Parse(string(src))))
		var got any
		json.Unmarshal(gb, &got)
		if !reflect.DeepEqual(want, got) {
			t.Errorf("paridad distinta: %s", f)
			continue
		}
		ok++
	}
	t.Logf("paridad: %d/%d archivos idénticos a lnd_check_v12", ok, len(files))
}
