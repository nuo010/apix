package format

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"
	"mime"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/ianaindex"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

type BodyEncoding string

const (
	EncodingAuto     BodyEncoding = "auto"
	EncodingUTF8     BodyEncoding = "utf-8"
	EncodingGBK      BodyEncoding = "gbk"
	EncodingGB18030  BodyEncoding = "gb18030"
	EncodingBig5     BodyEncoding = "big5"
	EncodingISO88591 BodyEncoding = "iso-8859-1"
	EncodingShiftJIS BodyEncoding = "shift_jis"
	EncodingEUCKR    BodyEncoding = "euc-kr"
	EncodingUTF16LE  BodyEncoding = "utf-16le"
	EncodingUTF16BE  BodyEncoding = "utf-16be"
)

const (
	maxDecompressBytes  = 32 << 20
	maxDecompressLayers = 3
)

type DecodedBody struct {
	Body           []byte
	Decompressed   []byte
	Encoding       BodyEncoding
	DecompressedOK bool
}

func DecodeResponseBody(body []byte, contentType, contentEncoding string, mode BodyEncoding) DecodedBody {
	if len(body) == 0 {
		return DecodedBody{Body: body, Decompressed: body, Encoding: EncodingUTF8}
	}
	raw, decompressed := decompressResponseBody(body, contentType, contentEncoding)
	if mode == "" {
		mode = EncodingAuto
	}
	out, eff := decodeCharset(raw, contentType, mode)
	return DecodedBody{
		Body:           out,
		Decompressed:   raw,
		Encoding:       eff,
		DecompressedOK: decompressed,
	}
}

func decompressResponseBody(body []byte, contentType, contentEncoding string) ([]byte, bool) {
	if strings.TrimSpace(contentEncoding) != "" {
		parts := strings.Split(contentEncoding, ",")
		cur := body
		applied := false
		layers := 0
		for i := len(parts) - 1; i >= 0 && layers < maxDecompressLayers; i-- {
			token := strings.ToLower(strings.TrimSpace(parts[i]))
			switch token {
			case "", "identity":
				continue
			case "gzip", "x-gzip":
				next, ok := gunzipBytes(cur)
				if !ok {
					return cur, applied
				}
				cur, applied = next, true
				layers++
			case "deflate":
				next, ok := inflateBytes(cur)
				if !ok {
					return cur, applied
				}
				cur, applied = next, true
				layers++
			default:
				return cur, applied
			}
		}
		return cur, applied
	}
	if isGzipMagic(body) && !isBinaryMediaType(contentType) {
		if next, ok := gunzipBytes(body); ok {
			return next, true
		}
	}
	return body, false
}

func isGzipMagic(b []byte) bool {
	return len(b) >= 10 && b[0] == 0x1f && b[1] == 0x8b && b[2] == 0x08
}

func gunzipBytes(src []byte) ([]byte, bool) {
	reader, err := gzip.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, false
	}
	defer reader.Close()
	out, err := readBounded(reader, maxDecompressBytes)
	if err != nil {
		return nil, false
	}
	return out, true
}

func inflateBytes(src []byte) ([]byte, bool) {
	if reader, err := zlib.NewReader(bytes.NewReader(src)); err == nil {
		defer reader.Close()
		if out, err := readBounded(reader, maxDecompressBytes); err == nil {
			return out, true
		}
	}
	reader := flate.NewReader(bytes.NewReader(src))
	defer reader.Close()
	out, err := readBounded(reader, maxDecompressBytes)
	if err != nil {
		return nil, false
	}
	return out, true
}

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	out, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > limit {
		return nil, io.ErrShortBuffer
	}
	return out, nil
}

func decodeCharset(data []byte, contentType string, mode BodyEncoding) ([]byte, BodyEncoding) {
	if mode != EncodingAuto {
		return applyExplicitEncoding(data, mode), mode
	}
	if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		return data[3:], EncodingUTF8
	}
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) {
		if out, err := unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(data); err == nil {
			return out, EncodingUTF16LE
		}
	}
	if bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		if out, err := unicode.UTF16(unicode.BigEndian, unicode.ExpectBOM).NewDecoder().Bytes(data); err == nil {
			return out, EncodingUTF16BE
		}
	}
	if charset := mediaTypeCharset(contentType); charset != "" {
		if out, eff, ok := decodeByName(data, charset); ok {
			return out, eff
		}
	}
	if utf8.Valid(data) {
		return data, EncodingUTF8
	}
	if bytes.IndexByte(data, 0) < 0 && !isBinaryMediaType(contentType) {
		if out, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data); err == nil && isPlausibleDecodedText(out) {
			return out, EncodingGB18030
		}
	}
	return data, EncodingUTF8
}

