package lnd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// SpecEvent representa un evento de streaming JSONL de lnd-render (Apache-2.0).
type SpecEvent struct {
	Event     string            `json:"event"` // lnd-open | prop | body | close | error | done
	BlockID   string            `json:"block_id,omitempty"`
	BlockType string            `json:"block_type,omitempty"`
	Key       string            `json:"key,omitempty"`
	Value     string            `json:"value,omitempty"`
	Body      string            `json:"body,omitempty"`
	SHA256    string            `json:"sha256,omitempty"`
	Message   string            `json:"message,omitempty"`
	Linea     int               `json:"linea,omitempty"`
	Props     map[string]string `json:"props,omitempty"`
}

// RenderPromptOptions configura la generación de prompt para agentes desde el catálogo UI.
type RenderPromptOptions struct {
	CatalogSrc string
}

// BuildRenderPrompt genera un prompt determinista para LLMs a partir de un catálogo .lnd
// (por defecto el vocabulario núcleo de lnd-render).
func BuildRenderPrompt(opts RenderPromptOptions) string {
	var sb strings.Builder
	sb.WriteString("Eres un generador estricto de documentos LANDDY (.lnd perfil lnd-1.2).\n")
	sb.WriteString("Reglas obligatorias:\n")
	sb.WriteString("1. Nunca emitas HTML crudo, CSS inline, JSX ni <script>.\n")
	sb.WriteString("2. Cierra cada bloque declarado con @@ y usa IDs únicos en todo el documento.\n")
	sb.WriteString("3. Nunca escribas mcp_token: en claro; usa @baul con handle_id: vault://...\n")
	sb.WriteString("4. Todo bloque con actor: Agente nace con certeza: Supuesto o Por verificar.\n")
	sb.WriteString("5. Usa evaporar_en: vista_cliente cuando existan datos internos.\n")
	sb.WriteString("6. Toda acción interactiva declara esperado_sha256 para concurrencia CAS 409.\n\n")

	if strings.TrimSpace(opts.CatalogSrc) != "" {
		doc := Parse(opts.CatalogSrc)
		sb.WriteString("Componentes declarados en el catálogo:\n")
		for _, b := range doc.Bloques {
			if b.Tipo == "md" || b.ID == "" {
				continue
			}
			bloque := ""
			props := ""
			vistas := ""
			for _, p := range b.Props {
				switch p.K {
				case "bloque", "block":
					bloque = p.V
				case "props":
					props = p.V
				case "vistas", "views":
					vistas = p.V
				}
			}
			if bloque != "" {
				sb.WriteString(fmt.Sprintf("- @%s (id=%s): props=[%s] vistas=[%s]\n", bloque, b.ID, props, vistas))
			}
		}
		return sb.String()
	}

	sb.WriteString("Componentes base disponibles:\n")
	sb.WriteString("- @hero: texto, subtitulo, icono, pos\n")
	sb.WriteString("- @heading: texto, nivel\n")
	sb.WriteString("- @nota: titulo, tipo, estado, atencion, evaporar_en\n")
	sb.WriteString("- @stat: texto, unidad, tendencia, fecha\n")
	sb.WriteString("- @decision: pregunta, opciones, criterio, elegida, estado, confianza\n")
	sb.WriteString("- @tarea: estado, prioridad, depende, endpoint_destino, idempotency_key\n")
	sb.WriteString("- @proceso / @paso: estado_inicial, transiciones, compensacion\n")
	sb.WriteString("- @baul: handle_id (vault://...), desbloqueo, politica_aad, header_hmac_sha256\n")
	return sb.String()
}

// BuildSpecStream convierte un documento .lnd en eventos SpecStream ordenados y verifica sintaxis.
// Siempre redacta la carga cifrada de @baul/vault antes de emitir.
func BuildSpecStream(src string) ([]SpecEvent, bool) {
	doc := Parse(src)
	var events []SpecEvent
	hasErr := false
	for _, d := range doc.Diags {
		if d.Nivel == "error" {
			hasErr = true
			events = append(events, SpecEvent{
				Event:   "error",
				Linea:   d.Linea,
				Message: fmt.Sprintf("%s: %s", d.Codigo, d.Msg),
			})
		}
	}

	for _, b := range doc.Bloques {
		if b.Tipo == "md" {
			text := strings.TrimSpace(strings.Join(b.Cuerpo, "\n"))
			if text != "" {
				events = append(events, SpecEvent{
					Event: "body",
					Body:  text,
					Linea: b.Linea,
				})
			}
			continue
		}
		id := b.ID
		events = append(events, SpecEvent{
			Event:     "lnd-open",
			BlockID:   id,
			BlockType: b.TipoCrudo,
			Linea:     b.Linea,
		})
		isBaul := b.Tipo == "baul" || b.Tipo == "vault" || b.Canon == "baul" || b.Canon == "vault"
		for _, p := range b.Props {
			val := p.V
			if isBaul && (p.K == "payload" || p.K == "armor" || p.K == "contenido" || p.K == "secret" || p.K == "token") {
				val = "[REDACTADO]"
			}
			events = append(events, SpecEvent{
				Event:   "prop",
				BlockID: id,
				Key:     p.K,
				Value:   val,
			})
		}
		body := strings.TrimSpace(strings.Join(b.Cuerpo, "\n"))
		if body != "" {
			if isBaul {
				body = "[BAUL SELLADO]"
			}
			events = append(events, SpecEvent{
				Event:   "body",
				BlockID: id,
				Body:    body,
			})
		}
		events = append(events, SpecEvent{
			Event:     "close",
			BlockID:   id,
			BlockType: b.TipoCrudo,
		})
	}
	sum := sha256.Sum256([]byte(src))
	events = append(events, SpecEvent{
		Event:  "done",
		SHA256: hex.EncodeToString(sum[:])[:16],
	})
	return events, !hasErr
}

