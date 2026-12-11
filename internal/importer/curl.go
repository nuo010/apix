package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
)

// Curl parses one curl command, without running a shell, expanding environment
// variables, or opening files. Unsupported options are errors rather than being
// silently reinterpreted as URLs.
func Curl(cmd string) (model.Request, error) {
	return (&conversion{}).curl(cmd)
}

func (c *conversion) curl(cmd string) (model.Request, error) {
	// A copied chat message often has prose on the lines around the command.
	if cleaned, ok := extractCurl(cmd); ok {
		cmd = cleaned
	}
	if repaired, ok := dropAccidentalURLQuote(cmd); ok {
		trial := &conversion{}
		if r, err := trial.curlCommand(repaired); err == nil {
			c.warnings = trial.warnings
			return r, nil
		}
	}
	return c.curlCommand(cmd)
}

// dropAccidentalURLQuote repairs a copied command whose URL was opened with
// one extra quote, as in --url ”https://host/path'. A balanced ”url” is
// left alone because that is an empty string joined to the URL.
func dropAccidentalURLQuote(cmd string) (string, bool) {
	for _, prefix := range []string{"''https://", "''http://"} {
		at := 0
		for {
			rel := strings.Index(cmd[at:], prefix)
			if rel < 0 {
				break
			}
			i := at + rel
			if i > 0 {
				prev := rune(cmd[i-1])
				if !unicode.IsSpace(prev) && prev != '=' {
					at = i + len(prefix)
					continue
				}
			}
			rest := cmd[i+len(prefix):]
			q := strings.IndexByte(rest, '\'')
			if q < 0 {
				break
			}
			end := i + len(prefix) + q
			if end+1 < len(cmd) && cmd[end+1] == '\'' {
				at = end + 2
				continue
			}
			if end+1 == len(cmd) || unicode.IsSpace(rune(cmd[end+1])) || cmd[end+1] == '\\' {
				return cmd[:i] + cmd[i+1:], true
			}
			at = end + 1
		}
	}
	return "", false
}

