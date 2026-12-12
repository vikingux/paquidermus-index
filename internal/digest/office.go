package digest

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// maxPart caps the uncompressed size read from one part of an office
// container (zip-bomb guard).
const maxPart = 32 << 20

// officeText extracts plain text from OOXML (docx, xlsx, pptx) and OpenDocument
// (odt, ods, odp) files with the standard library only. No macros or external
// content are touched; the original is opened read-only.
func officeText(p string) (string, error) {
	zr, err := zip.OpenReader(p)
	if err != nil {
		return "", fmt.Errorf("not a readable office container: %w", err)
	}
	defer zr.Close()
	return officeDe(&zr.Reader, filepath.Ext(p))
}

// officeDe: the text of an open OOXML/ODF container; ext picks the format.
func officeDe(zr *zip.Reader, ext string) (string, error) {
	var err error
	parts := map[string]*zip.File{}
	for _, f := range zr.File {
		parts[f.Name] = f
	}
	var out string
	switch strings.ToLower(ext) {
	case ".docx":
		out, err = ooxmlWord(parts)
	case ".xlsx":
		out, err = ooxmlSheets(parts)
	case ".pptx":
		out, err = ooxmlSlides(parts)
	case ".odt", ".ods", ".odp":
		out, err = odfText(parts)
	default:
		err = fmt.Errorf("unsupported office extension %q", ext)
	}
	if err != nil {
		return "", err
	}
	return out, nil
}

func readPart(parts map[string]*zip.File, name string) ([]byte, error) {
	f, ok := parts[name]
	if !ok {
		return nil, fmt.Errorf("missing %s", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxPart))
	return b, err
}

func numSorted(names []string, re *regexp.Regexp) []string {
	sort.Slice(names, func(i, j int) bool {
		a, _ := strconv.Atoi(re.FindStringSubmatch(names[i])[1])
		b, _ := strconv.Atoi(re.FindStringSubmatch(names[j])[1])
		return a < b
	})
	return names
}

// xmlText walks an XML part. textTag is the local name of text runs; breakTags end a line.
func xmlText(b []byte, textTag string, breakTags ...string) (string, error) {
	brk := map[string]bool{}
	for _, t := range breakTags {
		brk[t] = true
	}
	d := xml.NewDecoder(strings.NewReader(string(b)))
	d.Strict = false
	var sb strings.Builder
	in := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == textTag {
				in++
			}
			if t.Name.Local == "tab" {
				sb.WriteByte('\t')
			}
		case xml.EndElement:
			if t.Name.Local == textTag && in > 0 {
				in--
			}
			if brk[t.Name.Local] {
				sb.WriteByte('\n')
			}
		case xml.CharData:
			if in > 0 {
				sb.Write(t)
			}
		}
	}
	return strings.TrimSpace(sb.String()), nil
}

func ooxmlWord(parts map[string]*zip.File) (string, error) {
	b, err := readPart(parts, "word/document.xml")
	if err != nil {
		return "", err
	}
	return xmlText(b, "t", "p")
}

var reSlide = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

func ooxmlSlides(parts map[string]*zip.File) (string, error) {
	var names []string
	for n := range parts {
		if reSlide.MatchString(n) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return "", fmt.Errorf("no slides found")
	}
	var sb strings.Builder
	for i, n := range numSorted(names, reSlide) {
		b, err := readPart(parts, n)
		if err != nil {
			return "", err
		}
		t, err := xmlText(b, "t", "p")
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&sb, "## Slide %d\n\n%s\n\n", i+1, t)
	}
	return strings.TrimSpace(sb.String()), nil
}

var reSheet = regexp.MustCompile(`^xl/worksheets/sheet(\d+)\.xml$`)

func ooxmlSheets(parts map[string]*zip.File) (string, error) {
	var shared []string
	if b, err := readPart(parts, "xl/sharedStrings.xml"); err == nil {
		d := xml.NewDecoder(strings.NewReader(string(b)))
		d.Strict = false
		var cur strings.Builder
		inSI, inT := false, false
		for {
			tok, err := d.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "si":
					inSI, cur = true, strings.Builder{}
				case "t":
					inT = inSI
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "si":
					shared = append(shared, cur.String())
					inSI = false
				case "t":
					inT = false
				}
			case xml.CharData:
				if inT {
					cur.Write(t)
				}
			}
		}
	}
	var names []string
	for n := range parts {
		if reSheet.MatchString(n) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return "", fmt.Errorf("no worksheets found")
	}
	var sb strings.Builder
	for i, n := range numSorted(names, reSheet) {
		b, err := readPart(parts, n)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&sb, "## Sheet %d\n\n", i+1)
		d := xml.NewDecoder(strings.NewReader(string(b)))
		d.Strict = false
		var typ string
		var val strings.Builder
		inV, inT, firstInRow := false, false, true
		for {
			tok, err := d.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "row":
					firstInRow = true
				case "c":
					typ = ""
					for _, a := range t.Attr {
						if a.Name.Local == "t" {
							typ = a.Value
						}
					}
					val.Reset()
				case "v":
					inV = true
				case "t":
					inT = true
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "v":
					inV = false
				case "t":
					inT = false
				case "c":
					s := val.String()
					if typ == "s" {
						if k, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && k >= 0 && k < len(shared) {
							s = shared[k]
						}
					}
					if !firstInRow {
						sb.WriteByte('\t')
					}
					firstInRow = false
					sb.WriteString(strings.NewReplacer("\t", " ", "\n", " ").Replace(s))
				case "row":
					sb.WriteByte('\n')
				}
			case xml.CharData:
				if inV || inT {
					val.Write(t)
				}
			}
		}
		sb.WriteByte('\n')
	}
	return strings.TrimSpace(sb.String()), nil
}

func odfText(parts map[string]*zip.File) (string, error) {
	b, err := readPart(parts, "content.xml")
	if err != nil {
		return "", err
	}
	d := xml.NewDecoder(strings.NewReader(string(b)))
	d.Strict = false
	var sb strings.Builder
	depth := 0 // inside a text:p or text:h
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p", "h":
				depth++
			case "tab":
				sb.WriteByte('\t')
			case "s":
				sb.WriteByte(' ')
			case "line-break":
				sb.WriteByte('\n')
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p", "h":
				if depth > 0 {
					depth--
				}
				sb.WriteByte('\n')
			case "table-cell":
				sb.WriteByte('\t')
			case "table-row":
				sb.WriteByte('\n')
			}
		case xml.CharData:
			if depth > 0 {
				sb.Write(t)
			}
		}
	}
	return strings.TrimSpace(strings.ReplaceAll(sb.String(), "\n\t", "\t")), nil
}
