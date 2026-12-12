package indice

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const docInteg = "# Plan\n// profile: lnd-1.1 · id: plan\n\n@task t-a\ntitle: Alpha\nstatus: open\n@@\n\n@task t-b\ntitle: Beta\n@@\n\n@note t-secret\ntitle: Private\nhidden: yes\n@@\n"

func wsInteg(t *testing.T) (*Workspace, ed25519.PrivateKey, string) {
	t.Helper()
	raiz := t.TempDir()
	escribir(t, raiz, "plan.lnd", docInteg)
	escribir(t, raiz, "otro.lnd", "# Otro\n// profile: lnd-1.1 · id: otro\n\n@note o-1\ntitle: One\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	mustScan(w)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return w, priv, base64.StdEncoding.EncodeToString(pub)
}

func verificar(t *testing.T, w *Workspace, pin string, hidden bool) IntegrityReport {
	t.Helper()
	r, err := w.VerifyIntegrity("", pin, hidden)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func cambios(r IntegrityReport) string {
	var s []string
	for _, c := range r.Changes {
		s = append(s, c.Change+" "+c.Path+"#"+c.Block)
	}
	return strings.Join(s, ", ")
}

func TestIntegrityBuildVerify(t *testing.T) {
	w, priv, pub := wsInteg(t)
	m, p, err := w.BuildIntegrity(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join(w.Raiz, IntegrityFile) || len(m.Files) != 2 || m.Format != IntegrityFormat {
		t.Fatalf("build: %s %+v", p, m)
	}
	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), base64.StdEncoding.EncodeToString(priv.Seed())) {
		t.Fatal("private key leaked into the manifest")
	}
	if r := verificar(t, w, "", false); r.Status != IntegrityOK || r.Trust != TrustSelf || r.Files != 2 || r.Blocks != 4 {
		t.Fatalf("self-signed: %+v", r)
	}
	if r := verificar(t, w, pub, false); r.Status != IntegrityOK || r.Trust != TrustPinned {
		t.Fatalf("pinned: %+v", r)
	}
	// Pin from config.
	w.IntegrityPub = pub
	if r := verificar(t, w, "", false); r.Trust != TrustPinned || r.Status != IntegrityOK {
		t.Fatalf("config pin: %+v", r)
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if r := verificar(t, w, base64.StdEncoding.EncodeToString(other), false); r.Status != IntegrityUntrusted {
		t.Fatalf("other pin: %+v", r)
	}
	w.IntegrityPub = ""

	// Content changes: modified block, added block, removed hidden block, added and removed files.
	nuevo := strings.Replace(docInteg, "title: Beta", "title: Beta two", 1)
	nuevo = strings.Replace(nuevo, "@note t-secret\ntitle: Private\nhidden: yes\n@@\n", "@task t-c\ntitle: Gamma\n@@\n", 1)
	escribir(t, w.Raiz, "plan.lnd", nuevo)
	escribir(t, w.Raiz, "nuevo.lnd", "# N\n// profile: lnd-1.1 · id: n\n\n@note n-1\ntitle: N\n@@\n")
	os.Remove(filepath.Join(w.Raiz, "otro.lnd"))
	mustScan(w)
	r := verificar(t, w, pub, false)
	want := "added nuevo.lnd#, removed otro.lnd#, modified plan.lnd#, modified plan.lnd#t-b, added plan.lnd#t-c, removed plan.lnd#(hidden)"
	if r.Status != IntegrityModified || cambios(r) != want {
		t.Fatalf("changes:\n got %s\nwant %s", cambios(r), want)
	}
	if strings.Contains(r.Text(), "t-secret") {
		t.Fatal("hidden id leaked")
	}
	if r := verificar(t, w, pub, true); !strings.Contains(cambios(r), "removed plan.lnd#t-secret") {
		t.Fatalf("include hidden: %s", cambios(r))
	}
}

func TestIntegrityTamper(t *testing.T) {
	w, priv, pub := wsInteg(t)
	_, p, err := w.BuildIntegrity(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	var f ManifestFile
	json.Unmarshal(raw, &f)
	var m Manifest
	json.Unmarshal(f.Manifest, &m)

	// Forge: hash of the current (edited) file written into the old signature.
	escribir(t, w.Raiz, "otro.lnd", "# Otro\n// profile: lnd-1.1 · id: otro\n\n@note o-1\ntitle: Changed\n@@\n")
	mustScan(w)
	e, _ := w.entradaIntegridad("otro.lnd")
	for i := range m.Files {
		if m.Files[i].Path == "otro.lnd" {
			m.Files[i] = e
		}
	}
	f.Manifest, _ = json.Marshal(m)
	b, _ := json.MarshalIndent(f, "", " ")
	os.WriteFile(p, b, 0o644)
	if r := verificar(t, w, "", false); r.Status != IntegrityBadSig {
		t.Fatalf("forged hashes: %+v", r)
	}

	// Re-signed by an attacker key: passes self-signed, fails when pinned.
	_, evil, _ := ed25519.GenerateKey(rand.Reader)
	if _, _, err := w.BuildIntegrity(evil, ""); err != nil {
		t.Fatal(err)
	}
	if r := verificar(t, w, "", false); r.Status != IntegrityOK || r.Trust != TrustSelf {
		t.Fatalf("self-signed re-sign: %+v", r)
	}
	if r := verificar(t, w, pub, false); r.Status != IntegrityUntrusted {
		t.Fatalf("pinned re-sign: %+v", r)
	}

	// Indented or reformatted manifest still verifies (signature over compact JSON).
	if _, _, err := w.BuildIntegrity(priv, ""); err != nil {
		t.Fatal(err)
	}
	if r := verificar(t, w, pub, false); r.Status != IntegrityOK {
		t.Fatalf("rebuilt: %+v", r)
	}
	os.WriteFile(p, []byte("{}"), 0o644)
	if _, err := w.VerifyIntegrity("", pub, false); err == nil {
		t.Fatal("garbage manifest accepted")
	}
}

func TestIntegrityKeys(t *testing.T) {
	w, _, _ := wsInteg(t)
	fuera := filepath.Join(t.TempDir(), "signing.key")
	pub, err := w.GenerateSigningKey(fuera)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(fuera); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	if _, err := w.GenerateSigningKey(fuera); err == nil {
		t.Fatal("keygen overwrote an existing key")
	}
	if _, err := w.GenerateSigningKey(filepath.Join(w.Raiz, "k.key")); err == nil {
		t.Fatal("keygen inside the workspace")
	}
	priv, err := w.LoadSigningKey(fuera)
	if err != nil || base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)) != pub {
		t.Fatal("load file", err)
	}
	seed, _ := os.ReadFile(fuera)
	t.Setenv("PQ_TEST_INTEG_SEED", strings.TrimSpace(string(seed)))
	if p2, err := w.LoadSigningKey("secret://env/PQ_TEST_INTEG_SEED"); err != nil || !p2.Equal(priv) {
		t.Fatal("load env", err)
	}
	dentro := filepath.Join(w.Raiz, "k.key")
	os.WriteFile(dentro, seed, 0o600)
	if _, err := w.LoadSigningKey(dentro); err == nil {
		t.Fatal("key inside the workspace accepted")
	}
	for _, bad := range []string{"", "secret://env/PQ_TEST_INTEG_MISSING"} {
		if _, err := w.LoadSigningKey(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	for _, rel := range []string{"../x.json", "/etc/x.json", "a/../../x.json"} {
		if _, err := w.ManifiestoDentro(rel); err == nil {
			t.Fatalf("escape %q", rel)
		}
	}
	if p, err := w.ManifiestoDentro(""); err != nil || p != filepath.Join(w.Raiz, IntegrityFile) {
		t.Fatal(p, err)
	}
}

func TestFilesMeta(t *testing.T) {
	w, _, _ := wsInteg(t)
	ms, err := w.FilesMeta(nil, false)
	if err != nil || len(ms) != 2 {
		t.Fatal(ms, err)
	}
	var plan FileMeta
	for _, m := range ms {
		if m.Path == "plan.lnd" {
			plan = m
		}
	}
	if plan.Blocks != 2 || plan.HiddenBlocks != 1 || plan.MIME != MIMELND || plan.Size != int64(len(docInteg)) || plan.Mtime == "" || len(plan.Types) != 1 || plan.Types[0].Nombre != "task" {
		t.Fatalf("meta: %+v", plan)
	}
	b, _ := json.Marshal(plan)
	for _, leak := range []string{"Alpha", "t-a", "t-secret", "Private", "note"} {
		if strings.Contains(string(b), leak) {
			t.Fatalf("meta leaks %q: %s", leak, b)
		}
	}
	all, _ := w.FilesMeta([]string{"plan.lnd"}, true)
	if len(all) != 1 || all[0].Blocks != 3 || len(all[0].Types) != 2 {
		t.Fatalf("include hidden: %+v", all)
	}
	if none, _ := w.FilesMeta([]string{"nada"}, false); len(none) != 0 {
		t.Fatal(none)
	}
}

func TestIntegrityConfig(t *testing.T) {
	w, _, pub := wsInteg(t)
	configurarDefensa(t, w, "off", "integrity_public_key: "+pub+"\nintegrity_key: not-a-reference\n")
	if w.IntegrityPub != pub || w.IntegrityKey != "" {
		t.Fatalf("config: pub %q key %q", w.IntegrityPub, w.IntegrityKey)
	}
	w.IntegrityPub = ""
	configurarDefensa(t, w, "off", "integrity_key: secret://env/PQ_TEST_INTEG_SEED\n")
	if w.IntegrityKey != "secret://env/PQ_TEST_INTEG_SEED" {
		t.Fatalf("config key %q", w.IntegrityKey)
	}
}