func (c *conversion) curlCommand(cmd string) (model.Request, error) {
	r := model.NewRequest(storage.NewID())
	words, err := shellWords(strings.TrimSpace(strings.TrimPrefix(cmd, "\ufeff")))
	if err != nil {
		return r, err
	}
	if len(words) == 0 || !isCurl(words[0]) {
		return r, errors.New("expected a curl command")
	}
	var target, explicitMethod string
	var data []string
	var binaryPath string
	var hasData, get, head, digest, positional, compressed bool
	for i := 1; i < len(words); i++ {
		arg := words[i]
		if arg == "--" && !positional {
			positional = true
			continue
		}
		if positional || !strings.HasPrefix(arg, "-") || arg == "-" {
			if target != "" {
				return r, errors.New("only one curl URL can be imported")
			}
			target = arg
			continue
		}
		option, inline, attached := arg, "", false
		if strings.HasPrefix(arg, "--") {
			option, inline, attached = strings.Cut(arg, "=")
		} else if len(arg) > 2 {
			if strings.ContainsAny(arg[1:2], "XHdFuAeb") {
				option, inline, attached = arg[:2], arg[2:], true
			} else {
				// Curl commonly combines switches, e.g. -sSILk.
				for _, flag := range arg[1:] {
					switch flag {
					case 'G':
						get = true
					case 'I':
						head = true
					case 'k':
						r.Options.VerifyTLS = model.ToggleOff
					case 'L':
						r.Options.FollowRedirects = model.ToggleOn
					case 's', 'S', 'v', 'i':
					default:
						return r, fmt.Errorf("unsupported curl option -%c", flag)
					}
				}
				continue
			}
		}
		switch option {
		case "-G", "--get":
			get = true
			continue
		case "-I", "--head":
			head = true
			continue
		case "--digest":
			digest = true
			continue
		case "-k", "--insecure":
			r.Options.VerifyTLS = model.ToggleOff
			continue
		case "-L", "--location":
			r.Options.FollowRedirects = model.ToggleOn
			continue
		case "--compressed":
			compressed = true
			continue
		case "-s", "--silent", "-S", "--show-error", "-v", "--verbose", "-i", "--include", "--globoff", "-g":
			continue
		case "-X", "--request", "--url", "-H", "--header", "-d", "--data", "--data-raw", "--data-binary", "--data-ascii", "--data-urlencode", "-F", "--form", "-u", "--user", "-A", "--user-agent", "-e", "--referer", "-b", "--cookie":
		default:
			return r, fmt.Errorf("unsupported curl option %s", option)
		}
		value := inline
		if !attached {
			if i+1 >= len(words) {
				return r, fmt.Errorf("curl option %s requires a value", option)
			}
			i++
			value = words[i]
		}
		switch option {
		case "-X", "--request":
			if value == "" {
				return r, errors.New("curl request method is empty")
			}
			explicitMethod = strings.ToUpper(value)
		case "--url":
			if target != "" {
				return r, errors.New("only one curl URL can be imported")
			}
			target = value
		case "-H", "--header":
			if row, ok := headerRow(value); ok {
				r.Headers = append(r.Headers, row)
			} else {
				return r, errors.New("curl header requires a name and colon")
			}
		case "-u", "--user":
			r.Auth.Type = model.AuthBasic
			r.Auth.Username, r.Auth.Password, _ = strings.Cut(value, ":")
		case "-A", "--user-agent":
			r.Headers = append(r.Headers, model.KV{Key: "User-Agent", Value: value})
		case "-e", "--referer":
			r.Headers = append(r.Headers, model.KV{Key: "Referer", Value: value})
		case "-b", "--cookie":
			r.Headers = append(r.Headers, model.KV{Key: "Cookie", Value: value})
		case "-F", "--form":
			key, fieldValue, ok := strings.Cut(value, "=")
			if !ok {
				return r, errors.New("curl form requires name=value")
			}
			field := model.FormField{Key: key, Value: fieldValue}
			if strings.HasPrefix(fieldValue, "@") {
				field.File = true
				field.Value, _, _ = strings.Cut(strings.TrimPrefix(fieldValue, "@"), ";")
				field.Value = strings.Trim(field.Value, "\"")
			}
			r.Body.Form = append(r.Body.Form, field)
		default:
			hasData = true
			if option == "--data-urlencode" {
				if key, val, ok := strings.Cut(value, "="); ok {
					value = key + "=" + url.QueryEscape(val)
				} else if strings.Contains(value, "@") {
					return r, errors.New("curl --data-urlencode from a file is unsupported")
				} else {
					value = url.QueryEscape(value)
				}
			} else if option != "--data-raw" && strings.HasPrefix(value, "@") {
				binaryPath = strings.TrimPrefix(value, "@")
				if binaryPath == "" || binaryPath == "-" {
					return r, errors.New("curl file data requires a local file path")
				}
			}
			data = append(data, value)
		}
	}
	if strings.TrimSpace(target) == "" {
		return r, errors.New("curl URL is missing")
	}
	r.URL = target
	if len(r.Body.Form) > 0 && hasData {
		return r, errors.New("curl form and data options cannot be combined")
	}
	if get {
		if binaryPath != "" || len(r.Body.Form) > 0 {
			return r, errors.New("curl --get cannot import file or multipart data")
		}
		if hasData {
			base, fragment, hasFragment := strings.Cut(r.URL, "#")
			sep := "?"
			if strings.Contains(base, "?") {
				sep = "&"
				if strings.HasSuffix(base, "?") {
					sep = ""
				}
			}
			r.URL = base + sep + strings.Join(data, "&")
			if hasFragment {
				r.URL += "#" + fragment
			}
		}
	} else if len(r.Body.Form) > 0 {
		r.Body.Mode = model.BodyFormData
		r.Method = model.MethodPost
	} else if hasData {
		r.Method = model.MethodPost
		text := strings.Join(data, "&")
		switch {
		case binaryPath != "":
			if len(data) != 1 {
				return r, errors.New("curl file data requires one local file path")
			}
			r.Body.Mode, r.Body.FilePath = model.BodyBinary, binaryPath
		case json.Valid([]byte(text)):
			r.Body.Mode, r.Body.Text = model.BodyJSON, text
		case looksURLEncoded(text):
			r.Body.Mode, r.Body.URLEncoded = model.BodyURLEncoded, queryRows(text)
		default:
			r.Body.Mode, r.Body.Text = model.BodyRaw, text
		}
	}
	_, r.Params = splitURL(r.URL)
	// Encoded variable tokens are literal in the URL, not expandable table rows.
	r.Params = slices.DeleteFunc(r.Params, func(row model.KV) bool { return strings.Contains(row.Key, "{{") || strings.Contains(row.Value, "{{") })
	if digest {
		// curl defaults -u to Basic; --digest switches the same credentials to a
		// challenge-response exchange performed at send time.
		r.Auth.Type = model.AuthDigest
	}
	if head {
		r.Method = model.MethodHead
	}
	if explicitMethod != "" {
		r.Method = model.Method(explicitMethod)
	}
	for _, header := range r.Headers {
		if strings.EqualFold(header.Key, "Content-Type") && r.Body.Mode == model.BodyRaw {
			r.Body.ContentType = header.Value
		}
	}
	if compressed && (r.Method == model.MethodHead || slices.ContainsFunc(r.Headers, func(header model.KV) bool {
		return strings.EqualFold(header.Key, "Accept-Encoding") ||
			(strings.EqualFold(header.Key, "Range") && header.Value != "")
	})) {
		c.warn("transport_flags_ignored", "$")
	}
	return r, nil
}

