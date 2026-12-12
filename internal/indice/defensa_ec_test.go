package indice

import (
	"fmt"
	"math/big"
	"strings"
	"testing"
)

// Generators: synthetic numbers that are valid only by algorithm (no real IDs are written here).

func genCedula(nueve string) string {
	sum := 0
	for i := 0; i < 9; i++ {
		n := int(nueve[i] - '0')
		if i%2 == 0 {
			if n *= 2; n > 9 {
				n -= 9
			}
		}
		sum += n
	}
	return nueve + fmt.Sprint((10-sum%10)%10)
}

// genMod11 appends the module-11 check to base (len(coef) digits); "" when the remainder is 1.
func genMod11(base string, coef []int) string {
	if v := mod11EC(base+"0000000000000", coef); v >= 0 {
		return base + fmt.Sprint(v)
	}
	return ""
}

func genRucPrivada(seis string) string {
	for k := 0; k < 10; k++ {
		if r := genMod11("179"+seis[:5]+fmt.Sprint(k), []int{4, 3, 2, 7, 6, 5, 4, 3, 2}); r != "" {
			return r + "001"
		}
	}
	panic("no private RUC")
}

func genRucPublica(cinco string) string {
	for k := 0; k < 10; k++ {
		if r := genMod11("176"+cinco[:4]+fmt.Sprint(k), []int{3, 2, 7, 6, 5, 4, 3, 2}); r != "" {
			return r + "0001"
		}
	}
	panic("no public RUC")
}

// genIBAN: country + computed check digits + bban (ISO 7064 mod 97-10).
func genIBAN(cc, bban string) string {
	var sb strings.Builder
	for _, c := range bban + cc + "00" {
		if c >= 'A' && c <= 'Z' {
			sb.WriteString(fmt.Sprint(int(c-'A') + 10))
		} else {
			sb.WriteRune(c)
		}
	}
	n, _ := new(big.Int).SetString(sb.String(), 10)
	ck := 98 - int(new(big.Int).Mod(n, big.NewInt(97)).Int64())
	return fmt.Sprintf("%s%02d%s", cc, ck, bban)
}

func flip(s string, i int) string {
	b := []byte(s)
	b[i] = '0' + (b[i]-'0'+1)%10
	return string(b)
}

func TestDefensaEcuador(t *testing.T) {
	ced := genCedula("170000001")
	if !CedulaEC(ced) || CedulaEC(flip(ced, 9)) || CedulaEC("25"+ced[2:]) || CedulaEC(ced[:2]+"6"+ced[3:]) {
		t.Fatalf("cédula rules: %s", ced)
	}
	if !CedulaEC(genCedula("300000004")) || CedulaEC(genCedula("000000004")) || CedulaEC(genCedula("260000004")) {
		t.Fatal("province rules (01–24, 30)")
	}
	nat := ced + "001"
	priv := genRucPrivada("000123")
	pub := genRucPublica("00045")
	for _, r := range []string{nat, priv, pub} {
		if !RucEC(r) {
			t.Fatalf("valid RUC rejected: %s", r)
		}
	}
	for _, r := range []string{ced + "000", priv[:10] + "000", pub[:9] + "0000", flip(priv, 9), flip(pub, 8), "177" + priv[3:], flip(nat, 9)} {
		if RucEC(r) {
			t.Fatalf("invalid RUC accepted: %s", r)
		}
	}
	c := ConfigDefensa{Modo: DefensaRedact}
	kinds := func(l string) string {
		var ks []string
		for _, s := range c.escanearLinea(l) {
			ks = append(ks, s.kind)
		}
		return strings.Join(ks, ",")
	}
	pos := map[string]string{
		"cédula: " + ced:                                KCedulaEC,
		"ruc " + nat + ".":                              KRucEC,
		"ruc_empresa=" + priv:                           KRucEC,
		"ruc público " + pub:                            KRucEC,
		"iban " + genIBAN("DE", "370400440532013000"):   KIBAN,
		"iban " + genIBAN("ES", "21000418450200051332"): KIBAN,
		"iban " + func() string {
			s := genIBAN("GB", "WEST12345698765432")
			return s[:4] + " " + s[4:8] + " " + s[8:12] + " " + s[12:16] + " " + s[16:20] + " " + s[20:]
		}(): KIBAN,
		"ip6 2001:db8::8a2e:370:7334": KIPv6,
		"ip6 fe80::1 link":            KIPv6,
		"[2001:db8:0:0:1:0:0:1]:443":  KIPv6,
	}
	for l, want := range pos {
		if got := kinds(l); got != want {
			t.Errorf("%q → %q, want %q", l, got, want)
		}
	}
	neg := []string{
		"wrong check " + flip(ced, 9), "ts: " + ced, "mtime=" + ced, "\"created_at\": " + ced, "phone 0991234567",
		"glued " + ced + "5", "x" + ced, "order " + flip(priv, 9), "ms 1704067200000",
		"iban " + flip(genIBAN("DE", "370400440532013000"), 5), "iban XX00123412341234", "DE89 3704",
		"loop ::1", "any ::", "mapped ::ffff:127.0.0.1", "std::vector<int>", "contenido::", "at 12:30:45", "face::", "a::b::c",
		"time 2026-03-10T14:30:00Z", "hash sha256:ab12cd34", "anchor notes.lnd#t-a@4dbb6534836e",
	}
	for _, l := range neg {
		if got := kinds(l); got != "" {
			t.Errorf("false positive %q → %q", l, got)
		}
	}
	// the new kinds are in «pii» and can be chosen one by one
	set, bad := ParseTiposDefensa("cedula_ec, ruc_ec")
	if len(bad) != 0 || !set[KCedulaEC] || !set[KRucEC] || set[KIBAN] {
		t.Fatalf("kinds: %v %v", set, bad)
	}
	set, _ = ParseTiposDefensa("pii")
	for _, k := range []string{KCedulaEC, KRucEC, KIBAN, KIPv6} {
		if !set[k] {
			t.Fatalf("%s not in pii", k)
		}
	}
}

// Redact end to end: the index holds markers, never the numbers.
func TestDefensaEcuadorIndice(t *testing.T) {
	ced := genCedula("090000002")
	iban := genIBAN("ES", "21000418450200051332")
	raiz := t.TempDir()
	escribir(t, raiz, "c.lnd", "# C\n// profile: lnd-1.1 · id: c\n\n@note n-c\ntitle: Client\nci: "+ced+"\nruc: "+ced+"001\niban: "+iban+"\nhost6: 2001:db8::42\n@@\n")
	w, err := Init(raiz)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cerrar()
	w.Defensa = ConfigDefensa{Modo: DefensaRedact}
	mustScan(w)
	v := volcado(t, w)
	for _, x := range []string{ced, iban, "2001:db8::42"} {
		if strings.Contains(v, x) {
			t.Fatalf("index holds %q", x[:4])
		}
	}
	for _, k := range []string{KCedulaEC, KRucEC, KIBAN, KIPv6} {
		if !strings.Contains(v, "[REDACTED:"+k+"]") {
			t.Fatalf("no marker for %s", k)
		}
	}
}
