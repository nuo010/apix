package format

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"strings"
)

var errInvalidXML = errors.New("invalid XML")

type xmlNodeKind uint8

const (
	xmlNodeElement xmlNodeKind = iota
	xmlNodeText
	xmlNodeComment
	xmlNodeProcInst
	xmlNodeDirective
)

type xmlNode struct {
	kind     xmlNodeKind
	name     xml.Name
	attrs    []xml.Attr
	text     string
	target   string
	children []*xmlNode
}

// IsXML recognizes an XML media type (including structured +xml types), or a
// valid XML body even when the server omitted or misreported Content-Type.
// Explicit text/html responses are excluded so HTML stays in HTML preview mode.
func IsXML(contentType string, body []byte) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err == nil {
		mediaType = strings.ToLower(mediaType)
		if mediaType == "application/xml" || mediaType == "text/xml" || strings.HasSuffix(mediaType, "+xml") {
			return true
		}
		if mediaType == "text/html" {
			return false
		}
	}
	return ValidXML(body)
}

// ValidXML reports whether body is a well-formed XML document with a single root element.
func ValidXML(body []byte) bool {
	_, err := parseXMLDocument(body)
	return err == nil
}

// PrettyXML indents XML with two spaces while preserving namespace prefixes,
// attribute order, processing instructions, comments, and leaf element text.
// Leading and trailing whitespace is removed for a stable display.
func PrettyXML(body []byte) (string, error) {
	roots, err := parseXMLDocument(body)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for i, node := range roots {
		if i > 0 {
			b.WriteByte('\n')
		}
		writeXMLNode(&b, node, 0)
	}
	return b.String(), nil
}

func parseXMLDocument(body []byte) ([]*xmlNode, error) {
	trimmed := bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	trimmed = bytes.TrimSpace(trimmed)
	if len(trimmed) == 0 || trimmed[0] != '<' {
		return nil, errInvalidXML
	}
	dec := xml.NewDecoder(bytes.NewReader(trimmed))
	var roots []*xmlNode
	var stack []*xmlNode
	rootElements := 0

	appendNode := func(n *xmlNode) {
		if len(stack) == 0 {
			roots = append(roots, n)
		} else {
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, n)
		}
	}

	for {
		tok, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) == 0 {
				rootElements++
				if rootElements > 1 {
					return nil, errInvalidXML
				}
			}
			copied := t.Copy()
			node := &xmlNode{
				kind:  xmlNodeElement,
				name:  copied.Name,
				attrs: copied.Attr,
			}
			appendNode(node)
			stack = append(stack, node)
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1].name != t.Name {
				return nil, errInvalidXML
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			text := string(t)
			if len(stack) == 0 {
				if strings.TrimSpace(text) != "" {
					return nil, errInvalidXML
				}
				continue
			}
			appendNode(&xmlNode{kind: xmlNodeText, text: text})
		case xml.Comment:
			appendNode(&xmlNode{kind: xmlNodeComment, text: string(t)})
		case xml.ProcInst:
			appendNode(&xmlNode{kind: xmlNodeProcInst, target: t.Target, text: strings.TrimSpace(string(t.Inst))})
		case xml.Directive:
			appendNode(&xmlNode{kind: xmlNodeDirective, text: strings.TrimSpace(string(t))})
		}
	}
	if len(stack) != 0 || rootElements != 1 {
		return nil, errInvalidXML
	}
	return roots, nil
}

func writeXMLNode(b *strings.Builder, node *xmlNode, depth int) {
	writeXMLIndent(b, depth)
	switch node.kind {
	case xmlNodeProcInst:
		b.WriteString("<?")
		b.WriteString(node.target)
		if node.text != "" {
			b.WriteByte(' ')
			b.WriteString(node.text)
		}
		b.WriteString("?>")
	case xmlNodeComment:
		b.WriteString("<!--")
		b.WriteString(node.text)
		b.WriteString("-->")
	case xmlNodeDirective:
		b.WriteString("<!")
		b.WriteString(node.text)
		b.WriteByte('>')
	case xmlNodeElement:
		name := formatXMLName(node.name)
		hasStructured := false
		hasNonEmptyText := false
		for _, child := range node.children {
			if child.kind == xmlNodeText {
				if strings.TrimSpace(child.text) != "" {
					hasNonEmptyText = true
				}
			} else {
				hasStructured = true
			}
		}
		b.WriteByte('<')
		b.WriteString(name)
		for _, attr := range node.attrs {
			b.WriteByte(' ')
			b.WriteString(formatXMLName(attr.Name))
			b.WriteString(`="`)
			writeXMLEscaped(b, attr.Value, true)
			b.WriteByte('"')
		}
		if !hasStructured && !hasNonEmptyText {
			b.WriteString("/>")
			return
		}
		b.WriteByte('>')
		if !hasStructured {
			for _, child := range node.children {
				writeXMLEscaped(b, child.text, false)
			}
			b.WriteString("</")
			b.WriteString(name)
			b.WriteByte('>')
			return
		}
		for _, child := range node.children {
			if child.kind == xmlNodeText {
				trimmed := strings.TrimSpace(child.text)
				if trimmed == "" {
					continue
				}
				b.WriteByte('\n')
				writeXMLIndent(b, depth+1)
				writeXMLEscaped(b, trimmed, false)
				continue
			}
			b.WriteByte('\n')
			writeXMLNode(b, child, depth+1)
		}
		b.WriteByte('\n')
		writeXMLIndent(b, depth)
		b.WriteString("</")
		b.WriteString(name)
		b.WriteByte('>')
	}
}

