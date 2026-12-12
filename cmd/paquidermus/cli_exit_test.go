package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The test binary doubles as the CLI: with PQ_TEST_RUN_MAIN=1 it runs main() with the given
// arguments, so exit codes are checked on a real process (both builds, no extra go build).
func TestMain(m *testing.M) {
	if os.Getenv("PQ_TEST_RUN_MAIN") == "1" {
		os.Args = append([]string{"paquidermus"}, strings.Split(os.Getenv("PQ_TEST_ARGS"), "\x1f")...)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// cli runs the CLI in dir and returns exit code and stdout.
func cli(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^$")
	c.Dir = dir
	c.Env = append(os.Environ(), "PQ_TEST_RUN_MAIN=1", "PQ_TEST_ARGS="+strings.Join(args, "\x1f"), envDelegated+"=1")
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), out.String() + errb.String()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, out.String()
}

func TestCLIExitCodes(t *testing.T) {
	ws, keys := t.TempDir(), t.TempDir()
	src := "# P\n// profile: lnd-1.1 · id: p\n\n@task p-1\ntitle: Alpha\n@@\n\n@note p-2\ntitle: Quiet\nhidden: yes\n@@\n"
	os.WriteFile(filepath.Join(ws, "p.lnd"), []byte(src), 0o644)
	if c, o := cli(t, ws, "init"); c != 0 {
		t.Fatalf("init %d %s", c, o)
	}
	key := filepath.Join(keys, "s.key")
	if c, o := cli(t, ws, "integrity", "keygen", "--out", key); c != 0 {
		t.Fatalf("keygen %d %s", c, o)
	}
	if c, o := cli(t, ws, "integrity", "keygen", "--out", filepath.Join(ws, "in.key")); c != 1 {
		t.Fatalf("keygen inside the workspace: %d %s", c, o)
	}
	if c, o := cli(t, ws, "integrity", "build", "--key", key); c != 0 {
		t.Fatalf("build %d %s", c, o)
	}
	c, o := cli(t, ws, "integrity", "verify", "--json")
	var r struct {
		Status    string `json:"status"`
		PublicKey string `json:"public_key"`
	}
	if c != 0 || json.Unmarshal([]byte(o), &r) != nil || r.Status != "ok" {
		t.Fatalf("verify ok: %d %s", c, o)
	}
	if c, o := cli(t, ws, "integrity", "verify", "--pub", r.PublicKey); c != 0 || !strings.Contains(o, "pinned") {
		t.Fatalf("verify pinned: %d %s", c, o)
	}
	for _, args := range [][]string{{"integrity"}, {"integrity", "nope"}, {"integrity", "keygen"}} {
		if c, _ := cli(t, ws, args...); c != 2 {
			t.Fatalf("%v: exit %d, want 2", args, c)
		}
	}
	other := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	if c, o := cli(t, ws, "integrity", "verify", "--pub", other); c != 3 || !strings.Contains(o, "untrusted_key") {
		t.Fatalf("untrusted: %d %s", c, o)
	}
	man := filepath.Join(ws, ".paquidermus", "integrity.json")
	raw, _ := os.ReadFile(man)
	os.WriteFile(man, bytes.Replace(raw, []byte(`"p.lnd"`), []byte(`"q.lnd"`), 1), 0o644)
	if c, o := cli(t, ws, "integrity", "verify"); c != 3 || !strings.Contains(o, "bad_signature") {
		t.Fatalf("bad signature: %d %s", c, o)
	}
	os.WriteFile(man, raw, 0o644)
	os.WriteFile(filepath.Join(ws, "p.lnd"), []byte(strings.Replace(src, "Alpha", "Beta", 1)), 0o644)
	if c, o := cli(t, ws, "integrity", "verify"); c != 4 || !strings.Contains(o, "modified p.lnd#p-1") {
		t.Fatalf("modified: %d %s", c, o)
	}

	// meta: counts only, hidden types only on request, unknown path fails.
	c, o = cli(t, ws, "meta", "--json")
	if c != 0 || !strings.Contains(o, `"hidden_blocks": 1`) || strings.Contains(o, "Beta") || strings.Contains(o, `"note"`) {
		t.Fatalf("meta: %d %s", c, o)
	}
	if c, o := cli(t, ws, "meta", "--include-hidden", "--json", "p.lnd"); c != 0 || !strings.Contains(o, `"note"`) {
		t.Fatalf("meta hidden: %d %s", c, o)
	}
	if c, _ := cli(t, ws, "meta", "nothing.lnd"); c != 1 {
		t.Fatalf("meta unknown path: exit %d", c)
	}
}
