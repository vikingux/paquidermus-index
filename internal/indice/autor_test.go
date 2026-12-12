package indice

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitT(t *testing.T, dir string, env []string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func autorT(name string) []string {
	return []string{"GIT_AUTHOR_NAME=" + name, "GIT_AUTHOR_EMAIL=" + strings.ToLower(name) + "@example.invalid",
		"GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + strings.ToLower(name) + "@example.invalid",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null"}
}

func TestGitBlameAutores(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	raiz := t.TempDir()
	gitT(t, raiz, nil, "init", "-q")
	escribir(t, raiz, "a.lnd", "# A\n\n@milestone m-1\ntitle: One\ndate: 2026-11-01\n@@\n\n@milestone m-2\ntitle: Two\ndate: 2026-11-02\n@@\n")
	gitT(t, raiz, append(autorT("Ana"), "GIT_AUTHOR_DATE=2026-11-01T10:00:00Z"), "add", "a.lnd")
	gitT(t, raiz, append(autorT("Ana"), "GIT_AUTHOR_DATE=2026-11-01T10:00:00Z"), "commit", "-q", "-m", "one")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.GitBlame = true
	if r, err := w.Scan(".", false); err != nil || len(r.Avisos) > 0 {
		t.Fatalf("scan: %v %+v", err, r.Avisos)
	}
	autor := func(id string) *BlockAuthor {
		t.Helper()
		rs, _ := w.Get(id)
		if len(rs) != 1 {
			t.Fatalf("%s: %d", id, len(rs))
		}
		return rs[0].Author
	}
	if a := autor("m-2"); a == nil || a.Name != "Ana" || len(a.Commit) != 12 || a.Email != "" || a.Uncommitted || !strings.HasPrefix(a.Date, "2026-11-01") {
		t.Fatalf("m-2: %+v (e-mail must be off by default)", a)
	}
	// Beto edits only m-2 and commits: per block, not per file
	b, _ := os.ReadFile(filepath.Join(raiz, "a.lnd"))
	escribir(t, raiz, "a.lnd", strings.Replace(string(b), "date: 2026-11-02", "date: 2026-11-05", 1))
	gitT(t, raiz, append(autorT("Beto"), "GIT_AUTHOR_DATE=2026-11-02T10:00:00Z"), "commit", "-q", "-am", "two")
	w.Scan(".", false)
	if a1, a2 := autor("m-1"), autor("m-2"); a1 == nil || a2 == nil || a1.Name != "Ana" || a2.Name != "Beto" || a1.Commit == a2.Commit {
		t.Fatalf("per block: %+v %+v", a1, a2)
	}
	// the change event carries the block's current author
	ch, _ := w.ChangesSince("", 50)
	var visto bool
	for _, c := range ch.Changes {
		if c.ID == "m-2" && c.Cambio == ChangeChanged {
			visto = c.Author != nil && c.Author.Name == "Beto"
		}
	}
	if !visto {
		t.Fatalf("changes: %+v", ch.Changes)
	}
	// a local edit not committed yet
	b, _ = os.ReadFile(filepath.Join(raiz, "a.lnd"))
	escribir(t, raiz, "a.lnd", strings.Replace(string(b), "title: One", "title: Uno", 1))
	w.Scan(".", false)
	if a := autor("m-1"); a == nil || !a.Uncommitted {
		t.Fatalf("uncommitted: %+v", a)
	}
	// e-mails only when asked
	w.GitBlameEmail = true
	w.Scan(".", true)
	if a := autor("m-2"); a == nil || a.Email != "beto@example.invalid" {
		t.Fatalf("email: %+v", a)
	}
	// off: a reindexed file loses nothing it did not have, and the scan still works
	w.GitBlame = false
	escribir(t, raiz, "b.lnd", "# B\n\n@note n-1\ntitle: x\n@@\n")
	if _, err := w.Scan(".", false); err != nil {
		t.Fatal(err)
	}
	if a := autor("n-1"); a != nil {
		t.Fatalf("blame off: %+v", a)
	}
}

func TestGitBlameFueraDeGit(t *testing.T) {
	raiz := t.TempDir()
	escribir(t, raiz, "a.lnd", "# A\n\n@note n-1\ntitle: x\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.GitBlame = true
	os.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(raiz))
	defer os.Unsetenv("GIT_CEILING_DIRECTORIES")
	escribir(t, raiz, "a.lnd", "# A\n\n@note n-1\ntitle: y\n@@\n")
	r, err := w.Scan(".", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Avisos) != 1 || r.Avisos[0].Code != "git-blame" {
		t.Fatalf("warnings: %+v", r.Avisos)
	}
	if rs, _ := w.Get("n-1"); len(rs) != 1 || rs[0].Author != nil {
		t.Fatalf("get: %+v", rs)
	}
}
