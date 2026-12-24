package gui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/model"
)

type jsonPreviewKey struct {
	source        *model.Response
	limit, indent int
	encoding      format.BodyEncoding
}

type jsonPreview struct {
	body      string
	tokens    [][]format.Token
	limited   bool
	structure jsonCodeState
}

// Only immutable response data enters the worker. The effect owns its result
// until Take transfers it to the active view.
func buildJSONPreview(ctx context.Context, key jsonPreviewKey) (jsonPreview, error) {
	var p jsonPreview
	if err := ctx.Err(); err != nil {
		return p, err
	}
	decoded := format.DecodeResponseBody(
		key.source.Body,
		key.source.Header("Content-Type"),
		key.source.Header("Content-Encoding"),
		key.encoding,
	)
	if !json.Valid(decoded.Body) {
		return p, errors.New("invalid JSON")
	}
	p.body, p.limited = indentedPrefix(decoded.Body, key.indent, key.limit)
	if err := ctx.Err(); err != nil {
		return jsonPreview{}, err
	}
	if !p.limited {
		p.tokens = format.TokenizeJSONDraft(p.body)
	}
	if err := ctx.Err(); err != nil {
		return jsonPreview{}, err
	}
	p.structure.update(p.body)
	return p, ctx.Err()
}

// indentedPrefix takes validated JSON. Stop at the display budget even when
// deeply nested input would expand to many times its size with json.Indent.
// Preserve duplicate keys, escapes and numeric spelling byte for byte.
func indentedPrefix(src []byte, indent, limit int) (string, bool) {
	var out strings.Builder
	out.Grow(min(len(src), limit+1))
	unit := strings.Repeat(" ", indent)
	depth := 0
	line := func() {
		out.WriteByte('\n')
		for i := 0; i < depth && out.Len() <= limit; i++ {
			out.WriteString(unit)
		}
	}
	var prev byte
	quoted, escape := false, false
	for _, b := range src {
		if out.Len() > limit {
			break
		}
		if quoted {
			out.WriteByte(b)
			if escape {
				escape = false
			} else if b == '\\' {
				escape = true
			} else if b == '"' {
				quoted = false
			}
			continue
		}
		if b == ' ' || b == '\t' || b == '\n' || b == '\r' {
			continue
		}
		closing := b == '}' || b == ']'
		if closing {
			depth--
		}
		open := prev == '{' || prev == '['
		if prev == ',' || open != closing {
			line()
		}
		out.WriteByte(b)
		switch b {
		case '{', '[':
			depth++
		case ':':
			out.WriteByte(' ')
		case '"':
			quoted = true
		}
		prev = b
	}
	value := out.String()
	if len(value) <= limit {
		return value, false
	}
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit], true
}

func (v *responseView) installPreview(preview jsonPreview, err error) {
	v.preparing = nil
	v.pretty, v.prettyLimited = v.raw, v.rawLimited
	if err == nil {
		v.pretty, v.prettyTokens, v.prettyLimited = preview.body, preview.tokens, preview.limited
		v.completeJSON = !v.source.Truncated
		if v.mode == responseJSON {
			v.code.set(v.pretty, v.prettyTokens)
			v.code.tokens = v.prettyTokens
			v.code.structure = preview.structure
		}
	}
}
