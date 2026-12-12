package indice

// Per-block authorship from git (opt-in: «scan --git-blame» or «git_blame: yes» in config.lnd).
// After a scan, `git blame --porcelain` runs on the files that were reindexed (or on every
// file when HEAD moved since the last blame) and each block keeps the commit, author name and
// date of its most recent line. Lines not committed yet make the block «uncommitted».
// Privacy: author e-mails can identify people, so they are stored only with
// «git_blame_email: yes». Outside git (or without the git binary) nothing is stored and the
// scan carries one «git-blame» warning; it never fails because of it.

import (
	"bufio"
	"bytes"
	"database/sql"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// BlockAuthor: last change of a block according to git.
type BlockAuthor struct {
	Commit      string `json:"commit,omitempty"` // 12 hex
	Name        string `json:"name,omitempty"`
	Email       string `json:"email,omitempty"` // only with git_blame_email: yes
	Date        string `json:"date,omitempty"`  // RFC3339, author time
	Uncommitted bool   `json:"uncommitted,omitempty"`
}

const ddlAutor = `CREATE TABLE IF NOT EXISTS autor(n INTEGER PRIMARY KEY, commit_ TEXT, nombre TEXT, email TEXT, ts INT, sin_commit INT)`

type commitBlame struct {
	nombre, email string
	ts            int64
}

// blamePorcelain parses `git blame --porcelain` into final line (1-based) → sha, and sha → info.
func blamePorcelain(out []byte) (map[int]string, map[string]commitBlame) {
	lineas, commits := map[int]string{}, map[string]commitBlame{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	var cur string
	for sc.Scan() {
		l := sc.Text()
		if strings.HasPrefix(l, "\t") {
			continue
		}
		f := strings.Fields(l)
		if len(f) >= 3 && len(f[0]) == 40 {
			if n, err := strconv.Atoi(f[2]); err == nil {
				cur = f[0]
				lineas[n] = cur
				if _, ok := commits[cur]; !ok {
					commits[cur] = commitBlame{}
				}
				continue
			}
		}
		c := commits[cur]
		switch {
		case strings.HasPrefix(l, "author "):
			c.nombre = strings.TrimPrefix(l, "author ")
		case strings.HasPrefix(l, "author-mail "):
			c.email = strings.Trim(strings.TrimPrefix(l, "author-mail "), "<>")
		case strings.HasPrefix(l, "author-time "):
			c.ts, _ = strconv.ParseInt(strings.TrimPrefix(l, "author-time "), 10, 64)
		default:
			continue
		}
		commits[cur] = c
	}
	return lineas, commits
}

func esSinCommit(sha string) bool { return strings.Trim(sha, "0") == "" }

func (w *Workspace) git(args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", w.Raiz}, args...)...)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%v: %s", err, strings.TrimSpace(errb.String()))
	}
	return out, nil
}

// blame updates authorship for the files in rutas (all files if HEAD moved). It returns a
// warning instead of an error: authorship is optional.
func (w *Workspace) blame(rutas []string) []Warning {
	w.DB.Exec(ddlAutor)
	head, err := w.git("rev-parse", "HEAD")
	if err != nil {
		return []Warning{{Code: "git-blame", Message: "no git repository or no commit yet: block authors not stored"}}
	}
	h := strings.TrimSpace(string(head))
	if w.meta("blame_head") != h {
		rutas = nil
		rows, err := w.DB.Query("SELECT ruta FROM archivo ORDER BY ruta")
		if err == nil {
			for rows.Next() {
				var r string
				rows.Scan(&r)
				rutas = append(rutas, r)
			}
			rows.Close()
		}
	}
	var ws []Warning
	tx, err := w.DB.Begin()
	if err != nil {
		return []Warning{{Code: "git-blame", Message: err.Error()}}
	}
	defer tx.Rollback()
	for _, ruta := range rutas {
		tx.Exec("DELETE FROM autor WHERE n IN (SELECT n FROM bloque WHERE ruta=?)", ruta)
		out, err := w.git("blame", "--porcelain", "--", ruta)
		lineas, commits := map[int]string{}, map[string]commitBlame{}
		if err == nil {
			lineas, commits = blamePorcelain(out)
		}
		if err := w.autoresArchivo(tx, ruta, lineas, commits, err != nil); err != nil {
			ws = append(ws, Warning{File: ruta, Code: "git-blame", Message: err.Error()})
		}
	}
	if err := tx.Commit(); err != nil {
		return append(ws, Warning{Code: "git-blame", Message: err.Error()})
	}
	w.setMeta("blame_head", h)
	return ws
}

// autoresArchivo stores, per block, its most recent line's commit. sinGit: the file is not
// tracked (every block is uncommitted).
func (w *Workspace) autoresArchivo(tx *sql.Tx, ruta string, lineas map[int]string, commits map[string]commitBlame, sinGit bool) error {
	rows, err := tx.Query("SELECT n, linea, linea_fin FROM bloque WHERE ruta=? AND tipo <> 'md'", ruta)
	if err != nil {
		return err
	}
	type bl struct {
		n    int64
		a, z int
	}
	var bs []bl
	for rows.Next() {
		var b bl
		rows.Scan(&b.n, &b.a, &b.z)
		bs = append(bs, b)
	}
	rows.Close()
	for _, b := range bs {
		var mejor string
		var ts int64
		sinCommit := sinGit
		for i := b.a; i <= b.z && !sinGit; i++ {
			sha, ok := lineas[i]
			if !ok {
				continue
			}
			if esSinCommit(sha) {
				sinCommit = true
				continue
			}
			if c := commits[sha]; mejor == "" || c.ts > ts {
				mejor, ts = sha, c.ts
			}
		}
		c := commits[mejor]
		email := ""
		if w.GitBlameEmail {
			email = c.email
		}
		corto := mejor
		if len(corto) > 12 {
			corto = corto[:12]
		}
		if _, err := tx.Exec("INSERT OR REPLACE INTO autor(n,commit_,nombre,email,ts,sin_commit) VALUES(?,?,?,?,?,?)", b.n, corto, c.nombre, email, ts, sinCommit); err != nil {
			return err
		}
	}
	return nil
}

// autorDe: authorship of block n (nil if not stored).
func (w *Workspace) autorDe(n int64) *BlockAuthor {
	var a BlockAuthor
	var ts int64
	var sin bool
	if w.DB.QueryRow("SELECT commit_, nombre, email, ts, sin_commit FROM autor WHERE n=?", n).Scan(&a.Commit, &a.Name, &a.Email, &ts, &sin) != nil {
		return nil
	}
	a.Uncommitted = sin
	if ts > 0 {
		a.Date = time.Unix(ts, 0).Format(time.RFC3339)
	}
	return &a
}

// autorDeBloque: authorship of the block ruta#id.
func (w *Workspace) autorDeBloque(ruta, id string) *BlockAuthor {
	var n int64
	if w.DB.QueryRow("SELECT n FROM bloque WHERE ruta=? AND id=? ORDER BY ord LIMIT 1", ruta, id).Scan(&n) != nil {
		return nil
	}
	return w.autorDe(n)
}
