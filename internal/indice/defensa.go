package indice

// Memory Defense: an opt-in scan, per workspace (a server namespace is a workspace with its own
// config.lnd), that runs on every file read for indexing, BEFORE parsing. Pure Go, no network, no LLM.
//
//	memory_defense: off | redact | block      (default off: nothing changes)
//	memory_defense_kinds: all | secrets | pii | kind[, kind…]      (default all)
//
// redact: each finding is replaced by «[REDACTED:kind]» in the text that is parsed, so the block text,
// props, FTS, facets, relations, dates, anchors and embeddings are all derived from the redacted
// text (a private key block becomes one marker line and blank lines; line numbers do not move).
// block: a block with any finding is not indexed at all (its lines are blanked before parsing);
// findings outside any block (header, comments) blank that line.
// The .lnd file on disk is never modified. The finding itself is never stored or logged: the ledger
// (table «defensa», shown by «paquidermus defense» and «stats») keeps file, line, block id, action and
// counts per kind. It complements «oculto: si» (visibility) and does not touch it.

import (
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"

	"paquidermus/internal/lnd"
)

// Memory Defense modes.
const (
	DefensaOff    = "off"
	DefensaRedact = "redact"
	DefensaBlock  = "block"
)

// defensaReglas bumps when detectors change: a new value re-reads every file once.
const defensaReglas = "2" // 2: Ecuador cédula/RUC, IBAN, IPv6

// Finding kinds.
const (
	KPrivateKey = "private_key"
	KAWSKey     = "aws_key"
	KGitHub     = "github_token"
	KSlack      = "slack_token"
	KAPIKey     = "api_key"
	KJWT        = "jwt"
	KBearer     = "bearer_token"
	KConnString = "connection_string"
	KPassword   = "password"
	KEmail      = "email"
	KPhone      = "phone"
	KCard       = "card"
	KSSN        = "ssn"
	KIP         = "ip"
	KCedulaEC   = "cedula_ec"
	KRucEC      = "ruc_ec"
	KIBAN       = "iban"
	KIPv6       = "ipv6"
)

// DefensaSecretos and DefensaPII: the kinds by group (config: «secrets», «pii»).
var (
	DefensaSecretos = []string{KPrivateKey, KAWSKey, KGitHub, KSlack, KAPIKey, KJWT, KBearer, KConnString, KPassword}
	DefensaPII      = []string{KEmail, KPhone, KCard, KSSN, KIP, KCedulaEC, KRucEC, KIBAN, KIPv6}
)

// ConfigDefensa: the Memory Defense settings of a workspace.
type ConfigDefensa struct {
	Modo  string          // off (default) | redact | block
	Tipos map[string]bool // nil = every kind
}

func (c ConfigDefensa) activo() bool { return c.Modo == DefensaRedact || c.Modo == DefensaBlock }

func (c ConfigDefensa) tiene(k string) bool { return c.Tipos == nil || c.Tipos[k] }

// huella identifies mode + kinds + rules: when it changes, files are re-read even if unchanged.
func (c ConfigDefensa) huella() string {
	if !c.activo() {
		return DefensaOff
	}
	var ks []string
	for _, k := range append(append([]string{}, DefensaSecretos...), DefensaPII...) {
		if c.tiene(k) {
			ks = append(ks, k)
		}
	}
	return c.Modo + "|" + strings.Join(ks, ",") + "|r" + defensaReglas
}

// ParseTiposDefensa reads «all | secrets | pii | kind,…». Unknown names are returned in bad.
func ParseTiposDefensa(v string) (set map[string]bool, bad []string) {
	set = map[string]bool{}
	todos := append(append([]string{}, DefensaSecretos...), DefensaPII...)
	for _, t := range strings.FieldsFunc(strings.ToLower(v), func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		switch {
		case t == "all":
			return nil, bad
		case t == "secrets":
			for _, k := range DefensaSecretos {
				set[k] = true
			}
		case t == "pii":
			for _, k := range DefensaPII {
				set[k] = true
			}
		default:
			ok := false
			for _, k := range todos {
				if k == t {
					set[k], ok = true, true
				}
			}
			if !ok {
				bad = append(bad, t)
			}
		}
	}
	if len(set) == 0 {
		return nil, bad
	}
	return set, bad
}

type detector struct {
	kind string
	re   *regexp.Regexp
	grp  int // submatch to replace (0 = whole match)
	ok   func(line string, a, b int, val string) bool
}

