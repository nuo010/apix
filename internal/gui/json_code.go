package gui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// Offsets always refer to the original UTF-8 source, never a folded replacement.
type jsonCodeState struct {
	source     string
	lineStarts []int
	containers []jsonCodeContainer // opening order, including single-line/draft containers
	regions    []jsonCodeRegion    // complete, multiline, unique header lines
	tokens     []jsonCodeToken
}

type jsonCodeContainer struct {
	Start, End       int // byte offsets; End == 0 means no reliable closing delimiter
	Header, LastLine int // zero-based logical lines
	Kind             string
}

type jsonCodeRegion struct {
	jsonCodeContainer
	collapsed bool
	root      bool
}

type jsonCodeToken struct {
	start, end int       // hit range, including quotes
	span       text.Span // selected range, excluding nonempty string quotes
}

func (s *jsonCodeState) update(source string) {
	if s.source == source && s.lineStarts != nil {
		return
	}
	s.source = source
	s.lineStarts = append(s.lineStarts[:0], 0)
	s.containers = s.containers[:0]
	s.regions = s.regions[:0]
	s.tokens = s.tokens[:0]
	var stack []int
	firstValue := -1
	for i := 0; i < len(source); {
		b := source[i]
		if b == '\n' {
			s.lineStarts = append(s.lineStarts, i+1)
			i++
			continue
		}
		if b == ' ' || b == '\t' || b == '\r' {
			i++
			continue
		}
		if firstValue < 0 {
			firstValue = i
		}
		switch b {
		case '"':
			start := i
			i++
			escaped, closed := false, false
			for i < len(source) {
				ch := source[i]
				i++
				if ch == '\n' {
					s.lineStarts = append(s.lineStarts, i)
				}
				if escaped {
					escaped = false
				} else if ch == '\\' {
					escaped = true
				} else if ch == '"' {
					closed = true
					break
				}
			}
			if closed {
				span := text.Span{Start: start, End: i}
				if i-start > 2 {
					span.Start++
					span.End--
				}
				s.tokens = append(s.tokens, jsonCodeToken{start: start, end: i, span: span})
			}
		case '{', '[':
			kind := "{}"
			if b == '[' {
				kind = "[]"
			}
			stack = append(stack, len(s.containers))
			s.containers = append(s.containers, jsonCodeContainer{Start: i, Header: len(s.lineStarts) - 1, Kind: kind})
			i++
		case '}', ']':
			if len(stack) > 0 {
				container := &s.containers[stack[len(stack)-1]]
				if container.Kind[1] == b {
					container.End, container.LastLine = i+1, len(s.lineStarts)-1
					stack = stack[:len(stack)-1]
				} else {
					// Do not pair across a mismatched delimiter.
					stack = stack[:0]
				}
			}
			i++
		case ':', ',':
			i++
		default:
			start := i
			for i < len(source) && !jsonCodeDelimiter(source[i]) {
				i++
			}
			atom := source[start:i]
			if atom == "true" || atom == "false" || atom == "null" || jsonCodeNumber(atom) {
				s.tokens = append(s.tokens, jsonCodeToken{start: start, end: i, span: text.Span{Start: start, End: i}})
			}
		}
	}
	// Opening order chooses the outermost reliable pair for each header.
	lastHeader := -1
	for _, container := range s.containers {
		if container.End == 0 || container.LastLine <= container.Header || container.Header == lastHeader {
			continue
		}
		s.regions = append(s.regions, jsonCodeRegion{jsonCodeContainer: container, root: container.Start == firstValue})
		lastHeader = container.Header
	}
}

func (s *jsonCodeState) decorate(snapshot *components.CodeEditorSnapshot, input *ui.Handlers, foldLabel, unfoldLabel string) {
	snapshot.FoldGutter = s.hasRegions()
	snapshot.FoldMarkers = snapshot.FoldMarkers[:0]
	snapshot.FoldedLines = snapshot.FoldedLines[:0]
	lastHidden := -1
	for i, region := range s.regions {
		pattern := foldLabel
		if region.collapsed {
			pattern = unfoldLabel
		}
		var id gfx.ID
		if input != nil {
			id = input.Parts().At(i + 2) // parts 0 and 1 belong to scrollbars
		}
		snapshot.FoldMarkers = append(snapshot.FoldMarkers, components.CodeEditorFoldMarker{
			Line: region.Header, ID: id, Collapsed: region.collapsed,
			Label: fmt.Sprintf(pattern, region.Kind, region.Header+1),
		})
		if region.collapsed && region.Header > lastHidden {
			snapshot.FoldedLines = append(snapshot.FoldedLines, components.CodeEditorFoldRange{
				Header: region.Header, LastLine: region.LastLine,
			})
			lastHidden = region.LastLine
		}
	}
}