// FormatSpecStreamJSONL serializa los eventos en líneas JSON (NDJSON).
func FormatSpecStreamJSONL(events []SpecEvent) string {
	var sb strings.Builder
	for _, ev := range events {
		b, _ := json.Marshal(ev)
		sb.Write(b)
		sb.WriteByte('\n')
	}
	return sb.String()
}

// RenderChatCards genera JSON seguro para Slack Block Kit o Microsoft Teams Adaptive Cards.
// Nunca expone contenido ni cargas de @baul.
func RenderChatCards(src, platform string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(platform))
	if p != "slack" && p != "teams" {
		return "", fmt.Errorf("plataforma no soportada %q (use slack o teams)", platform)
	}
	doc := Parse(src)
	title := doc.Titulo()
	if title == "" {
		title = "LANDDY .lnd"
	}

	type cardItem struct {
		Header string
		Body   string
	}
	var items []cardItem
	for _, b := range doc.Bloques {
		if b.Tipo == "md" {
			continue
		}
		isBaul := b.Tipo == "baul" || b.Tipo == "vault" || b.Canon == "baul" || b.Canon == "vault"
		if isBaul {
			handle := "vault://sellado"
			for _, prop := range b.Props {
				if prop.K == "handle_id" {
					handle = prop.V
				}
			}
			items = append(items, cardItem{
				Header: fmt.Sprintf("@%s %s (sellado)", b.TipoCrudo, b.ID),
				Body:   fmt.Sprintf("handle: %s · payload redactado", handle),
			})
			continue
		}
		var details []string
		for _, prop := range b.Props {
			if len(details) >= 6 {
				break
			}
			details = append(details, fmt.Sprintf("%s: %s", prop.K, prop.V))
		}
		body := strings.TrimSpace(strings.Join(b.Cuerpo, "\n"))
		if body != "" {
			if len(body) > 220 {
				body = body[:220] + "…"
			}
			details = append(details, body)
		}
		items = append(items, cardItem{
			Header: fmt.Sprintf("@%s %s", b.TipoCrudo, b.ID),
			Body:   strings.Join(details, "\n"),
		})
	}

	if p == "slack" {
		blocks := []map[string]any{
			{
				"type": "header",
				"text": map[string]string{"type": "plain_text", "text": title},
			},
		}
		for _, it := range items {
			if len(blocks) >= 48 {
				break
			}
			blocks = append(blocks, map[string]any{
				"type": "section",
				"text": map[string]string{
					"type": "mrkdwn",
					"text": fmt.Sprintf("*%s*\n%s", it.Header, it.Body),
				},
			})
		}
		out, err := json.MarshalIndent(map[string]any{"blocks": blocks}, "", "  ")
		return string(out) + "\n", err
	}

	body := []map[string]any{
		{
			"type":   "TextBlock",
			"size":   "Large",
			"weight": "Bolder",
			"text":   title,
		},
	}
	for _, it := range items {
		body = append(body, map[string]any{
			"type": "Container",
			"items": []map[string]any{
				{"type": "TextBlock", "weight": "Bolder", "text": it.Header, "wrap": true},
				{"type": "TextBlock", "text": it.Body, "wrap": true},
			},
		})
	}
	card := map[string]any{
		"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
		"type":    "AdaptiveCard",
		"version": "1.5",
		"body":    body,
	}
	out, err := json.MarshalIndent(card, "", "  ")
	return string(out) + "\n", err
}

// RenderInitTemplate devuelve una plantilla inicial .lnd válida para lnd-render (0 errores --strict).
func RenderInitTemplate(title string) string {
	if strings.TrimSpace(title) == "" {
		title = "Panel LANDDY Studio"
	}
	return fmt.Sprintf(`# %s
Documento UI declarativo para lnd-render (Apache-2.0).

// perfil: lnd-1.2 · ext: paquidermus/v1, ontologia/v1, skills/v1 · claves: es

---

@hero hero-inicio
texto: %s
subtitulo: Fuente única en texto plano con 6 registries de salida
@@

@stat st-estado
texto: 0 errores de validación
unidad: --strict
tendencia: estable
@@

@decision d-arquitectura
pregunta: ¿Qué registro usar primero para distribuir este documento?
opciones: html-capsula · chat-cards · tui
criterio: Seguridad y portabilidad | 5 | 4 | 4 | 4
elegida: html-capsula
confianza: 0.90
estado: decidida
fecha: 2026-12-31
actor: Humano
@@

@tarea t-publicar
estado: pendiente
prioridad: alta
titulo: Exportar cápsula HTML hermética y tarjetas chat
@@
`, title, title)
}
