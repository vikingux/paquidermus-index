package indice

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fixtures are assembled at run time from fragments so no literal in this file looks like a real
// credential (and none is one): every value below is invented.
var (
	fxAWS    = "AKIA" + "ZZ" + "TESTONLY" + "FAKE01"        // 20 chars
	fxGitHub = "ghp" + "_" + strings.Repeat("fakefake0", 4) // 36 chars after the prefix
	fxAPIKey = "sk" + "-" + "test" + strings.Repeat("0a1b", 6)
	fxJWT    = "eyJ" + "hbGciOiJub25lIn0" + ".eyJ" + "zdWIiOiJ0ZXN0In0" + ".c2lnZmFrZXNpZw"
	fxPass   = "pw-" + "zebra-lantern-42"
	fxConn   = "svc:" + "p4ss-fake-7"
	fxEmail  = "jane.doe" + "@" + "example.test"
	fxPhone  = "+1 415 555 0132"
	fxCard   = "4111 1111 " + "1111 1111" // Luhn-valid test number
	fxSSN    = "123-45-" + "6789"
	fxIP     = "10.20.30.40"
	fxKeyBeg = "-----BEGIN " + "RSA PRIVATE KEY-----"
	fxKeyEnd = "-----END " + "RSA PRIVATE KEY-----"
	fxKeyBod = strings.Repeat("ZmFrZWtleWJvZHk", 4)
)

func todosLosSecretos() []string {
	return []string{fxAWS, fxGitHub, fxAPIKey, fxJWT, fxPass, fxConn, fxEmail, fxPhone, fxCard, "4111", fxSSN, fxIP, fxKeyBod}
}

func docDefensa() string {
	return `# Ops notes

// profile: lnd-1.1 · scope: demo · id: ops

---

@note n-clean
title: Clean note
date: 2026-03-10
@@

@note n-leaks
title: Leaky note
fecha: 2026-03-11
depends_on: n-clean
owner: ` + fxEmail + `
phone: ` + fxPhone + `
card: ` + fxCard + `
ssn: ` + fxSSN + `
host: ` + fxIP + `
aws: ` + fxAWS + `
gh: ` + fxGitHub + `
apikey_inline: ` + fxAPIKey + `
jwt: ` + fxJWT + `
password: ` + fxPass + `
db: postgres://` + fxConn + `@db.example.test:5432/app

` + fxKeyBeg + `
` + fxKeyBod + `
` + fxKeyBod + `
` + fxKeyEnd + `
Tail line after the key.
@@

@note n-after
title: After the key
@@
`
}

func wsDefensa(t *testing.T, modo, extra string) *Workspace {
	t.Helper()
	raiz := t.TempDir()
	escribir(t, raiz, "ops.lnd", docDefensa())
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Cerrar() })
	if modo != "" {
		configurarDefensa(t, w, modo, extra)
	}
	mustScan(w)
	return w
}

// configurarDefensa writes the keys into config.lnd and reloads them.
func configurarDefensa(t *testing.T, w *Workspace, modo, extra string) {
	t.Helper()
	p := filepath.Join(w.Raiz, Dir, "config.lnd")
	b, _ := os.ReadFile(p)
	var keep []string
	for _, l := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(l, "memory_defense") {
			keep = append(keep, l)
		}
	}
	s := strings.Join(keep, "\n")
	i := strings.Index(s, "extension: .lnd\n")
	s = s[:i] + "extension: .lnd\nmemory_defense: " + modo + "\n" + extra + s[i+len("extension: .lnd\n"):]
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	w.Defensa = ConfigDefensa{}
	w.leerConfig()
}

// volcado: every table of the index as one string.
func volcado(t *testing.T, w *Workspace) string {
	t.Helper()
	var sb strings.Builder
	for _, tb := range []string{"meta", "archivo", "bloque", "faceta", "rel", "diag", "bloque_fts", "evento", "defensa", "autor"} {
		rows, err := w.DB.Query("SELECT * FROM " + tb)
		if err != nil {
			t.Fatal(tb, err)
		}
		cols, _ := rows.Columns()
		vals := make([]sql.NullString, len(cols))
		ptr := make([]any, len(cols))
		for i := range vals {
			ptr[i] = &vals[i]
		}
		for rows.Next() {
			rows.Scan(ptr...)
			for _, v := range vals {
				sb.WriteString(v.String + "\x1f")
			}
			sb.WriteString("\n")
		}
		rows.Close()
	}
	return sb.String()
}

func sinSecretos(t *testing.T, donde, s string) {
	t.Helper()
	for _, x := range todosLosSecretos() {
		if strings.Contains(s, x) {
			t.Fatalf("%s holds a secret fragment %q", donde, x[:min(len(x), 6)]+"…")
		}
	}
}