func writeXMLIndent(b *strings.Builder, depth int) {
	for i := 0; i < depth; i++ {
		b.WriteString("  ")
	}
}

func formatXMLName(name xml.Name) string {
	if name.Space != "" {
		return name.Space + ":" + name.Local
	}
	return name.Local
}

func writeXMLEscaped(b *strings.Builder, s string, attr bool) {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			if attr {
				b.WriteString("&quot;")
			} else {
				b.WriteByte('"')
			}
		default:
			b.WriteByte(s[i])
		}
	}
}

// TokenizeXML preserves every source byte and returns tokens per logical line.
// Invalid or incomplete XML is deliberately plain, with no misleading colors.
// Call once when installing a response, never from a painter.
func TokenizeXML(value string) [][]Token {
	return tokenizeXML(value, ValidXML([]byte(value)))
}

// TokenizeXMLDraft highlights recognizable XML tokens even while a document is incomplete.
func TokenizeXMLDraft(value string) [][]Token {
	return tokenizeXML(value, true)
}

type xmlScanState uint8

const (
	xmlStateText xmlScanState = iota
	xmlStateTagName
	xmlStateTagBody
	xmlStatePIName
	xmlStatePIBody
	xmlStateAttrValue
	xmlStateComment
	xmlStateCDATA
	xmlStateDirective
)