func headerRow(value string) (model.KV, bool) {
	key, val, ok := strings.Cut(value, ":")
	if !ok && strings.HasSuffix(value, ";") {
		key, val, ok = strings.TrimSuffix(value, ";"), "", true
	}
	key = strings.TrimSpace(key)
	return model.KV{Key: key, Value: strings.TrimSpace(val)}, ok && key != ""
}

func looksURLEncoded(text string) bool {
	if text == "" {
		return false
	}
	for _, part := range strings.Split(text, "&") {
		key, _, ok := strings.Cut(part, "=")
		if !ok || key == "" || strings.ContainsAny(key, " \r\n\t") {
			return false
		}
	}
	return true
}

// ExtractCurl returns the curl command inside text. Copied chat messages keep
// the surrounding sentences; those lines are not part of the command.
func ExtractCurl(text string) (string, bool) {
	return extractCurl(text)
}

func extractCurl(input string) (string, bool) {
	if len(input) > MaxInputBytes {
		return "", false
	}
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || trimmed[0] == '{' || trimmed[0] == '[' {
		return "", false
	}
	for i, at := range curlStarts(input) {
		if i == 8 {
			break
		}
		if cmd, ok := shrinkCurlBlock(curlBlock(input[at:])); ok {
			return cmd, true
		}
	}
	return "", false
}

func curlStarts(s string) []int {
	lower := strings.ToLower(s)
	var at []int
	for from := 0; from < len(lower); {
		rel := strings.Index(lower[from:], "curl")
		if rel < 0 {
			break
		}
		i := from + rel
		end := i + len("curl")
		if strings.HasPrefix(lower[end:], ".exe") {
			end += len(".exe")
		}
		if curlWordEdge(s, i, end) {
			at = append(at, i)
		}
		from = end
	}
	return at
}

func curlWordEdge(s string, start, end int) bool {
	if start > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:start])
		if size > 0 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') {
			return false
		}
	}
	if end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		if size > 0 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') {
			return false
		}
	}
	return true
}

