package lnd

import (
	"strings"
	"testing"
)

func TestRenderPromptSpecStreamChatCardsInit(t *testing.T) {
	tmpl := RenderInitTemplate("Demo Render")
	vr := Validate(tmpl, ValidateOpts{Strict: true, SkipSchema: true})
	if vr.Errores != 0 {
		t.Fatalf("plantilla init debe validar con 0 errores, got %+v", vr.Diagnosticos)
	}

	prompt := BuildRenderPrompt(RenderPromptOptions{})
	if !strings.Contains(prompt, "@baul") || !strings.Contains(prompt, "CAS 409") {
		t.Fatalf("prompt incompleto:\n%s", prompt)
	}

	srcWithSecret := tmpl + "\n@baul sec-1\nhandle_id: vault://prod/api\ndesbloqueo: cli_tty\npolitica_aad: host=api\nheader_hmac_sha256: abcd\n\n-----BEGIN AGE ENCRYPTED FILE-----\nSECRET_PAYLOAD\n-----END AGE ENCRYPTED FILE-----\n@@\n"
	evs, ok := BuildSpecStream(srcWithSecret)
	if !ok {
		t.Fatalf("BuildSpecStream falló")
	}
	jsonl := FormatSpecStreamJSONL(evs)
	if strings.Contains(jsonl, "SECRET_PAYLOAD") || !strings.Contains(jsonl, `"event":"done"`) {
		t.Fatalf("SpecStream filtró secreto o faltó done:\n%s", jsonl)
	}

	slack, err := RenderChatCards(srcWithSecret, "slack")
	if err != nil {
		t.Fatalf("slack: %v", err)
	}
	if strings.Contains(slack, "SECRET_PAYLOAD") || !strings.Contains(slack, "vault://prod/api") {
		t.Fatalf("slack filtró secreto o faltó handle:\n%s", slack)
	}

	teams, err := RenderChatCards(srcWithSecret, "teams")
	if err != nil {
		t.Fatalf("teams: %v", err)
	}
	if !strings.Contains(teams, "AdaptiveCard") || strings.Contains(teams, "SECRET_PAYLOAD") {
		t.Fatalf("teams inválido:\n%s", teams)
	}
}
