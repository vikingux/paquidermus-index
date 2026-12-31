package lnd

import (
	"os/exec"
	"strings"
	"testing"
)

func hasCode(r ValidateResult, code string) bool {
	for _, d := range r.Diagnosticos {
		if d.Codigo == code {
			return true
		}
	}
	return false
}

func TestIndividualOpenCoreRFCs(t *testing.T) {
	cab := "# Nota Personal\n\n// perfil: lnd-1.2\n\n---\n\n"

	// RFC-04: validador duro + fmt idempotente
	if r := Validate(cab+"@nota a\ntitulo: Ok\n", ValidateOpts{Strict: true}); !hasCode(r, "LND-SYN-004") || r.Errores == 0 {
		t.Fatalf("esperaba LND-SYN-004 en strict: %+v", r)
	}
	if r := Validate(cab+"@config c\nmcp_token: secreto_en_claro\n@@\n", ValidateOpts{Strict: false}); !hasCode(r, "LND-SEC-005") {
		t.Fatalf("esperaba LND-SEC-005: %+v", r)
	}
	if r := Validate(cab+"@table t\n| a | b>\n@@\n", ValidateOpts{Strict: true}); !hasCode(r, "LND-SYN-006") {
		t.Fatalf("esperaba LND-SYN-006: %+v", r)
	}
	f1 := Format("# Doc\n\n---\n\n@nota a  \ntitulo: A\n@@\n", true)
	if !strings.Contains(f1, "// ids: a") || Format(f1, true) != f1 {
		t.Fatalf("fmt no idempotente o sin // ids:\n%s", f1)
	}

	// RFC-05: retrocompatibilidad lnd-1.1 + ext:
	if r := Validate("# Old\n\n// perfil: lnd-1.1\n\n---\n\n@nota n\ncapa_mdl: Libre\n@@\n", ValidateOpts{Strict: true}); r.Errores != 0 {
		t.Fatalf("rompió retrocompatibilidad lnd-1.1: %+v", r)
	}
	if r := Validate("# Ext\n\n// perfil: lnd-1.2 · ext: ontologia/v1\n\n---\n\n@nota n\ncapa_mdl: Bad\n@@\n", ValidateOpts{Strict: true}); !hasCode(r, "LND-ATTR-002") {
		t.Fatalf("esperaba LND-ATTR-002: %+v", r)
	}

	// RFC-03 (individual): HTML con CSP hermética y escapado XSS
	h := ExportHTML(cab + "@nota x\ntitulo: <script>alert(1)</script>\nTexto.\n@@\n")
	if !strings.Contains(h, "Content-Security-Policy") || !strings.Contains(h, "script-src &#39;none&#39;") || strings.Contains(h, "<script>") {
		t.Fatalf("HTML no hermético o sin escapado XSS:\n%s", h)
	}

	// RFC-01 (individual): mono-destinatario permitido; multi-destinatario rechazado en edición Apache-2.0
	if _, err := SealBaulIndividual("b1", "vault://yo/k", "ttl=60", "age1a · age1b", []byte("x"), []byte("k")); err == nil {
		t.Fatalf("edición individual no debe aceptar multi-destinatario")
	}
	if _, err := exec.LookPath("rage-keygen"); err == nil {
		out, err := exec.Command("rage-keygen").CombinedOutput()
		if err == nil {
			for _, ln := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(ln, "Public key:") {
					pub := strings.TrimSpace(strings.TrimPrefix(ln, "Public key:"))
					blk, err := SealBaulIndividual("b1", "vault://yo/k", "host=a;ttl=60", pub, []byte("sec"), []byte("hmac-k"))
					if err != nil {
						t.Fatalf("SealBaulIndividual: %v", err)
					}
					if r := Validate(cab+blk, ValidateOpts{Strict: true, HMACKey: []byte("hmac-k")}); r.Errores != 0 {
						t.Fatalf("@baul individual válido falló: %+v", r)
					}
					bad := strings.Replace(cab+blk, "ttl=60", "ttl=61", 1)
					if r := Validate(bad, ValidateOpts{Strict: true, HMACKey: []byte("hmac-k")}); !hasCode(r, "LND-BAUL-004") {
						t.Fatalf("alteración en politica_aad no detectada: %+v", r)
					}
					break
				}
			}
		}
	}
}

// TestBaulAgilidadCriptografica: fase 2 del plan. Sin perfil no se puede
// verificar el algoritmo; el híbrido exige atar el perfil en el AAD o sería un
// downgrade silencioso.
func TestBaulAgilidadCriptografica(t *testing.T) {
	cab := "# T\n\n// perfil: lnd-1.2 · ámbito: prueba\n\n---\n\n"
	armor := "-----BEGIN AGE ENCRYPTED FILE-----\nYWdlLWVuY3J5cHRpb24ub3JnL3YxCg==\n-----END AGE ENCRYPTED FILE-----"
	mac := strings.Repeat("a", 64)
	base := func(extra string) string {
		return cab + "@baul b1\nhandle_id: vault://api/k\nformato: age-v1-armor\ndestinatarios: age1abc\ndesbloqueo: cli_tty\npolitica_aad: host=a;ttl=300\nheader_hmac_sha256: " + mac + "\n" + extra + "\n" + armor + "\n@@\n"
	}
	// kid sin perfil_cripto -> error
	if r := Validate(base("kid: k-2026-1"), ValidateOpts{}); !hasCode(r, "LND-BAUL-006") {
		t.Fatalf("kid sin perfil_cripto no detectado: %+v", r)
	}
	// híbrido con el perfil atado en aad_binding y época -> sin errores
	ok := base("perfil_cripto: age-hybrid-x25519mlkem-v1\nkid: k-2026-1\nrot_epoch: 3\naad_binding: perfil=age-hybrid-x25519mlkem-v1;host=a")
	if r := Validate(ok, ValidateOpts{}); r.Errores != 0 {
		t.Fatalf("@baul híbrido bien atado dio errores: %+v", r)
	}
	// híbrido sin atar el perfil -> downgrade
	down := base("perfil_cripto: age-hybrid-x25519mlkem-v1\nkid: k-2026-1\nrot_epoch: 3")
	if r := Validate(down, ValidateOpts{}); !hasCode(r, "LND-BAUL-008") {
		t.Fatalf("downgrade no detectado: %+v", r)
	}
	// híbrido sin rot_epoch -> aviso
	sinEp := base("perfil_cripto: age-hybrid-x25519mlkem-v1\naad_binding: perfil=age-hybrid-x25519mlkem-v1")
	if r := Validate(sinEp, ValidateOpts{}); !hasCode(r, "LND-BAUL-007") {
		t.Fatalf("falta rot_epoch no avisado: %+v", r)
	}
}