// curlBlock keeps the command that starts at s and the lines joined to it with
// a backslash or cmd caret. The next paragraph is someone else's message.
func curlBlock(s string) string {
	quote := byte(0)
	end := len(s)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote == '\'' {
			if ch == '\'' {
				quote = 0
			}
			continue
		}
		if quote == '"' {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == '"' {
				quote = 0
			}
			continue
		}
		if ch == '\\' || ch == '^' {
			j := i + 1
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			if j < len(s) && (s[j] == '\n' || s[j] == '\r') {
				i = j
				if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
					i++
				}
				continue
			}
			if ch == '\\' && i+1 < len(s) {
				i++
			}
			continue
		}
		if ch == '\n' || ch == '\r' {
			end = i
			break
		}
		if ch == '$' && i+1 < len(s) && s[i+1] == '\'' {
			quote = '\''
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
		}
	}
	return strings.TrimSpace(s[:end])
}

func shrinkCurlBlock(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if curlCommandUseful(s) {
		return s, true
	}
	// Keep a copied command that only needs the extra-quote repair. Dropping
	// tokens here would discard the rest of that command.
	if repaired, ok := dropAccidentalURLQuote(s); ok && curlCommandUseful(repaired) {
		return s, true
	}
	for range 32 {
		_, err := (&conversion{}).curlCommand(s)
		if err != nil && strings.Contains(err.Error(), "shell operators") {
			return "", false
		}
		cut := lastUnquotedSpace(s)
		if cut < 0 {
			return "", false
		}
		trailing := strings.TrimSpace(s[cut:])
		head := strings.TrimSpace(s[:cut])
		if trailing == "" || !droppableCurlProse(head, trailing) {
			return "", false
		}
		s = head
		if curlCommandUseful(s) {
			return s, true
		}
	}
	return "", false
}

func curlCommandUseful(s string) bool {
	r, err := (&conversion{}).curlCommand(s)
	if err != nil {
		return false
	}
	return strings.Contains(r.URL, "://") || strings.Contains(r.URL, "{{")
}

func droppableCurlProse(head, trailing string) bool {
	if strings.HasPrefix(trailing, "-") || strings.Contains(trailing, "://") || !hasProseRune(trailing) {
		return false
	}
	return !curlOptionTakesValue(lastUnquotedWord(head))
}

func hasProseRune(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return true
		}
	}
	return false
}

func lastUnquotedWord(s string) string {
	cut := lastUnquotedSpace(s)
	if cut < 0 {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(s[cut:])
}

func lastUnquotedSpace(s string) int {
	quote := byte(0)
	last := -1
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote == '\'' {
			if ch == '\'' {
				quote = 0
			}
			continue
		}
		if quote == '"' {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == '"' {
				quote = 0
			}
			continue
		}
		if ch == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if ch == '$' && i+1 < len(s) && s[i+1] == '\'' {
			quote = '\''
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			last = i
		}
	}
	return last
}

func curlOptionTakesValue(word string) bool {
	if word == "" || !strings.HasPrefix(word, "-") || strings.Contains(word, "=") {
		return false
	}
	if !strings.HasPrefix(word, "--") && len(word) > 2 {
		return false
	}
	switch word {
	case "-X", "--request", "--url", "-H", "--header", "-d", "--data", "--data-raw", "--data-binary", "--data-ascii", "--data-urlencode", "-F", "--form", "-u", "--user", "-A", "--user-agent", "-e", "--referer", "--referrer", "-b", "--cookie":
		return true
	default:
		return false
	}
}