func tokenizeXML(value string, highlight bool) [][]Token {
	lines := strings.Split(value, "\n")
	out := make([][]Token, len(lines))
	if !highlight {
		for n, line := range lines {
			out[n] = []Token{{End: len(line), Kind: Plain}}
		}
		return out
	}

	state := xmlStateText
	returnState := xmlStateTagBody
	var quote byte

	for n, line := range lines {
		for i := 0; i < len(line); {
			start := i
			switch state {
			case xmlStateComment:
				if idx := strings.Index(line[i:], "-->"); idx >= 0 {
					i += idx + 3
					state = xmlStateText
				} else {
					i = len(line)
				}
				out[n] = append(out[n], Token{Start: start, End: i, Kind: Comment})

			case xmlStateCDATA:
				if idx := strings.Index(line[i:], "]]>"); idx >= 0 {
					i += idx + 3
					state = xmlStateText
				} else {
					i = len(line)
				}
				out[n] = append(out[n], Token{Start: start, End: i, Kind: Literal})

			case xmlStateDirective:
				if idx := strings.IndexByte(line[i:], '>'); idx >= 0 {
					i += idx + 1
					state = xmlStateText
				} else {
					i = len(line)
				}
				out[n] = append(out[n], Token{Start: start, End: i, Kind: Literal})

			case xmlStateAttrValue:
				if idx := strings.IndexByte(line[i:], quote); idx >= 0 {
					i += idx + 1
					state = returnState
				} else {
					i = len(line)
				}
				out[n] = append(out[n], Token{Start: start, End: i, Kind: String})

			case xmlStateTagName, xmlStatePIName:
				nextBody := xmlStateTagBody
				if state == xmlStatePIName {
					nextBody = xmlStatePIBody
				}
				if isXMLSpace(line[i]) {
					for i < len(line) && isXMLSpace(line[i]) {
						i++
					}
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Plain})
					state = nextBody
					continue
				}
				if state == xmlStateTagName && strings.HasPrefix(line[i:], "/>") {
					i += 2
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
					state = xmlStateText
					continue
				}
				if state == xmlStateTagName && line[i] == '>' {
					i++
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
					state = xmlStateText
					continue
				}
				if state == xmlStatePIName && strings.HasPrefix(line[i:], "?>") {
					i += 2
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
					state = xmlStateText
					continue
				}
				for i < len(line) && !isXMLNameStop(line[i]) {
					i++
				}
				if i == start {
					i++
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
				} else {
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Key})
				}
				state = nextBody

			case xmlStateTagBody, xmlStatePIBody:
				if isXMLSpace(line[i]) {
					for i < len(line) && isXMLSpace(line[i]) {
						i++
					}
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Plain})
					continue
				}
				if state == xmlStateTagBody && strings.HasPrefix(line[i:], "/>") {
					i += 2
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
					state = xmlStateText
					continue
				}
				if state == xmlStateTagBody && line[i] == '>' {
					i++
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
					state = xmlStateText
					continue
				}
				if state == xmlStatePIBody && strings.HasPrefix(line[i:], "?>") {
					i += 2
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
					state = xmlStateText
					continue
				}
				if line[i] == '=' {
					i++
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
					continue
				}
				if line[i] == '"' || line[i] == '\'' {
					quote = line[i]
					returnState = state
					i++
					if idx := strings.IndexByte(line[i:], quote); idx >= 0 {
						i += idx + 1
					} else {
						i = len(line)
						state = xmlStateAttrValue
					}
					out[n] = append(out[n], Token{Start: start, End: i, Kind: String})
					continue
				}
				if line[i] == '<' {
					state = xmlStateText
					continue
				}
				for i < len(line) && !isXMLNameStop(line[i]) {
					i++
				}
				if i == start {
					i++
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
				} else {
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Number})
				}

			default: // xmlStateText
				if line[i] == '<' {
					switch {
					case strings.HasPrefix(line[i:], "<!--"):
						i += 4
						if idx := strings.Index(line[i:], "-->"); idx >= 0 {
							i += idx + 3
						} else {
							i = len(line)
							state = xmlStateComment
						}
						out[n] = append(out[n], Token{Start: start, End: i, Kind: Comment})
					case strings.HasPrefix(line[i:], "<![CDATA["):
						i += 9
						if idx := strings.Index(line[i:], "]]>"); idx >= 0 {
							i += idx + 3
						} else {
							i = len(line)
							state = xmlStateCDATA
						}
						out[n] = append(out[n], Token{Start: start, End: i, Kind: Literal})
					case strings.HasPrefix(line[i:], "<?"):
						i += 2
						out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
						state = xmlStatePIName
					case strings.HasPrefix(line[i:], "<!"):
						i += 2
						if idx := strings.IndexByte(line[i:], '>'); idx >= 0 {
							i += idx + 1
						} else {
							i = len(line)
							state = xmlStateDirective
						}
						out[n] = append(out[n], Token{Start: start, End: i, Kind: Literal})
					case strings.HasPrefix(line[i:], "</"):
						i += 2
						out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
						state = xmlStateTagName
					default:
						i++
						out[n] = append(out[n], Token{Start: start, End: i, Kind: Punctuation})
						state = xmlStateTagName
					}
					continue
				}
				if line[i] == '&' {
					if end := scanXMLEntity(line, i); end > i {
						i = end
						out[n] = append(out[n], Token{Start: start, End: i, Kind: Literal})
						continue
					}
					i++
				}
				for i < len(line) && line[i] != '<' && line[i] != '&' {
					i++
				}
				out[n] = append(out[n], Token{Start: start, End: i, Kind: Plain})
			}
		}
	}
	return out
}

func isXMLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r'
}

func isXMLNameStop(b byte) bool {
	return isXMLSpace(b) || b == '=' || b == '>' || b == '<' || b == '/' || b == '?' || b == '"' || b == '\''
}

func scanXMLEntity(line string, start int) int {
	i := start + 1
	if i >= len(line) {
		return start
	}
	if line[i] == '#' {
		i++
		if i < len(line) && (line[i] == 'x' || line[i] == 'X') {
			i++
			digits := i
			for i < len(line) && isHexDigit(line[i]) {
				i++
			}
			if i > digits && i < len(line) && line[i] == ';' {
				return i + 1
			}
			return start
		}
		digits := i
		for i < len(line) && line[i] >= '0' && line[i] <= '9' {
			i++
		}
		if i > digits && i < len(line) && line[i] == ';' {
			return i + 1
		}
		return start
	}
	for i < len(line) && !isXMLSpace(line[i]) && line[i] != ';' && line[i] != '<' && line[i] != '&' {
		i++
	}
	if i > start+1 && i < len(line) && line[i] == ';' {
		return i + 1
	}
	return start
}

func isHexDigit(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F'
}