// regionAt reports whether span is a foldable object or array, and if it is closed.
func (s *jsonCodeState) regionAt(span text.Span) (index int, collapsed, ok bool) {
	if span.End <= span.Start {
		return 0, false, false
	}
	for i := range s.regions {
		region := &s.regions[i]
		if region.Start == span.Start && region.End == span.End {
			return i, region.collapsed, true
		}
	}
	return 0, false, false
}

// setCollapsed opens or closes the foldable container covering span.
func (s *jsonCodeState) setCollapsed(span text.Span, collapsed bool) (offset int, ok bool) {
	index, current, found := s.regionAt(span)
	if !found || current == collapsed {
		return 0, false
	}
	region := &s.regions[index]
	region.collapsed = collapsed
	return region.Start, true
}

func (s *jsonCodeState) toggle(target gfx.ID, input *ui.Handlers) (offset int, ok bool) {
	if input == nil {
		return 0, false
	}
	index, matched := target.In(input.Parts())
	index -= 2
	if !matched || index < 0 || index >= len(s.regions) {
		return 0, false
	}
	region := &s.regions[index]
	region.collapsed = !region.collapsed
	return region.Start, true
}

func (s *jsonCodeState) toggleAll() {
	expand := s.hasCollapsed()
	for i := range s.regions {
		region := &s.regions[i]
		region.collapsed = !expand && (!region.root || len(s.regions) == 1)
	}
}

func (s *jsonCodeState) hasCollapsed() bool {
	for _, region := range s.regions {
		if region.collapsed {
			return true
		}
	}
	return false
}

func (s *jsonCodeState) hasRegions() bool { return len(s.regions) != 0 }

// A caret at EOF is allowed because the final closing line may be hidden.
func (s *jsonCodeState) reveal(offset int) {
	if offset < 0 || offset > len(s.source) {
		return
	}
	line := sort.Search(len(s.lineStarts), func(i int) bool { return s.lineStarts[i] > offset }) - 1
	for i := range s.regions {
		region := &s.regions[i]
		if region.Header >= line {
			break
		}
		if line <= region.LastLine {
			region.collapsed = false
		}
	}
}

func (s *jsonCodeState) selection(offset int) (text.Span, bool) {
	if offset < 0 || offset >= len(s.source) {
		return text.Span{}, false
	}
	// Single-line containers are selectable even without a fold header.
	if s.source[offset] == '{' || s.source[offset] == '[' {
		i := sort.Search(len(s.containers), func(i int) bool { return s.containers[i].Start >= offset })
		if i < len(s.containers) && s.containers[i].Start == offset && s.containers[i].End != 0 {
			return text.Span{Start: offset, End: s.containers[i].End}, true
		}
	}
	i := sort.Search(len(s.tokens), func(i int) bool { return s.tokens[i].start > offset }) - 1
	if i >= 0 && offset < s.tokens[i].end {
		return s.tokens[i].span, true
	}
	return text.Span{}, false
}

// jsonPick is what a right-click can copy at one byte of a JSON document.
type jsonPick struct {
	key, value, object, array             string
	keySpan, valueSpan, objectSpan        text.Span
	arraySpan                             text.Span
	hasKey, hasValue, hasObject, hasArray bool
}