// enDisco: the secrets must not be in the SQLite files either (main file and WAL).
func enDisco(t *testing.T, w *Workspace) {
	t.Helper()
	for _, suf := range []string{"", "-wal"} {
		b, err := os.ReadFile(filepath.Join(w.Raiz, Dir, "index.db"+suf))
		if err != nil {
			continue
		}
		sinSecretos(t, "index.db"+suf, string(b))
	}
}

func TestDefensaOffNoCambia(t *testing.T) {
	w := wsDefensa(t, "", "")
	if w.Defensa.Modo != "" && w.Defensa.Modo != DefensaOff {
		t.Fatalf("mode: %q", w.Defensa.Modo)
	}
	v := volcado(t, w)
	for _, x := range []string{fxEmail, fxAWS, fxPass, fxKeyBod} {
		if !strings.Contains(v, x) {
			t.Fatalf("off mode must index text as is, missing %q", x[:6])
		}
	}
	if s := w.Stats(); s.Defensa != nil {
		t.Fatalf("stats must not mention the defense when it is off: %+v", s.Defensa)
	}
	if n := len(w.DefensaItems()); n != 0 {
		t.Fatalf("ledger: %d", n)
	}
	if strings.Contains(Resumen{}.String(), "memory defense") {
		t.Fatal("summary line changed")
	}
}

func TestDefensaRedact(t *testing.T) {
	w := wsDefensa(t, "redact", "")
	v := volcado(t, w)
	sinSecretos(t, "index", v)
	for _, k := range []string{KEmail, KPhone, KCard, KSSN, KIP, KAWSKey, KGitHub, KAPIKey, KJWT, KPassword, KConnString, KPrivateKey} {
		if !strings.Contains(v, "[REDACTED:"+k+"]") {
			t.Fatalf("missing marker for %s", k)
		}
	}
	// the clean block is untouched, the redacted block keeps id, type, line numbers and neighbours
	rs, _ := w.Get("n-leaks")
	if len(rs) != 1 || rs[0].Linea != 12 || !strings.Contains(rs[0].Texto, "Tail line after the key.") || !strings.Contains(rs[0].Texto, "owner: [REDACTED:email]") {
		t.Fatalf("get: %+v", rs)
	}
	if a, _ := w.Get("n-after"); len(a) != 1 || a[0].Linea != 35 {
		t.Fatalf("lines moved: %+v", a)
	}
	// search finds neither the secret nor its pieces; the marker is searchable
	for _, q := range []string{"hunter", "zebra", "lantern", "jane.doe", "ZmFrZWtleWJvZHk", "4111"} {
		if r, _, _ := w.Consulta(Filtro{Texto: q}); len(r) != 0 {
			t.Fatalf("search %q found %d blocks", q, len(r))
		}
	}
	if r, _, _ := w.Consulta(Filtro{Texto: "REDACTED"}); len(r) == 0 {
		t.Fatal("marker not searchable")
	}
	// relations and dates still work from the redacted text
	es, _ := w.Rels("n-leaks")
	vecino := false
	for _, e := range es {
		vecino = vecino || (e.Sentido == DirOut && e.Otro == "n-clean" && e.Existe)
	}
	if !vecino {
		t.Fatalf("relation lost: %+v", es)
	}
	if r := recallOK(t, w, nil, RecallOpts{Query: "Leaky 2026-03"}); rankOf(r, "n-leaks", LaneTemporal) == 0 {
		t.Fatalf("temporal lane: %+v", r.Blocks)
	} else {
		b, _ := jsonString(r)
		sinSecretos(t, "recall output", b)
	}
	// ledger: one item, kinds and counts, no values
	items := w.DefensaItems()
	if len(items) != 1 || items[0].Action != AccionRedactado || items[0].ID != "n-leaks" || items[0].Line != 12 || items[0].Kinds[KPassword] != 1 || items[0].Kinds[KPrivateKey] != 1 {
		t.Fatalf("ledger: %+v", items)
	}
	st := w.Stats()
	if st.Defensa == nil || st.Defensa.Mode != DefensaRedact || st.Defensa.Redacted != 1 || st.Defensa.Blocked != 0 {
		t.Fatalf("stats: %+v", st.Defensa)
	}
	enDisco(t, w)
	// the file on disk is never touched
	b, _ := os.ReadFile(filepath.Join(w.Raiz, "ops.lnd"))
	if string(b) != docDefensa() {
		t.Fatal("source file was modified")
	}
	// incremental == from scratch, and a second scan is a no-op
	vr, err := w.Verificar()
	if err != nil || !vr.Iguales {
		t.Fatalf("verify: %+v %v", vr, err)
	}
	if r, _ := w.Scan(".", false); r.Cambiados+r.Nuevos != 0 || len(w.DefensaItems()) != 1 {
		t.Fatalf("second scan: %+v", r)
	}
}