func applyExplicitEncoding(data []byte, mode BodyEncoding) []byte {
	switch mode {
	case EncodingUTF8:
		return bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	case EncodingGBK:
		return decodeWith(data, simplifiedchinese.GBK)
	case EncodingGB18030:
		return decodeWith(data, simplifiedchinese.GB18030)
	case EncodingBig5:
		return decodeWith(data, traditionalchinese.Big5)
	case EncodingISO88591:
		return decodeWith(data, charmap.ISO8859_1)
	case EncodingShiftJIS:
		return decodeWith(data, japanese.ShiftJIS)
	case EncodingEUCKR:
		return decodeWith(data, korean.EUCKR)
	case EncodingUTF16LE:
		return decodeWith(data, unicode.UTF16(unicode.LittleEndian, unicode.UseBOM))
	case EncodingUTF16BE:
		return decodeWith(data, unicode.UTF16(unicode.BigEndian, unicode.UseBOM))
	default:
		return data
	}
}

func decodeWith(data []byte, enc encoding.Encoding) []byte {
	out, err := enc.NewDecoder().Bytes(data)
	if err != nil {
		return data
	}
	return out
}

func decodeByName(data []byte, charset string) ([]byte, BodyEncoding, bool) {
	lower := strings.ToLower(strings.TrimSpace(charset))
	switch lower {
	case "utf-8", "utf8":
		return bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), EncodingUTF8, true
	case "gbk", "gb2312", "gb_2312", "gb_2312-80", "csgb2312", "x-gbk":
		return decodeWith(data, simplifiedchinese.GBK), EncodingGBK, true
	case "gb18030":
		return decodeWith(data, simplifiedchinese.GB18030), EncodingGB18030, true
	case "big5", "big5-hkscs", "csbig5":
		return decodeWith(data, traditionalchinese.Big5), EncodingBig5, true
	case "iso-8859-1", "iso_8859-1", "latin1", "l1":
		return decodeWith(data, charmap.ISO8859_1), EncodingISO88591, true
	case "shift_jis", "shift-jis", "sjis", "ms_kanji", "csshiftjis":
		return decodeWith(data, japanese.ShiftJIS), EncodingShiftJIS, true
	case "euc-kr", "cseuckr", "ks_c_5601-1987":
		return decodeWith(data, korean.EUCKR), EncodingEUCKR, true
	case "utf-16le", "utf16le":
		return decodeWith(data, unicode.UTF16(unicode.LittleEndian, unicode.UseBOM)), EncodingUTF16LE, true
	case "utf-16be", "utf16be":
		return decodeWith(data, unicode.UTF16(unicode.BigEndian, unicode.UseBOM)), EncodingUTF16BE, true
	}
	if enc, err := htmlindex.Get(lower); err == nil && enc != nil {
		return decodeWith(data, enc), BodyEncoding(lower), true
	}
	if enc, err := ianaindex.MIME.Encoding(lower); err == nil && enc != nil {
		return decodeWith(data, enc), BodyEncoding(lower), true
	}
	return nil, "", false
}

func mediaTypeCharset(contentType string) string {
	if strings.TrimSpace(contentType) == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(params["charset"])
}

func isBinaryMediaType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	}
	switch {
	case strings.HasPrefix(mediaType, "image/"),
		strings.HasPrefix(mediaType, "audio/"),
		strings.HasPrefix(mediaType, "video/"),
		strings.HasPrefix(mediaType, "font/"):
		return true
	case mediaType == "application/octet-stream",
		mediaType == "application/gzip",
		mediaType == "application/x-gzip",
		mediaType == "application/zip",
		mediaType == "application/pdf":
		return true
	}
	return false
}

func isPlausibleDecodedText(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		b = b[size:]
		if r == utf8.RuneError {
			return false
		}
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			return false
		}
	}
	return true
}