// pick reports the key, value, owning object, or array under offset.
// A key and the value after its colon share one result. An array bracket
// copies that array, and a property whose value is an array does too.
func (s *jsonCodeState) pick(offset int) (jsonPick, bool) {
	if s == nil || offset < 0 || offset >= len(s.source) {
		return jsonPick{}, false
	}
	// A click in the blank area after a value still belongs to that value,
	// not to the surrounding object.
	offset = s.snapAfterValue(offset)
	// the brace under the pointer is the current object or array, not the
	// property whose value happens to contain it.
	if offset < len(s.source) && (s.source[offset] == '{' || s.source[offset] == '[') {
		for i := range s.containers {
			container := s.containers[i]
			if container.Start == offset && container.End != 0 {
				return s.pickOpened(container), true
			}
		}
	}
	bestLen := len(s.source) + 1
	var best jsonPick
	found := false
	for _, tok := range s.tokens {
		if tok.start >= len(s.source) || s.source[tok.start] != '"' {
			continue
		}
		colon := jsonSkipSpace(s.source, tok.end)
		if colon >= len(s.source) || s.source[colon] != ':' {
			continue
		}
		valueStart := jsonSkipSpace(s.source, colon+1)
		valueEnd, kind := s.valueEnd(valueStart)
		if valueEnd <= valueStart || offset < tok.start || offset >= valueEnd {
			continue
		}
		if span := valueEnd - tok.start; span >= bestLen {
			continue
		}
		key, err := jsonUnquote(s.source[tok.start:tok.end])
		if err != nil {
			continue
		}
		raw := s.source[valueStart:valueEnd]
		val := raw
		switch kind {
		case "string":
			if decoded, err := jsonUnquote(raw); err == nil {
				val = decoded
			}
		case "{}", "[]":
			val = jsonAlignCopy(raw)
		}
		pick := jsonPick{
			key: key, value: val, hasKey: true, hasValue: true,
			keySpan:   text.Span{Start: tok.start, End: tok.end},
			valueSpan: text.Span{Start: valueStart, End: valueEnd},
		}
		if span, obj, ok := s.enclosingSpan(tok.start, "{}"); ok {
			pick.object, pick.objectSpan, pick.hasObject = jsonAlignCopy(obj), span, true
		}
		if kind == "[]" {
			pick.array, pick.arraySpan, pick.hasArray = val, pick.valueSpan, true
		}
		best, bestLen, found = pick, valueEnd-tok.start, true
	}
	if found {
		return best, true
	}
	for _, tok := range s.tokens {
		if offset < tok.start || offset >= tok.end {
			continue
		}
		if colon := jsonSkipSpace(s.source, tok.end); colon < len(s.source) && s.source[colon] == ':' && s.source[tok.start] == '"' {
			continue
		}
		raw := s.source[tok.start:tok.end]
		val := raw
		if s.source[tok.start] == '"' {
			if decoded, err := jsonUnquote(raw); err == nil {
				val = decoded
			}
		}
		pick := jsonPick{value: val, hasValue: true}
		if span, arr, ok := s.enclosingSpan(tok.start, "[]"); ok {
			pick.array, pick.arraySpan, pick.hasArray = jsonAlignCopy(arr), span, true
		}
		if span, obj, ok := s.enclosingSpan(tok.start, "{}"); ok {
			pick.object, pick.objectSpan, pick.hasObject = jsonAlignCopy(obj), span, true
		}
		return pick, true
	}
	container, ok := s.innermost(offset)
	if !ok {
		return jsonPick{}, false
	}
	span := text.Span{Start: container.Start, End: container.End}
	raw := jsonAlignCopy(s.source[container.Start:container.End])
	pick := jsonPick{}
	if container.Kind == "[]" {
		pick.array, pick.arraySpan, pick.hasArray = raw, span, true
	} else {
		pick.object, pick.objectSpan, pick.hasObject = raw, span, true
	}
	if key, ok := s.keyOfValue(container.Start); ok {
		pick.key, pick.hasKey = key, true
		pick.value, pick.valueSpan, pick.hasValue = raw, span, true
		if parentSpan, parent, ok := s.enclosingSpan(container.Start-1, "{}"); ok && parent != s.source[container.Start:container.End] {
			pick.object, pick.objectSpan, pick.hasObject = jsonAlignCopy(parent), parentSpan, true
		}
	}
	return pick, pick.hasKey || pick.hasValue || pick.hasObject || pick.hasArray
}

// pickOpened is the container whose opening brace is under the pointer.
// An object stays the current object. An array also reports the object around it.
func (s *jsonCodeState) pickOpened(container jsonCodeContainer) jsonPick {
	span := text.Span{Start: container.Start, End: container.End}
	raw := jsonAlignCopy(s.source[container.Start:container.End])
	pick := jsonPick{}
	if container.Kind == "[]" {
		pick.array, pick.arraySpan, pick.hasArray = raw, span, true
		if parentSpan, parent, ok := s.enclosingSpan(container.Start, "{}"); ok {
			pick.object, pick.objectSpan, pick.hasObject = jsonAlignCopy(parent), parentSpan, true
		}
	} else {
		pick.object, pick.objectSpan, pick.hasObject = raw, span, true
	}
	if key, ok := s.keyOfValue(container.Start); ok {
		pick.key, pick.hasKey = key, true
		pick.value, pick.valueSpan, pick.hasValue = raw, span, true
	}
	return pick
}

func (s *jsonCodeState) valueEnd(start int) (int, string) {
	if start >= len(s.source) {
		return start, ""
	}
	switch s.source[start] {
	case '"':
		for _, tok := range s.tokens {
			if tok.start == start {
				return tok.end, "string"
			}
		}
	case '{', '[':
		for i := range s.containers {
			container := &s.containers[i]
			if container.Start == start && container.End != 0 {
				return container.End, container.Kind
			}
		}
	default:
		for _, tok := range s.tokens {
			if tok.start == start {
				return tok.end, "atom"
			}
		}
	}
	return start, ""
}