func TestDefensaBlock(t *testing.T) {
	w := wsDefensa(t, "block", "")
	v := volcado(t, w)
	sinSecretos(t, "index", v)
	if strings.Contains(v, "[REDACTED:") || strings.Contains(v, "Leaky note") || strings.Contains(v, "Tail line") {
		t.Fatal("a blocked block left traces in the index")
	}
	if rs, _ := w.Get("n-leaks"); len(rs) != 0 {
		t.Fatalf("blocked block is indexed: %+v", rs)
	}
	for _, id := range []string{"n-clean", "n-after"} {
		if rs, _ := w.Get(id); len(rs) != 1 {
			t.Fatalf("%s missing", id)
		}
	}
	if a, _ := w.Get("n-after"); a[0].Linea != 35 {
		t.Fatalf("lines moved: %d", a[0].Linea)
	}
	enDisco(t, w)
	items := w.DefensaItems()
	if len(items) != 1 || items[0].Action != AccionBloqueado || items[0].ID != "n-leaks" {
		t.Fatalf("ledger: %+v", items)
	}
	// the scan warns with kinds only
	escribir(t, w.Raiz, "more.lnd", "# M\n// profile: lnd-1.1 · id: more\n\n@note n-more\ntitle: x\nmail: "+fxEmail+"\n@@\n")
	r, _ := w.Scan(".", false)
	if r.Bloqueados != 1 || len(r.Avisos) != 1 || r.Avisos[0].Code != "memory-defense-blocked" || strings.Contains(r.Avisos[0].Message, "example.test") || r.Avisos[0].ID != "n-more" {
		t.Fatalf("scan: %+v", r)
	}
	if !strings.Contains(r.String(), "1 blocked") {
		t.Fatalf("summary: %s", r)
	}
	if st := w.Stats(); st.Defensa == nil || st.Defensa.Blocked != 2 {
		t.Fatalf("stats: %+v", st.Defensa)
	}
	if vr, err := w.Verificar(); err != nil || !vr.Iguales {
		t.Fatalf("verify: %+v %v", vr, err)
	}
}

func TestDefensaCabeceraYOculto(t *testing.T) {
	raiz := t.TempDir()
	src := "# Plan " + fxEmail + "\n\n// profile: lnd-1.1 · scope: demo · id: plan\n\n---\n\n@note n-hid\ntitle: Hidden\noculto: si\ntoken: " + fxPass + "\n@@\n\n@note n-vis\ntitle: Visible\n@@\n"
	escribir(t, raiz, "plan.lnd", src)
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	configurarDefensa(t, w, "redact", "")
	mustScan(w)
	sinSecretos(t, "index", volcado(t, w))
	// «oculto» is untouched: the block is still hidden, and still redacted when shown
	if rs, _ := w.Get("n-hid"); len(rs) != 0 {
		t.Fatalf("hidden block visible: %+v", rs)
	}
	rs, _ := w.GetOpts("n-hid", ReadOpts{IncludeHidden: true})
	if len(rs) != 1 || !strings.Contains(rs[0].Texto, "token: [REDACTED:password]") {
		t.Fatalf("hidden+redacted: %+v", rs)
	}
	if it := w.DefensaItems(); len(it) != 2 || it[0].ID != "" || it[0].Kinds[KEmail] != 1 {
		t.Fatalf("header item: %+v", it)
	}
	// block mode: the header line is blanked, the hidden block leaves the index
	configurarDefensa(t, w, "block", "")
	mustScan(w)
	sinSecretos(t, "index", volcado(t, w))
	if rs, _ := w.GetOpts("n-hid", ReadOpts{IncludeHidden: true}); len(rs) != 0 {
		t.Fatal("blocked hidden block indexed")
	}
	if rs, _ := w.Get("n-vis"); len(rs) != 1 {
		t.Fatal("visible block lost")
	}
}

func TestDefensaCambioDeModo(t *testing.T) {
	w := wsDefensa(t, "", "")
	if !strings.Contains(volcado(t, w), fxEmail) {
		t.Fatal("setup: off should index the email")
	}
	// the file did not change: turning the defense on still re-reads it
	configurarDefensa(t, w, "redact", "")
	r, _ := w.Scan(".", false)
	if r.Redactados != 1 {
		t.Fatalf("mode change did not rescan: %+v", r)
	}
	sinSecretos(t, "index", volcado(t, w))
	enDisco(t, w) // the raw text indexed while it was off is gone from index.db and its WAL
	if r, _ := w.Scan(".", false); r.Cambiados != 0 {
		t.Fatalf("stable mode rescanned: %+v", r)
	}
	// kinds narrow the rules and also force a rescan: only PII, so the password comes back
	configurarDefensa(t, w, "redact", "memory_defense_kinds: pii\n")
	mustScan(w)
	v := volcado(t, w)
	if !strings.Contains(v, fxPass) || strings.Contains(v, fxEmail) || strings.Contains(v, "[REDACTED:password]") {
		t.Fatal("kinds=pii: password should be indexed, email redacted")
	}
	// off again: raw text back, ledger empty
	configurarDefensa(t, w, "off", "")
	mustScan(w)
	if !strings.Contains(volcado(t, w), fxEmail) || len(w.DefensaItems()) != 0 {
		t.Fatal("off did not restore the index")
	}
}

