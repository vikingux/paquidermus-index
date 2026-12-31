package lnd

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	ageArmorBegin = "-----BEGIN AGE ENCRYPTED FILE-----"
	ageArmorEnd   = "-----END AGE ENCRYPTED FILE-----"
)

var (
	reVaultHandle = regexp.MustCompile(`^vault://[A-Za-z0-9._/-]+$`)
	reHex64       = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	// En validación se aceptan todos los modos válidos de la especificación para interoperabilidad.
	desbloqueoOK = map[string]bool{
		"yubikey_piv": true,
		"cli_tty":     true,
		"fd_socket":   true,
	}
)

// CanonicalBaulHeader construye la cabecera canónica de @baul para HMAC-SHA256.
func CanonicalBaulHeader(b *Bloque) string {
	body := strings.TrimSpace(strings.Join(b.Cuerpo, "\n"))
	bodySum := sha256.Sum256([]byte(body))
	var sb strings.Builder
	sb.WriteString("lnd-baul-v1\n")
	sb.WriteString("id:" + b.ID + "\n")
	sb.WriteString("handle_id:" + strings.TrimSpace(b.Get("handle_id")) + "\n")
	sb.WriteString("formato:" + strings.TrimSpace(b.Get("formato")) + "\n")
	sb.WriteString("destinatarios:" + strings.TrimSpace(b.Get("destinatarios")) + "\n")
	sb.WriteString("desbloqueo:" + strings.TrimSpace(b.Get("desbloqueo")) + "\n")
	sb.WriteString("politica_aad:" + strings.TrimSpace(b.Get("politica_aad")) + "\n")
	sb.WriteString("payload_sha256:" + hex.EncodeToString(bodySum[:]) + "\n")
	return sb.String()
}

// ComputeBaulHMAC calcula header_hmac_sha256 en hexadecimal.
func ComputeBaulHMAC(b *Bloque, key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(CanonicalBaulHeader(b)))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyBaulHMAC verifica en tiempo constante header_hmac_sha256.
func VerifyBaulHMAC(b *Bloque, key []byte) bool {
	want := strings.ToLower(strings.TrimSpace(b.Get("header_hmac_sha256")))
	if !reHex64.MatchString(want) || len(key) == 0 {
		return false
	}
	return hmac.Equal([]byte(ComputeBaulHMAC(b, key)), []byte(want))
}

func findAgeBinary() (string, error) {
	for _, name := range []string{"rage", "age"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
		home, _ := os.UserHomeDir()
		cand := filepath.Join(home, ".local", "bin", name)
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	return "", errors.New("no se encontró «rage» ni «age» en PATH ni en ~/.local/bin")
}

// SealBaulIndividual cifra plaintext con rage/age para UN solo destinatario local (cli_tty).
// Multi-destinatario de equipos, yubikey_piv, fd_socket y mediación ciega MCP viven en paquidermus-core.
func SealBaulIndividual(id, handleID, politicaAAD, recipient string, plaintext, hmacKey []byte) (string, error) {
	if !reVaultHandle.MatchString(handleID) {
		return "", fmt.Errorf("handle_id inválido %q (debe ser vault://...)", handleID)
	}
	recipient = strings.TrimSpace(recipient)
	if recipient == "" || strings.ContainsAny(recipient, ",· \t") {
		return "", errors.New("edición individual (Apache-2.0): se admite exactamente un destinatario age1...")
	}
	if len(hmacKey) == 0 {
		return "", errors.New("se requiere una clave HMAC no vacía para header_hmac_sha256")
	}
	bin, err := findAgeBinary()
	if err != nil {
		return "", err
	}
	cmd := exec.Command(bin, "-a", "-r", recipient)
	cmd.Stdin = bytes.NewReader(plaintext)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s fallo al cifrar: %s", filepath.Base(bin), strings.TrimSpace(errBuf.String()))
	}
	armor := strings.TrimSpace(out.String())
	if !strings.HasPrefix(armor, ageArmorBegin) || !strings.HasSuffix(armor, ageArmorEnd) {
		return "", errors.New("la salida del cifrador no es age-v1-armor válido")
	}
	tmp := &Bloque{
		Tipo:   "baul",
		ID:     id,
		Cuerpo: strings.Split(armor, "\n"),
		Props: []Prop{
			{K: "handle_id", V: handleID},
			{K: "formato", V: "age-v1-armor"},
			{K: "destinatarios", V: recipient},
			{K: "desbloqueo", V: "cli_tty"},
			{K: "politica_aad", V: politicaAAD},
		},
	}
	mac := ComputeBaulHMAC(tmp, hmacKey)
	var sb strings.Builder
	sb.WriteString("@baul " + id + "\n")
	sb.WriteString("handle_id: " + handleID + "\n")
	sb.WriteString("formato: age-v1-armor\n")
	sb.WriteString("destinatarios: " + recipient + "\n")
	sb.WriteString("desbloqueo: cli_tty\n")
	if politicaAAD != "" {
		sb.WriteString("politica_aad: " + politicaAAD + "\n")
	}
	sb.WriteString("header_hmac_sha256: " + mac + "\n\n")
	sb.WriteString(armor + "\n")
	sb.WriteString("@@\n")
	return sb.String(), nil
}