func (s *jsonCodeState) enclosingSpan(offset int, kind string) (text.Span, string, bool) {
	var best *jsonCodeContainer
	for i := range s.containers {
		container := &s.containers[i]
		if container.End == 0 || container.Kind != kind {
			continue
		}
		if container.Start < offset && offset < container.End {
			if best == nil || container.Start > best.Start {
				best = container
			}
		}
	}
	if best == nil {
		return text.Span{}, "", false
	}
	return text.Span{Start: best.Start, End: best.End}, s.source[best.Start:best.End], true
}

func (s *jsonCodeState) innermost(offset int) (jsonCodeContainer, bool) {
	var best *jsonCodeContainer
	for i := range s.containers {
		container := &s.containers[i]
		if container.End == 0 || offset < container.Start || offset >= container.End {
			continue
		}
		if best == nil || container.Start > best.Start {
			best = container
		}
	}
	if best == nil {
		return jsonCodeContainer{}, false
	}
	return *best, true
}

func (s *jsonCodeState) keyOfValue(valueStart int) (string, bool) {
	i := valueStart - 1
	for i >= 0 && jsonCodeSpace(s.source[i]) {
		i--
	}
	if i < 0 || s.source[i] != ':' {
		return "", false
	}
	i--
	for i >= 0 && jsonCodeSpace(s.source[i]) {
		i--
	}
	for _, tok := range s.tokens {
		if tok.end == i+1 && tok.start < len(s.source) && s.source[tok.start] == '"' {
			text, err := jsonUnquote(s.source[tok.start:tok.end])
			return text, err == nil
		}
	}
	return "", false
}

// snapAfterValue moves a click on trailing spaces or a following comma back
// onto the value that just ended on the same line.
func (s *jsonCodeState) snapAfterValue(offset int) int {
	if offset < 0 || offset >= len(s.source) {
		return offset
	}
	i := offset
	if s.source[i] == '\n' && i > 0 {
		i--
	}
	switch s.source[i] {
	case ' ', '\t', '\r', ',':
	default:
		return i
	}
	for i > 0 {
		prev := s.source[i-1]
		if prev == '\n' {
			break
		}
		if prev == ' ' || prev == '\t' || prev == '\r' || prev == ',' {
			i--
			continue
		}
		return i - 1
	}
	return offset
}

func jsonSkipSpace(source string, i int) int {
	for i < len(source) && jsonCodeSpace(source[i]) {
		i++
	}
	return i
}

func jsonCodeSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func jsonUnquote(raw string) (string, error) {
	return strconv.Unquote(raw)
}

// jsonAlignCopy drops the indent shared by every line after the first, so a
// copied object or array keeps its braces in the same column.
func jsonAlignCopy(raw string) string {
	lines := strings.Split(strings.TrimRight(raw, " \t"), "\n")
	if len(lines) <= 1 {
		return raw
	}
	minIndent := -1
	for _, line := range lines[1:] {
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed == "" {
			continue
		}
		indent := len(line) - len(trimmed)
		if minIndent < 0 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent <= 0 {
		return strings.TrimRight(raw, " \t")
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(lines[0], " \t"))
	for _, line := range lines[1:] {
		b.WriteByte('\n')
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed == "" {
			continue
		}
		if len(line) >= minIndent {
			b.WriteString(line[minIndent:])
			continue
		}
		b.WriteString(trimmed)
	}
	return b.String()
}

func jsonCodeDelimiter(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\n', '{', '}', '[', ']', ':', ',', '"':
		return true
	}
	return false
}

// Validate number syntax without parsing its magnitude or splitting exponents.
func jsonCodeNumber(value string) bool {
	i := 0
	if len(value) > 0 && value[0] == '-' {
		i++
	}
	if i == len(value) {
		return false
	}
	if value[i] == '0' {
		i++
	} else {
		if value[i] < '1' || value[i] > '9' {
			return false
		}
		for i < len(value) && value[i] >= '0' && value[i] <= '9' {
			i++
		}
	}
	if i < len(value) && value[i] == '.' {
		i++
		start := i
		for i < len(value) && value[i] >= '0' && value[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	if i < len(value) && (value[i] == 'e' || value[i] == 'E') {
		i++
		if i < len(value) && (value[i] == '+' || value[i] == '-') {
			i++
		}
		start := i
		for i < len(value) && value[i] >= '0' && value[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	return i == len(value)
}
