package lnd

import (
	"regexp"
	"strings"
)

var reSecIDsComment = regexp.MustCompile(`^//\s*ids(?:-seccion)?:\s*`)

// Format normaliza saltos de línea, espacios finales fuera de cercas de código y,
// si withIndices es true, regenera comentarios `// ids: id1, id2` por cada sección `---`.
func Format(src string, withIndices bool) string {
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	trailingNL := strings.HasSuffix(norm, "\n")
	lines := strings.Split(norm, "\n")
	if trailingNL && len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	cleaned := make([]string, 0, len(lines))
	inFence := false
	for _, raw := range lines {
		st := strings.TrimLeft(raw, " \t")
		if strings.HasPrefix(st, "```") {
			inFence = !inFence
			cleaned = append(cleaned, strings.TrimRight(raw, " \t"))
			continue
		}
		if !inFence && withIndices && reSecIDsComment.MatchString(st) {
			continue
		}
		if inFence {
			cleaned = append(cleaned, raw)
		} else {
			cleaned = append(cleaned, strings.TrimRight(raw, " \t"))
		}
	}

	if !withIndices {
		out := strings.Join(cleaned, "\n")
		if trailingNL {
			out += "\n"
		}
		return out
	}

	doc := Parse(strings.Join(cleaned, "\n"))
	secIDs := map[int][]string{}
	for _, b := range doc.Bloques {
		if b.Tipo == "md" || b.ID == "" {
			continue
		}
		secIDs[b.Sec] = append(secIDs[b.Sec], b.ID)
	}

	out := make([]string, 0, len(cleaned)+len(secIDs))
	sec := 0
	inFence = false
	for _, raw := range cleaned {
		st := strings.TrimLeft(raw, " \t")
		if strings.HasPrefix(st, "```") {
			inFence = !inFence
		}
		out = append(out, raw)
		if !inFence && strings.TrimSpace(raw) == "---" {
			sec++
			if ids := secIDs[sec]; len(ids) > 0 {
				out = append(out, "// ids: "+strings.Join(ids, ", "))
			}
		}
	}

	res := strings.Join(out, "\n")
	if trailingNL {
		res += "\n"
	}
	return res
}