// shellWords supports bash quoting (including ANSI-C strings emitted by some
// browsers) and cmd caret escaping. It only tokenizes: substitutions are literal.
func shellWords(input string) ([]string, error) {
	cmdMode := false
	var probeQuote byte
	for i := 0; i < len(input); i++ {
		ch := input[i]
		if ch == '\\' && probeQuote != '\'' && i+1 < len(input) {
			i++
			continue
		}
		if ch == '^' && probeQuote != '\'' && i+1 < len(input) && strings.ContainsRune(" \t\r\n&|<>()^\"\\%{}", rune(input[i+1])) {
			cmdMode = true
			break
		}
		if ch == probeQuote {
			probeQuote = 0
		} else if probeQuote == 0 && (ch == '\'' || ch == '"') {
			probeQuote = ch
		}
	}
	var words []string
	var word strings.Builder
	var quote byte
	var active, ansi, caretQuote bool
	flush := func() {
		if active {
			words = append(words, word.String())
			word.Reset()
			active = false
		}
	}
	for i := 0; i < len(input); i++ {
		ch := input[i]
		// Chrome's cmd export escapes a quote for both cmd and the Windows
		// argument decoder: ^\^". The resulting argument contains one quote.
		if cmdMode && ch == '^' && i+3 < len(input) && input[i+1:i+4] == "\\^\"" {
			word.WriteByte('"')
			active = true
			i += 3
			continue
		}
		// Chrome's current cmd copy wraps each value in ^"..."^. A caret-quote
		// outside a normal quote starts that string; the matching caret-quote
		// ends it. Inside a normal "...", ^" is still one literal quote.
		if cmdMode && ch == '^' && i+1 < len(input) && input[i+1] == '"' {
			i++
			if quote == 0 {
				quote, caretQuote, active = '"', true, true
			} else if quote == '"' && caretQuote {
				quote, caretQuote = 0, false
			} else {
				word.WriteByte('"')
				active = true
			}
			continue
		}
		if cmdMode && ch == '^' && i+1 < len(input) {
			i++
			if input[i] == '\r' && i+1 < len(input) && input[i+1] == '\n' {
				i++
				continue
			}
			if input[i] == '\n' {
				continue
			}
			word.WriteByte(input[i])
			active = true
			continue
		}
		if quote == '\'' {
			if ch == '\'' {
				quote, ansi = 0, false
			} else if ansi && ch == '\\' {
				decoded, _, tail, err := strconv.UnquoteChar(input[i:], '\'')
				if err != nil {
					return nil, errors.New("invalid escape in curl ANSI-C string")
				}
				word.WriteRune(decoded)
				i = len(input) - len(tail) - 1
			} else {
				word.WriteByte(ch)
			}
			continue
		}
		if !cmdMode && ch == '\\' {
			if i+1 == len(input) {
				return nil, errors.New("unfinished curl backslash escape")
			}
			next := input[i+1]
			if next == '\r' && i+2 < len(input) && input[i+2] == '\n' {
				i += 2
				continue
			}
			if next == '\n' {
				i++
				continue
			}
			if quote == 0 || strings.ContainsRune("\\\"$`", rune(next)) {
				i++
				word.WriteByte(next)
			} else {
				word.WriteByte(ch)
			}
			active = true
			continue
		}
		if cmdMode && ch == '\\' && quote == '"' && i+1 < len(input) && input[i+1] == '"' {
			i++
			word.WriteByte('"')
			continue
		}
		if quote == '"' {
			if ch == '"' {
				quote, caretQuote = 0, false
			} else {
				word.WriteByte(ch)
			}
			continue
		}
		if ch == '$' && !cmdMode && i+1 < len(input) && input[i+1] == '\'' {
			i++
			quote, ansi, active = '\'', true, true
		} else if ch == '"' || ch == '\'' && !cmdMode {
			quote, active = ch, true
		} else if unicode.IsSpace(rune(ch)) {
			flush()
		} else if strings.ContainsRune(";|<>", rune(ch)) {
			return nil, errors.New("expected one curl command without shell operators")
		} else {
			word.WriteByte(ch)
			active = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unclosed quote in curl command")
	}
	if cmdMode && strings.HasSuffix(input, "^") {
		return nil, errors.New("unfinished curl caret escape")
	}
	flush()
	return words, nil
}
