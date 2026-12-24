// Package format contains pure presentation helpers for HTTP responses.
package format

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime"
	"slices"
	"strings"
	"time"
)

// PrettyJSON indents JSON without decoding it into a map.
// Object order, duplicate keys, number spelling and string escapes are preserved.
// Leading and trailing whitespace is removed for a stable display.
func PrettyJSON(body []byte, indent string) (string, error) {
	var out bytes.Buffer
	if err := json.Indent(&out, bytes.TrimSpace(body), "", indent); err != nil {
		return "", err
	}
	return out.String(), nil
}

// CompactJSON removes insignificant whitespace, keeping key order and spelling.
func CompactJSON(body []byte) (string, error) {
	var out bytes.Buffer
	if err := json.Compact(&out, bytes.TrimSpace(body)); err != nil {
		return "", err
	}
	return out.String(), nil
}

// SortedJSON preserves duplicate keys and scalar spelling while sorting objects.
func SortedJSON(body []byte, indent string) (string, error) {
	if !json.Valid(body) {
		return "", fmt.Errorf("invalid JSON")
	}
	return PrettyJSON(sortedJSONValue(bytes.TrimSpace(body)), indent)
}

func sortedJSONValue(body []byte) []byte {
	switch body[0] {
	case '{':
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.Token()
		type field struct {
			key   string
			value []byte
		}
		var fields []field
		for decoder.More() {
			key, _ := decoder.Token()
			var value json.RawMessage
			decoder.Decode(&value)
			fields = append(fields, field{key.(string), sortedJSONValue(value)})
		}
		slices.SortStableFunc(fields, func(a, b field) int { return strings.Compare(a.key, b.key) })
		out := []byte{'{'}
		for i, field := range fields {
			if i > 0 {
				out = append(out, ',')
			}
			key, _ := json.Marshal(field.key)
			out = append(out, key...)
			out = append(out, ':')
			out = append(out, field.value...)
		}
		return append(out, '}')
	case '[':
		var values []json.RawMessage
		json.Unmarshal(body, &values)
		out := []byte{'['}
		for i, value := range values {
			if i > 0 {
				out = append(out, ',')
			}
			out = append(out, sortedJSONValue(value)...)
		}
		return append(out, ']')
	default:
		return body
	}
}

// IsJSON recognizes a JSON media type (including structured +json types), or a
// valid JSON body even when the server omitted or misreported Content-Type.
func IsJSON(contentType string, body []byte) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err == nil {
		mediaType = strings.ToLower(mediaType)
		if mediaType == "application/json" || mediaType == "text/json" || strings.HasSuffix(mediaType, "+json") {
			return true
		}
	}
	return json.Valid(body)
}

// ByteSize displays bytes using binary KB and MB units.
func ByteSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.2f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.2f MB", float64(n)/(1024*1024))
	}
}

// Duration displays whole milliseconds below a second, otherwise seconds with
// two decimal places.
func Duration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.2f s", d.Seconds())
}