func validateBaulBlock(b *Bloque, hmacKey []byte, add func(linea, col int, id, nivel, cod, msg string)) {
	handle := strings.TrimSpace(b.Get("handle_id"))
	if !reVaultHandle.MatchString(handle) {
		add(b.Linea, 1, b.ID, "error", "LND-BAUL-001", fmt.Sprintf("@%s %s: «handle_id:» debe usar el esquema opaco vault://…", b.TipoCrudo, b.ID))
	}
	desb := strings.TrimSpace(b.Get("desbloqueo"))
	if desb == "" || strings.Contains(strings.ToLower(desb), "env") || !desbloqueoOK[strings.ToLower(desb)] {
		add(b.Linea, 1, b.ID, "error", "LND-BAUL-002", fmt.Sprintf("@%s %s: «desbloqueo: %s» no permitido (solo yubikey_piv, cli_tty o fd_socket; prohibido env)", b.TipoCrudo, b.ID, desb))
	}
	pol := strings.TrimSpace(b.Get("politica_aad"))
	mac := strings.TrimSpace(b.Get("header_hmac_sha256"))
	if mac != "" && pol == "" {
		add(b.Linea, 1, b.ID, "aviso", "LND-BAUL-003", fmt.Sprintf("@%s %s: «header_hmac_sha256:» presente sin «politica_aad:»", b.TipoCrudo, b.ID))
	}
	if mac == "" || !reHex64.MatchString(mac) {
		add(b.Linea, 1, b.ID, "error", "LND-BAUL-004", fmt.Sprintf("@%s %s: «header_hmac_sha256:» ausente o mal formado (64 hex)", b.TipoCrudo, b.ID))
	} else if len(hmacKey) > 0 && !VerifyBaulHMAC(b, hmacKey) {
		add(b.Linea, 1, b.ID, "error", "LND-BAUL-004", fmt.Sprintf("@%s %s: integridad fallida — header_hmac_sha256 no coincide con politica_aad/cabecera/cuerpo", b.TipoCrudo, b.ID))
	}
	body := strings.TrimSpace(strings.Join(b.Cuerpo, "\n"))
	if !strings.HasPrefix(body, ageArmorBegin) || !strings.HasSuffix(body, ageArmorEnd) {
		add(b.Linea, 1, b.ID, "error", "LND-BAUL-005", fmt.Sprintf("@%s %s: el cuerpo debe ir cifrado en ASCII armor (%s)", b.TipoCrudo, b.ID, ageArmorBegin))
	}
	// Fase 2 del plan: agilidad criptografica. Un @baul con kid (clave
	// identificada) tiene que declarar con que perfil se cifro y en que epoca
	// de rotacion, o no se puede migrar a hibrido ni detectar un downgrade.
	perfil := strings.TrimSpace(b.Get("perfil_cripto"))
	kid := strings.TrimSpace(b.Get("kid"))
	epoch := strings.TrimSpace(b.Get("rot_epoch"))
	if kid != "" && perfil == "" {
		add(b.Linea, 1, b.ID, "error", "LND-BAUL-006", fmt.Sprintf("@%s %s: «kid:» sin «perfil_cripto:» (age-x25519-v1 o age-hybrid-x25519mlkem-v1): no se puede verificar el algoritmo", b.TipoCrudo, b.ID))
	}
	if perfil == "age-hybrid-x25519mlkem-v1" && epoch == "" {
		add(b.Linea, 1, b.ID, "aviso", "LND-BAUL-007", fmt.Sprintf("@%s %s: perfil hibrido sin «rot_epoch:»: no se sabe a que epoca de rotacion pertenece", b.TipoCrudo, b.ID))
	}
	// Downgrade silencioso: el perfil dice hibrido pero politica_aad/aad_binding
	// no lo atan. Se detecta por la marca del perfil en el AAD.
	if perfil == "age-hybrid-x25519mlkem-v1" {
		ata := strings.TrimSpace(b.Get("aad_binding")) + " " + pol
		if !strings.Contains(strings.ToLower(ata), "perfil=age-hybrid-x25519mlkem-v1") {
			add(b.Linea, 1, b.ID, "error", "LND-BAUL-008", fmt.Sprintf("@%s %s: downgrade: perfil_cripto es hibrido pero «aad_binding:»/«politica_aad:» no ata perfil=age-hybrid-x25519mlkem-v1", b.TipoCrudo, b.ID))
		}
	}
}