func TestDefensaConfig(t *testing.T) {
	w := wsDefensa(t, "blok", "memory_defense_kinds: secrets, email, nonsense\n")
	if w.Defensa.Modo != DefensaRedact {
		t.Fatalf("invalid mode must fall back to redact, got %q", w.Defensa.Modo)
	}
	if len(w.AvisosConfig) < 2 {
		t.Fatalf("warnings: %v", w.AvisosConfig)
	}
	for _, k := range []string{KPassword, KEmail, KAWSKey} {
		if !w.Defensa.tiene(k) {
			t.Fatalf("kind %s missing", k)
		}
	}
	if w.Defensa.tiene(KIP) || w.Defensa.tiene(KPhone) {
		t.Fatal("pii kinds outside the list are on")
	}
	v := volcado(t, w)
	if !strings.Contains(v, fxIP) || strings.Contains(v, fxAWS) {
		t.Fatal("kinds list not applied")
	}
	for in, want := range map[string]string{"yes": DefensaRedact, "no": DefensaOff, "block": DefensaBlock, "OFF": DefensaOff} {
		w2 := wsDefensa(t, in, "")
		if w2.Defensa.Modo != want {
			t.Fatalf("%q → %q, want %q", in, w2.Defensa.Modo, want)
		}
	}
}

func TestDefensaDetectores(t *testing.T) {
	c := ConfigDefensa{Modo: DefensaRedact}
	hit := func(l string) string {
		var ks []string
		for _, s := range c.escanearLinea(l) {
			ks = append(ks, s.kind)
		}
		return strings.Join(ks, ",")
	}
	pos := map[string]string{
		"key: " + fxAWS:                       KAWSKey,
		"t " + fxGitHub:                       KGitHub,
		"x " + "xox" + "b-1234567890-abcdefg": KSlack,
		"k=" + fxAPIKey:                       KAPIKey,
		"Authorization: Bearer " + strings.Repeat("abcd1234", 4): KBearer,
		"mail " + fxEmail:                            KEmail,
		"tel " + fxPhone:                             KPhone,
		"tel (415) 555-0132":                         KPhone,
		"tel 415.555.0132":                           KPhone,
		"pan " + fxCard:                              KCard,
		"pan 5500-0000-0000-0004":                    KCard,
		"ssn " + fxSSN:                               KSSN,
		"ip " + fxIP + ".":                           KIP,
		"password = 'hunter2hunter2'":                KPassword,
		"DB_PASSWORD: abc12345":                      KPassword,
		"pin_password: 123456":                       KPassword,
		"client_" + "secret: " + "abcdef" + "123456": KPassword,
		"url https://u:" + "pw9@host.test/x":         KConnString,
	}
	for l, want := range pos {
		if got := hit(l); got != want {
			t.Errorf("%q → %q, want %q", l, got, want)
		}
	}
	neg := []string{
		"embeddings_api_key: secret://env/MY_KEY",
		"mcp_token: sha256:" + strings.Repeat("ab", 32),
		"password: [REDACTED:password]",
		"password: ${DB_PASSWORD}",
		"max_tokens: 2000", "token_budget: 4000", "tokens: 123456", "token: 20000",
		"anchor notes.lnd#t-alpha@4dbb6534836e", "see @(bitacora#t-idea-anclas)",
		"date 2026-03-10 and 2026-03-10 14:30", "version 1.2.3.4.5 and v1.2.3.4", "loopback 127.0.0.1", "any 0.0.0.0",
		"order 12345678901234", "luhn-fails 4111 1111 1111 1112", "id 000-12-3456", "id 666-12-3456", "999.999.999.999",
		"call 555-0132", "ratio 3.14159265358979", "https://example.test/path", "mail@", "a@b", "ver 10.2.3",
		"secret://env/VAR", "sk-short", "password:",
	}
	for _, l := range neg {
		if got := hit(l); got != "" {
			t.Errorf("false positive %q → %q", l, got)
		}
	}
	// overlapping findings: the credentials of a connection string win over the email-looking part
	if got := hit("db postgres://" + fxConn + "@host.example.test/app"); got != KConnString {
		t.Errorf("conn string: %q", got)
	}
	if !luhn("4111111111111111") || luhn("4111111111111112") {
		t.Fatal("luhn")
	}
}

func jsonString(v any) (string, error) { return fmt.Sprintf("%+v", v), nil }
