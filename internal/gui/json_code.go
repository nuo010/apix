package gui

import (
	"fmt"
	"sort"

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
