package format

import (
	"encoding/base64"
	"strings"
)

// HexDump renders body as 16-byte rows: offset, hex bytes, and printable ASCII.
func HexDump(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	var b strings.Builder
	for off := 0; off < len(body); off += 16 {
		if off > 0 {
			b.WriteByte('\n')
		}
		end := off + 16
		if end > len(body) {
			end = len(body)
		}
		b.WriteString(hex8(off))
		b.WriteString("  ")
		for i := off; i < off+16; i++ {
			if i == off+8 {
				b.WriteByte(' ')
			}
			if i < end {
				b.WriteByte(hexDigits[body[i]>>4])
				b.WriteByte(hexDigits[body[i]&0x0f])
				b.WriteByte(' ')
			} else {
				b.WriteString("   ")
			}
		}
		b.WriteByte(' ')
		for i := off; i < end; i++ {
			c := body[i]
			if c < 0x20 || c > 0x7e {
				c = '.'
			}
			b.WriteByte(c)
		}
	}
	return b.String()
}

const hexDigits = "0123456789abcdef"

func hex8(n int) string {
	var buf [8]byte
	for i := 7; i >= 0; i-- {
		buf[i] = hexDigits[n&0x0f]
		n >>= 4
	}
	return string(buf[:])
}

// Base64Text encodes body and wraps the result at 76 columns.
func Base64Text(body []byte) string {
	encoded := base64.StdEncoding.EncodeToString(body)
	if len(encoded) <= 76 {
		return encoded
	}
	var b strings.Builder
	for i := 0; i < len(encoded); i += 76 {
		if i > 0 {
			b.WriteByte('\n')
		}
		end := i + 76
		if end > len(encoded) {
			end = len(encoded)
		}
		b.WriteString(encoded[i:end])
	}
	return b.String()
}

// TokenizeHTML highlights comments, tag names, and quoted attribute values.
func TokenizeHTML(value string) [][]Token {
	lines := strings.Split(value, "\n")
	out := make([][]Token, len(lines))
	comment := false
	for n, line := range lines {
		i := 0
		if comment {
			if end := strings.Index(line, "-->"); end >= 0 {
				out[n] = append(out[n], Token{End: end + 3, Kind: Comment})
				comment = false
				i = end + 3
			} else {
				out[n] = append(out[n], Token{End: len(line), Kind: Comment})
				continue
			}
		}
		for i < len(line) {
			if strings.HasPrefix(line[i:], "<!--") {
				rest := line[i+4:]
				end := strings.Index(rest, "-->")
				if end < 0 {
					out[n] = append(out[n], Token{Start: i, End: len(line), Kind: Comment})
					comment = true
					break
				}
				out[n] = append(out[n], Token{Start: i, End: i + 4 + end + 3, Kind: Comment})
				i += 4 + end + 3
				continue
			}
			if line[i] != '<' {
				i++
				continue
			}
			out[n] = append(out[n], Token{Start: i, End: i + 1, Kind: Punctuation})
			i++
			name := i
			if i < len(line) && (line[i] == '/' || line[i] == '!') {
				i++
				name = i
			}
			for i < len(line) && line[i] != '>' && line[i] != ' ' && line[i] != '\t' && line[i] != '/' {
				i++
			}
			if i > name {
				out[n] = append(out[n], Token{Start: name, End: i, Kind: Key})
			}
			for i < len(line) && line[i] != '>' {
				if line[i] == '"' || line[i] == '\'' {
					quote := line[i]
					start := i
					i++
					for i < len(line) && line[i] != quote {
						i++
					}
					if i < len(line) {
						i++
					}
					out[n] = append(out[n], Token{Start: start, End: i, Kind: String})
					continue
				}
				i++
			}
			if i < len(line) && line[i] == '>' {
				out[n] = append(out[n], Token{Start: i, End: i + 1, Kind: Punctuation})
				i++
			}
		}
	}
	return out
}

// TokenizeYAML highlights comments, keys, quoted strings, numbers, and booleans.
func TokenizeYAML(value string) [][]Token {
	lines := strings.Split(value, "\n")
	out := make([][]Token, len(lines))
	for n, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "---") || strings.HasPrefix(trimmed, "...") {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			start := strings.IndexByte(line, '#')
			out[n] = append(out[n], Token{Start: start, End: len(line), Kind: Comment})
			continue
		}
		i := 0
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		if i < len(line) && line[i] != '-' && line[i] != '"' && line[i] != '\'' && line[i] != '#' && line[i] != '{' && line[i] != '[' {
			keyEnd := i
			for keyEnd < len(line) && line[keyEnd] != ':' && line[keyEnd] != '#' {
				keyEnd++
			}
			if keyEnd < len(line) && line[keyEnd] == ':' && keyEnd > i {
				out[n] = append(out[n], Token{Start: i, End: keyEnd, Kind: Key})
				out[n] = append(out[n], Token{Start: keyEnd, End: keyEnd + 1, Kind: Punctuation})
				i = keyEnd + 1
			}
		}
		for i < len(line) {
			if line[i] == '#' {
				out[n] = append(out[n], Token{Start: i, End: len(line), Kind: Comment})
				break
			}
			if line[i] == '"' || line[i] == '\'' {
				quote := line[i]
				start := i
				i++
				for i < len(line) && line[i] != quote {
					if line[i] == '\\' && quote == '"' && i+1 < len(line) {
						i += 2
						continue
					}
					i++
				}
				if i < len(line) {
					i++
				}
				out[n] = append(out[n], Token{Start: start, End: i, Kind: String})
				continue
			}
			if isWordByte(line[i]) || line[i] >= '0' && line[i] <= '9' || line[i] == '-' {
				start := i
				i++
				for i < len(line) && (isWordByte(line[i]) || line[i] >= '0' && line[i] <= '9' || line[i] == '.' || line[i] == '-') {
					i++
				}
				word := line[start:i]
				switch word {
				case "true", "false", "null", "yes", "no", "~":
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Literal})
				default:
					if word != "" && word != "-" && (word[0] >= '0' && word[0] <= '9' || word[0] == '-') {
						out[n] = append(out[n], Token{Start: start, End: i, Kind: Number})
					}
				}
				continue
			}
			i++
		}
	}
	return out
}

// TokenizeJavaScript highlights keywords, comments, and quoted text.
func TokenizeJavaScript(value string) [][]Token {
	return tokenizeCode(value, javaScriptSnippetWords, "//")
}

// TokenizeMarkdown highlights headings, fenced code, and inline code.
func TokenizeMarkdown(value string) [][]Token {
	lines := strings.Split(value, "\n")
	out := make([][]Token, len(lines))
	fence := false
	for n, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			out[n] = append(out[n], Token{End: len(line), Kind: Comment})
			fence = !fence
			continue
		}
		if fence {
			out[n] = append(out[n], Token{End: len(line), Kind: String})
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			out[n] = append(out[n], Token{Start: strings.IndexByte(line, '#'), End: len(line), Kind: Literal})
			continue
		}
		for i := 0; i < len(line); i++ {
			if line[i] != '`' {
				continue
			}
			end := strings.IndexByte(line[i+1:], '`')
			if end < 0 {
				break
			}
			out[n] = append(out[n], Token{Start: i, End: i + 1 + end + 1, Kind: String})
			i += 1 + end
		}
	}
	return out
}