var reBeginKey = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
var reEndKey = regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)

var detectores = []detector{
	{KAWSKey, regexp.MustCompile(`\b(?:AKIA|ASIA|AGPA|AIDA|AROA)[0-9A-Z]{16}\b`), 0, nil},
	{KGitHub, regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{22,})\b`), 0, nil},
	{KSlack, regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`), 0, nil},
	{KAPIKey, regexp.MustCompile(`\b(?:sk-(?:proj-|live-|ant-)?[A-Za-z0-9_-]{20,}|AIza[0-9A-Za-z_-]{35}|[sr]k_(?:live|test)_[0-9A-Za-z]{16,}|glpat-[0-9A-Za-z_-]{20,}|npm_[A-Za-z0-9]{36}|hf_[A-Za-z0-9]{34,})\b`), 0, nil},
	{KJWT, regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), 0, nil},
	{KBearer, regexp.MustCompile(`(?i)\bbearer\s+([A-Za-z0-9._~+/=-]{20,})`), 1, nil},
	// scheme://user:password@host — only the credentials are replaced
	{KConnString, regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.-]*://([^\s:/@\[\]]+:[^\s@/\[\]]+)@[^\s/]`), 1, nil},
	{KPassword, regexp.MustCompile(`(?i)\b[\w.-]*(?:password|passwd|pwd|passphrase|secret|secret[_-]?key|token|api[_-]?key|apikey|access[_-]?key|private[_-]?key|credential|contraseña)\s*[:=]\s*["']?([^\s"',;]{6,})`), 1, okPassword},
	{KEmail, regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}\b`), 0, nil},
	{KSSN, regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`), 0, okSSN},
	// before card: a 13-digit RUC that also passes Luhn is reported as a RUC (same span, earlier detector)
	{KRucEC, regexp.MustCompile(`\b\d{13}\b`), 0, okRUC},
	{KCedulaEC, regexp.MustCompile(`\b\d{10}\b`), 0, okCedula},
	{KIBAN, regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,4})?\b`), 0, okIBAN},
	{KIPv6, regexp.MustCompile(`[0-9A-Fa-f:]*:[0-9A-Fa-f:]*:[0-9A-Fa-f:.]*`), 0, okIPv6},
	{KCard, regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`), 0, okCard},
	{KPhone, regexp.MustCompile(`\+\d[\d\s().-]{7,18}\d|(?:\(\d{3}\)\s?|\b\d{3}[ .-])\d{3}[ .-]\d{4}\b`), 0, okPhone},
	{KIP, regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`), 0, okIP},
}

func esDig(b byte) bool { return b >= '0' && b <= '9' }

// aislado: the match is not glued to more digits, letters or a «.5» / «-5» continuation.
func aislado(l string, a, b int) bool {
	if a > 0 {
		p := l[a-1]
		if p == '.' || p == '-' || p == '_' || p == '/' || esDig(p) || (p|0x20 >= 'a' && p|0x20 <= 'z') {
			return false
		}
	}
	if b < len(l) {
		n := l[b]
		if esDig(n) || n == '_' || n == '-' && b+1 < len(l) && esDig(l[b+1]) || n == '.' && b+1 < len(l) && esDig(l[b+1]) {
			return false
		}
	}
	return true
}

func soloDigitos(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if esDig(s[i]) {
			sb.WriteByte(s[i])
		}
	}
	return sb.String()
}

func luhn(d string) bool {
	sum, alt := 0, false
	for i := len(d) - 1; i >= 0; i-- {
		n := int(d[i] - '0')
		if alt {
			if n *= 2; n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return sum%10 == 0
}

func okCard(l string, a, b int, v string) bool {
	d := soloDigitos(v)
	if len(d) < 13 || len(d) > 19 || d[0] < '2' || d[0] > '6' || !aislado(l, a, b) {
		return false
	}
	return luhn(d)
}

func okSSN(l string, a, b int, v string) bool {
	area, grp, ser := v[:3], v[4:6], v[7:]
	return area != "000" && area != "666" && area[0] != '9' && grp != "00" && ser != "0000" && aislado(l, a, b)
}

func okPhone(l string, a, b int, v string) bool {
	n := len(soloDigitos(v))
	return n >= 8 && n <= 15 && aislado(l, a, b)
}

// Ecuador. Cédula (10 digits): province 01–24 or 30, third digit 0–5, tenth digit = module-10
// check of the first nine with coefficients 2,1,2,1,2,1,2,1,2 (products over 9 minus 9).
// RUC (13 digits), as the SRI and Registro Civil describe it: natural person = valid cédula +
// establishment 001–999; private company = third digit 9, tenth digit module 11 over the first nine
// with 4,3,2,7,6,5,4,3,2, suffix 001–999; public entity = third digit 6, ninth digit module 11 over
// the first eight with 3,2,7,6,5,4,3,2, suffix 0001–9999. Module 11: check = 11 − (sum mod 11),
// 0 when the remainder is 0, impossible (no valid number) when it is 1.

func provinciaEC(d string) bool {
	p := int(d[0]-'0')*10 + int(d[1]-'0')
	return p >= 1 && p <= 24 || p == 30
}

// CedulaEC reports whether d (10 digits) is a well-formed Ecuadorian cédula.
func CedulaEC(d string) bool {
	if len(d) != 10 || soloDigitos(d) != d || !provinciaEC(d) || d[2] > '5' {
		return false
	}
	sum := 0
	for i := 0; i < 9; i++ {
		n := int(d[i] - '0')
		if i%2 == 0 {
			if n *= 2; n > 9 {
				n -= 9
			}
		}
		sum += n
	}
	return (10-sum%10)%10 == int(d[9]-'0')
}

func mod11EC(d string, coef []int) int {
	sum := 0
	for i, c := range coef {
		sum += int(d[i]-'0') * c
	}
	switch r := sum % 11; r {
	case 0:
		return 0
	case 1:
		return -1
	default:
		return 11 - r
	}
}

// RucEC reports whether d (13 digits) is a well-formed Ecuadorian RUC (natural, private or public).
func RucEC(d string) bool {
	if len(d) != 13 || soloDigitos(d) != d || !provinciaEC(d) {
		return false
	}
	switch {
	case d[2] <= '5':
		return CedulaEC(d[:10]) && d[10:] != "000"
	case d[2] == '9':
		return mod11EC(d, []int{4, 3, 2, 7, 6, 5, 4, 3, 2}) == int(d[9]-'0') && d[10:] != "000"
	case d[2] == '6':
		return mod11EC(d, []int{3, 2, 7, 6, 5, 4, 3, 2}) == int(d[8]-'0') && d[9:] != "0000"
	}
	return false
}

// reTiempoAntes: a 10-digit Unix time (1.6e9–1.8e9 starts with 16 or 17, valid provinces) can pass
// the cédula check; a number right after a time-like key is not taken as an ID.
var reTiempoAntes = regexp.MustCompile(`(?i)(?:time|epoch|unix|ts|_at|mtime|ctime|date|fecha|hora|seconds|segundos)["']?\s*[:=]\s*["']?$`)

func okCedula(l string, a, b int, v string) bool {
	return CedulaEC(v) && aislado(l, a, b) && !reTiempoAntes.MatchString(l[:a])
}
func okRUC(l string, a, b int, v string) bool {
	return RucEC(v) && aislado(l, a, b) && !reTiempoAntes.MatchString(l[:a])
}

// ibanLargo: IBAN length per country, SWIFT IBAN registry (ISO 13616), release 99 (2024-12).
var ibanLargo = map[string]int{"AD": 24, "AE": 23, "AL": 28, "AT": 20, "AZ": 28, "BA": 20, "BE": 16, "BG": 22, "BH": 22, "BI": 27, "BR": 29, "BY": 28,
	"CH": 21, "CR": 22, "CY": 28, "CZ": 24, "DE": 22, "DJ": 27, "DK": 18, "DO": 28, "EE": 20, "EG": 29, "ES": 24, "FI": 18, "FK": 18, "FO": 18,
	"FR": 27, "GB": 22, "GE": 22, "GI": 23, "GL": 18, "GR": 27, "GT": 28, "HN": 28, "HR": 21, "HU": 28, "IE": 22, "IL": 23, "IQ": 23, "IS": 26,
	"IT": 27, "JO": 30, "KW": 30, "KZ": 20, "LB": 28, "LC": 32, "LI": 21, "LT": 20, "LU": 20, "LV": 21, "LY": 25, "MC": 27, "MD": 24, "ME": 22,
	"MK": 19, "MN": 20, "MR": 27, "MT": 31, "MU": 30, "NI": 28, "NL": 18, "NO": 15, "OM": 23, "PK": 24, "PL": 28, "PS": 29, "PT": 25, "QA": 29,
	"RO": 24, "RS": 22, "RU": 33, "SA": 24, "SC": 31, "SD": 18, "SE": 24, "SI": 19, "SK": 24, "SM": 27, "SO": 23, "ST": 25, "SV": 28, "TL": 23,
	"TN": 24, "TR": 26, "UA": 29, "VA": 22, "VG": 24, "XK": 20, "YE": 30}

// IBANValido: registry length for its country and ISO 7064 mod-97 == 1 (spaces ignored).
func IBANValido(s string) bool {
	s = strings.ReplaceAll(s, " ", "")
	if n, ok := ibanLargo[s[:min(2, len(s))]]; !ok || len(s) != n {
		return false
	}
	r := 0
	for _, c := range s[4:] + s[:4] {
		switch {
		case c >= '0' && c <= '9':
			r = (r*10 + int(c-'0')) % 97
		case c >= 'A' && c <= 'Z':
			r = (r*100 + int(c-'A'+10)) % 97
		default:
			return false
		}
	}
	return r == 1
}

func okIBAN(l string, a, b int, v string) bool { return IBANValido(v) && aislado(l, a, b) }

func okIPv6(l string, a, b int, v string) bool {
	v = strings.TrimRight(v, ".:")
	if a > 0 {
		if p := l[a-1]; p == '_' || p == '.' || esDig(p) || (p|0x20 >= 'a' && p|0x20 <= 'z') {
			return false // «std::», «obj.a:b:c»
		}
	}
	if e := a + len(v); e < len(l) {
		if n := l[e]; n == '_' || (n|0x20 >= 'g' && n|0x20 <= 'z') {
			return false
		}
	}
	grupos := 0
	for _, g := range strings.Split(v, ":") {
		if g != "" {
			grupos++
		}
	}
	if grupos < 2 || grupos < 3 && !strings.Contains(v, "::") {
		return false
	}
	ip, err := netip.ParseAddr(v)
	if err != nil || !ip.Is6() || ip.IsLoopback() || ip.IsUnspecified() || ip.Is4In6() && (ip.Unmap().IsLoopback() || ip.Unmap().IsUnspecified()) {
		return false
	}
	return true
}

func okIP(l string, a, b int, v string) bool {
	ps := strings.Split(v, ".")
	for _, p := range ps {
		if len(p) > 1 && p[0] == '0' || len(p) > 3 {
			return false
		}
		n := 0
		fmt.Sscan(p, &n)
		if n > 255 {
			return false
		}
	}
	if ps[0] == "127" || v == "0.0.0.0" || !aislado(l, a, b) {
		return false
	}
	return true
}

var valoresNoSecreto = map[string]bool{"true": true, "false": true, "yes": true, "none": true, "null": true, "disabled": true, "enabled": true, "required": true, "optional": true, "string": true}

func okPassword(l string, a, b int, v string) bool {
	lv := strings.ToLower(v)
	switch {
	case strings.HasPrefix(v, "[REDACTED"), strings.HasPrefix(v, "//"), strings.HasPrefix(lv, "secret://"), strings.HasPrefix(lv, "sha256:"),
		strings.HasPrefix(v, "${"), strings.HasPrefix(v, "$("), strings.HasPrefix(v, "{{"), strings.HasPrefix(v, "<"), strings.HasPrefix(v, "%"),
		valoresNoSecreto[lv]:
		return false
	}
	// a bare number is a limit or a count, unless the key says password
	if soloDigitos(v) == v && !strings.Contains(strings.ToLower(l[:a]), "pass") && !strings.Contains(strings.ToLower(l[:a]), "pwd") {
		return false
	}
	return true
}

type span struct {
	a, b int
	kind string
}

// escanearLinea: findings in one line, not overlapping (earlier start wins, then the longer).
func (c ConfigDefensa) escanearLinea(l string) []span {
	if len(l) < 6 {
		return nil
	}
	var ss []span
	for _, d := range detectores {
		if !c.tiene(d.kind) {
			continue
		}
		for _, m := range d.re.FindAllStringSubmatchIndex(l, -1) {
			a, b := m[0], m[1]
			if d.grp > 0 {
				a, b = m[2*d.grp], m[2*d.grp+1]
			}
			if a < 0 || (d.ok != nil && !d.ok(l, a, b, l[a:b])) {
				continue
			}
			ss = append(ss, span{a, b, d.kind})
		}
	}
	sort.SliceStable(ss, func(i, j int) bool {
		if ss[i].a != ss[j].a {
			return ss[i].a < ss[j].a
		}
		return ss[i].b > ss[j].b
	})
	var out []span
	fin := 0
	for _, s := range ss {
		if s.a >= fin {
			out = append(out, s)
			fin = s.b
		}
	}
	return out
}

// ItemDefensa: one block (or header line) with findings. It never holds the finding itself.
type ItemDefensa struct {
	File   string         `json:"file"`
	Line   int            `json:"line"`
	ID     string         `json:"id,omitempty"`
	Action string         `json:"action"` // redacted | blocked
	Kinds  map[string]int `json:"kinds"`
}

// Actions recorded in the ledger.
const (
	AccionRedactado = "redacted"
	AccionBloqueado = "blocked"
)

func (it ItemDefensa) tipos() string {
	ks := make([]string, 0, len(it.Kinds))
	for k := range it.Kinds {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for i, k := range ks {
		ks[i] = fmt.Sprintf("%s:%d", k, it.Kinds[k])
	}
	return strings.Join(ks, ",")
}

func parseTipos(s string) map[string]int {
	m := map[string]int{}
	for _, p := range strings.Split(s, ",") {
		if k, n, ok := strings.Cut(p, ":"); ok {
			v := 0
			fmt.Sscan(n, &v)
			m[k] = v
		}
	}
	return m
}

// defender applies the configured mode to the source of file ruta. It returns the text to index
// (src itself when mode is off or nothing was found) and the ledger items.
// RedactarTexto: one-off text (a log message) with Memory Defense's redaction markers when it
// is on (redact or block mode alike: a log line is never blocked, only cleaned). Off: unchanged.
func (w *Workspace) RedactarTexto(s string) string {
	c := w.Defensa
	if !c.activo() {
		return s
	}
	if c.tiene(KPrivateKey) && reBeginKey.MatchString(s) {
		return "[REDACTED:" + KPrivateKey + "]"
	}
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		sp := c.escanearLinea(l)
		for j := len(sp) - 1; j >= 0; j-- {
			l = l[:sp[j].a] + "[REDACTED:" + sp[j].kind + "]" + l[sp[j].b:]
		}
		ls[i] = l
	}
	return strings.Join(ls, "\n")
}

func (w *Workspace) defender(ruta, src string) (string, []ItemDefensa) {
	c := w.Defensa
	if !c.activo() {
		return src, nil
	}
	d := lnd.Parse(src) // normalized lines: what the indexer will see
	lines := append([]string(nil), d.Lineas...)
	hall := make([][]span, len(lines))
	clave := make([]int, len(lines)) // 1 = first line of a private key, 2 = rest of it
	any := false
	if c.tiene(KPrivateKey) {
		for i := 0; i < len(lines); i++ {
			if !reBeginKey.MatchString(lines[i]) {
				continue
			}
			j := i
			if !reEndKey.MatchString(lines[i][reBeginKey.FindStringIndex(lines[i])[1]:]) {
				// up to the END line (inclusive), a blank line or the block close (exclusive), 200 lines at most
				for j = i + 1; j < len(lines) && j <= i+200; j++ {
					if reEndKey.MatchString(lines[j]) {
						break
					}
					if s := strings.TrimSpace(lines[j]); s == "" || s == "@@" {
						j--
						break
					}
				}
			}
			if j >= len(lines) {
				j = len(lines) - 1
			}
			clave[i] = 1
			for k := i + 1; k <= j; k++ {
				clave[k] = 2
			}
			any = true
			i = j
		}
	}
	for i, l := range lines {
		if clave[i] != 0 {
			continue
		}
		if hall[i] = c.escanearLinea(l); len(hall[i]) > 0 {
			any = true
		}
	}
	if !any {
		return src, nil
	}
	// finding lines → blocks of the original parse
	bloqueDe := func(ln int) int {
		for i := range d.Bloques {
			if ln >= d.Bloques[i].Linea && ln <= d.Bloques[i].LineaFin {
				return i
			}
		}
		return -1
	}
	items := map[int]*ItemDefensa{} // block index (or -1-line for header lines)
	nota := func(i int, kind string) {
		b := bloqueDe(i + 1)
		k := b
		it := items[k]
		if b < 0 {
			k = -1 - i
			it = items[k]
		}
		if it == nil {
			it = &ItemDefensa{File: ruta, Line: i + 1, Kinds: map[string]int{}}
			if b >= 0 {
				it.Line, it.ID = d.Bloques[b].Linea, d.Bloques[b].ID
			}
			items[k] = it
		}
		it.Kinds[kind]++
	}
	for i := range lines {
		if clave[i] == 1 {
			nota(i, KPrivateKey)
		}
		for _, s := range hall[i] {
			nota(i, s.kind)
		}
	}
	bloquear := c.Modo == DefensaBlock
	if bloquear {
		for i := range lines {
			if clave[i] == 0 && len(hall[i]) == 0 {
				continue
			}
			if b := bloqueDe(i + 1); b >= 0 {
				for k := d.Bloques[b].Linea; k <= d.Bloques[b].LineaFin && k <= len(lines); k++ {
					lines[k-1] = ""
				}
			} else {
				lines[i] = ""
			}
		}
	} else {
		for i, l := range lines {
			switch clave[i] {
			case 1:
				lines[i] = "[REDACTED:" + KPrivateKey + "]"
				continue
			case 2:
				lines[i] = ""
				continue
			}
			for k := len(hall[i]) - 1; k >= 0; k-- {
				s := hall[i][k]
				l = l[:s.a] + "[REDACTED:" + s.kind + "]" + l[s.b:]
			}
			lines[i] = l
		}
	}
	accion := AccionRedactado
	if bloquear {
		accion = AccionBloqueado
	}
	var out []ItemDefensa
	for _, it := range items {
		it.Action = accion
		out = append(out, *it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return strings.Join(lines, "\n"), out
}

// EstadoDefensa: mode and ledger totals (no finding values). Items only from DefensaEstado(true).
type EstadoDefensa struct {
	Mode     string         `json:"mode"`
	Kinds    []string       `json:"kinds"`
	Redacted int            `json:"redacted_blocks"`
	Blocked  int            `json:"blocked_blocks"`
	ByKind   map[string]int `json:"findings_by_kind"`
	Items    []ItemDefensa  `json:"items,omitempty"`
}

// DefensaItems: the ledger, ordered by file and line.
func (w *Workspace) DefensaItems() []ItemDefensa {
	rows, err := w.DB.Query("SELECT ruta, linea, coalesce(id,''), accion, coalesce(tipos,'') FROM defensa ORDER BY ruta, linea")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []ItemDefensa
	for rows.Next() {
		var it ItemDefensa
		var tp string
		rows.Scan(&it.File, &it.Line, &it.ID, &it.Action, &tp)
		it.Kinds = parseTipos(tp)
		out = append(out, it)
	}
	return out
}

// DefensaEstado reports the configured mode and what the ledger holds.
func (w *Workspace) DefensaEstado(conItems bool) EstadoDefensa {
	e := EstadoDefensa{Mode: w.Defensa.Modo, ByKind: map[string]int{}, Kinds: []string{}}
	if e.Mode == "" {
		e.Mode = DefensaOff
	}
	for _, k := range append(append([]string{}, DefensaSecretos...), DefensaPII...) {
		if w.Defensa.tiene(k) {
			e.Kinds = append(e.Kinds, k)
		}
	}
	items := w.DefensaItems()
	for _, it := range items {
		if it.Action == AccionBloqueado {
			e.Blocked++
		} else {
			e.Redacted++
		}
		for k, n := range it.Kinds {
			e.ByKind[k] += n
		}
	}
	if conItems {
		e.Items = items
	}
	return e
}

// compactar rewrites the index files so that text indexed before the defense was turned on is
// physically gone: FTS5 optimize (merges away old segments), VACUUM (rewrites every page) and a
// truncating WAL checkpoint.
func (w *Workspace) compactar() error {
	for _, q := range []string{
		"INSERT INTO bloque_fts(bloque_fts) VALUES('optimize')",
		"VACUUM",
		"PRAGMA wal_checkpoint(TRUNCATE)",
	} {
		if _, err := w.DB.Exec(q); err != nil {
			return err
		}
	}
	return nil
}
