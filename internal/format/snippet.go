package format

import "strings"

// TokenizeSnippet highlights a generated request snippet. Flags and language
// keywords are literals, quoted text is a string, and a JSON body keeps its
// own key and value colors.
func TokenizeSnippet(lang, source string) [][]Token {
	switch lang {
	case "Go":
		return tokenizeCode(source, goSnippetWords, "//")
	case "Python":
		return tokenizeCode(source, pythonSnippetWords, "#")
	case "JavaScript":
		return tokenizeCode(source, javaScriptSnippetWords, "//")
	default:
		return tokenizeCurl(source)
	}
}

func tokenizeCurl(source string) [][]Token {
	lines := strings.Split(source, "\n")
	out := make([][]Token, len(lines))
	var quote byte
	jsonBody := false
	for n, line := range lines {
		i := 0
		if quote != 0 {
			end := strings.IndexByte(line, quote)
			segment := line
			if end >= 0 {
				segment = line[:end]
			}
			highlightCurlBody(out, n, 0, segment, jsonBody)
			if end < 0 {
				continue
			}
			out[n] = append(out[n], Token{Start: end, End: end + 1, Kind: String})
			quote, jsonBody = 0, false
			i = end + 1
		}
		for i < len(line) {
			start := i
			switch line[i] {
			case ' ', '\t', '\r', '\\':
				i++
			case '\'', '"':
				quote = line[i]
				out[n] = append(out[n], Token{Start: start, End: start + 1, Kind: String})
				i++
				end := strings.IndexByte(line[i:], quote)
				segment := line[i:]
				if end >= 0 {
					segment = line[i : i+end]
				}
				trimmed := strings.TrimSpace(segment)
				jsonBody = trimmed != "" && (trimmed[0] == '{' || trimmed[0] == '[')
				highlightCurlBody(out, n, i, segment, jsonBody)
				if end < 0 {
					i = len(line)
					continue
				}
				i += end
				out[n] = append(out[n], Token{Start: i, End: i + 1, Kind: String})
				quote, jsonBody = 0, false
				i++
			default:
				if line[i] == '-' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
					i++
					for i < len(line) && line[i] != ' ' && line[i] != '\t' && line[i] != '\'' && line[i] != '"' {
						i++
					}
					out[n] = append(out[n], Token{Start: start, End: i, Kind: Literal})
					continue
				}
				i++
			}
		}
	}
	return out
}

func highlightCurlBody(out [][]Token, line, offset int, body string, jsonBody bool) {
	if body == "" {
		return
	}
	if !jsonBody {
		out[line] = append(out[line], Token{Start: offset, End: offset + len(body), Kind: String})
		return
	}
	for _, token := range TokenizeJSONDraft(body)[0] {
		if token.Kind == Plain {
			continue
		}
		token.Start += offset
		token.End += offset
		out[line] = append(out[line], token)
	}
}

func tokenizeCode(source string, words map[string]struct{}, comment string) [][]Token {
	lines := strings.Split(source, "\n")
	out := make([][]Token, len(lines))
	for n, line := range lines {
		for i := 0; i < len(line); {
			if strings.HasPrefix(line[i:], comment) {
				out[n] = append(out[n], Token{Start: i, End: len(line), Kind: Comment})
				break
			}
			switch line[i] {
			case ' ', '\t', '\r':
				i++
			case '\'', '"', '`':
				quote := line[i]
				start := i
				i++
				for i < len(line) {
					if line[i] == '\\' && quote != '`' && i+1 < len(line) {
						i += 2
						continue
					}
					if line[i] == quote {
						i++
						break
					}
					i++
				}
				out[n] = append(out[n], Token{Start: start, End: i, Kind: String})
			default:
				if isWordByte(line[i]) {
					start := i
					i++
					for i < len(line) && (isWordByte(line[i]) || line[i] >= '0' && line[i] <= '9') {
						i++
					}
					if _, ok := words[line[start:i]]; ok {
						out[n] = append(out[n], Token{Start: start, End: i, Kind: Literal})
					}
					continue
				}
				i++
			}
		}
	}
	return out
}

func isWordByte(b byte) bool {
	return b == '_' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

func snippetWordSet(words ...string) map[string]struct{} {
	out := make(map[string]struct{}, len(words))
	for _, word := range words {
		out[word] = struct{}{}
	}
	return out
}

var goSnippetWords = snippetWordSet(
	"break", "case", "chan", "const", "continue", "default", "defer", "else",
	"fallthrough", "for", "func", "go", "goto", "if", "import", "interface",
	"map", "package", "range", "return", "select", "struct", "switch", "type", "var",
)

var pythonSnippetWords = snippetWordSet(
	"and", "as", "assert", "async", "await", "break", "class", "continue", "def",
	"del", "elif", "else", "except", "False", "finally", "for", "from", "global",
	"if", "import", "in", "is", "lambda", "None", "nonlocal", "not", "or", "pass",
	"raise", "return", "True", "try", "while", "with", "yield",
)

var javaScriptSnippetWords = snippetWordSet(
	"async", "await", "break", "case", "catch", "class", "const", "continue",
	"debugger", "default", "delete", "do", "else", "export", "extends", "false",
	"finally", "for", "function", "if", "import", "in", "instanceof", "let", "new",
	"null", "return", "static", "super", "switch", "this", "throw", "true", "try",
	"typeof", "var", "void", "while", "with", "yield",
)
