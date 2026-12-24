package format

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"testing"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

func mustGzip(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDecodeResponseBodyDecompressesGzipAndDeflate(t *testing.T) {
	plain := []byte(`{"city":"北京","wea":"晴"}`)

	t.Run("explicit gzip header", func(t *testing.T) {
		gz := mustGzip(t, plain)
		got := DecodeResponseBody(gz, "application/json", "gzip", EncodingAuto)
		if !got.DecompressedOK || !bytes.Equal(got.Body, plain) {
			t.Fatalf("got %q (decompressed=%v), want %q", got.Body, got.DecompressedOK, plain)
		}
	})

	t.Run("gzip magic without Content-Encoding for JSON", func(t *testing.T) {
		gz := mustGzip(t, plain)
		got := DecodeResponseBody(gz, "application/json", "", EncodingAuto)
		if !got.DecompressedOK || !bytes.Equal(got.Body, plain) {
			t.Fatalf("got %q (decompressed=%v), want %q", got.Body, got.DecompressedOK, plain)
		}
	})

	t.Run("binary archive media type is not gunzipped without header", func(t *testing.T) {
		gz := mustGzip(t, plain)
		got := DecodeResponseBody(gz, "application/gzip", "", EncodingAuto)
		if got.DecompressedOK || !bytes.Equal(got.Body, gz) {
			t.Fatalf("expected raw gzip archive bytes to stay untouched")
		}
	})

	t.Run("zlib deflate", func(t *testing.T) {
		var buf bytes.Buffer
		w := zlib.NewWriter(&buf)
		_, _ = w.Write(plain)
		_ = w.Close()
		got := DecodeResponseBody(buf.Bytes(), "application/json", "deflate", EncodingAuto)
		if !got.DecompressedOK || !bytes.Equal(got.Body, plain) {
			t.Fatalf("got %q (decompressed=%v), want %q", got.Body, got.DecompressedOK, plain)
		}
	})

	t.Run("raw deflate", func(t *testing.T) {
		var buf bytes.Buffer
		w, err := flate.NewWriter(&buf, flate.DefaultCompression)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(plain)
		_ = w.Close()
		got := DecodeResponseBody(buf.Bytes(), "application/json", "deflate", EncodingAuto)
		if !got.DecompressedOK || !bytes.Equal(got.Body, plain) {
			t.Fatalf("got %q (decompressed=%v), want %q", got.Body, got.DecompressedOK, plain)
		}
	})

	t.Run("corrupt gzip falls back safely", func(t *testing.T) {
		corrupt := []byte{0x1f, 0x8b, 0x08, 0x00, 0xde, 0xad, 0xbe, 0xef, 0x01, 0x02}
		got := DecodeResponseBody(corrupt, "application/json", "gzip", EncodingAuto)
		if got.DecompressedOK || !bytes.Equal(got.Body, corrupt) {
			t.Fatalf("corrupt gzip should fall back to original bytes")
		}
	})
}

func TestDecodeResponseBodyCharsets(t *testing.T) {
	t.Run("auto from Content-Type charset=gbk", func(t *testing.T) {
		want := `{"msg":"你好世界"}`
		gbkBytes, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(want))
		if err != nil {
			t.Fatal(err)
		}
		got := DecodeResponseBody(gbkBytes, "application/json; charset=gbk", "", EncodingAuto)
		if string(got.Body) != want || got.Encoding != EncodingGBK {
			t.Fatalf("got %q (%s), want %q", got.Body, got.Encoding, want)
		}
	})

	t.Run("auto heuristic for unlabeled GBK JSON", func(t *testing.T) {
		want := `{"city":"广州","weather":"多云"}`
		gbkBytes, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(want))
		if err != nil {
			t.Fatal(err)
		}
		got := DecodeResponseBody(gbkBytes, "application/json", "", EncodingAuto)
		if string(got.Body) != want || got.Encoding != EncodingGB18030 {
			t.Fatalf("got %q (%s), want %q", got.Body, got.Encoding, want)
		}
	})

	t.Run("gzip plus manual GBK override", func(t *testing.T) {
		want := `{"status":"成功"}`
		gbkBytes, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(want))
		if err != nil {
			t.Fatal(err)
		}
		gz := mustGzip(t, gbkBytes)
		got := DecodeResponseBody(gz, "application/json; charset=utf-8", "gzip", EncodingGBK)
		if !got.DecompressedOK || string(got.Body) != want {
			t.Fatalf("got %q (decompressed=%v), want %q", got.Body, got.DecompressedOK, want)
		}
	})

	t.Run("explicit encoding options", func(t *testing.T) {
		cases := []struct {
			name string
			enc  BodyEncoding
			text string
			raw  []byte
		}{
			{
				name: "Big5",
				enc:  EncodingBig5,
				text: "繁體中文測試",
				raw:  mustEncode(t, traditionalchinese.Big5.NewEncoder().Bytes, "繁體中文測試"),
			},
			{
				name: "ISO-8859-1",
				enc:  EncodingISO88591,
				text: "café naïve",
				raw:  mustEncode(t, charmap.ISO8859_1.NewEncoder().Bytes, "café naïve"),
			},
			{
				name: "Shift_JIS",
				enc:  EncodingShiftJIS,
				text: "東京天気",
				raw:  mustEncode(t, japanese.ShiftJIS.NewEncoder().Bytes, "東京天気"),
			},
			{
				name: "EUC-KR",
				enc:  EncodingEUCKR,
				text: "서울 날씨",
				raw:  mustEncode(t, korean.EUCKR.NewEncoder().Bytes, "서울 날씨"),
			},
			{
				name: "UTF-16LE",
				enc:  EncodingUTF16LE,
				text: "你好UTF16",
				raw:  mustEncode(t, unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewEncoder().Bytes, "你好UTF16"),
			},
			{
				name: "UTF-16BE",
				enc:  EncodingUTF16BE,
				text: "你好UTF16",
				raw:  mustEncode(t, unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM).NewEncoder().Bytes, "你好UTF16"),
			},
		}
		for _, tc := range cases {
			got := DecodeResponseBody(tc.raw, "text/plain; charset=utf-8", "", tc.enc)
			if string(got.Body) != tc.text {
				t.Errorf("%s: got %q, want %q", tc.name, got.Body, tc.text)
			}
		}
	})

	t.Run("UTF-16LE BOM auto-detected", func(t *testing.T) {
		raw := mustEncode(t, unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewEncoder().Bytes, "BOM中文")
		got := DecodeResponseBody(raw, "text/plain", "", EncodingAuto)
		if string(got.Body) != "BOM中文" || got.Encoding != EncodingUTF16LE {
			t.Fatalf("got %q (%s), want BOM中文", got.Body, got.Encoding)
		}
	})

	t.Run("binary with NUL bytes is not misclassified as GB18030", func(t *testing.T) {
		bin := []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0xff, 0xfe, 0x80}
		got := DecodeResponseBody(bin, "application/octet-stream", "", EncodingAuto)
		if !bytes.Equal(got.Body, bin) {
			t.Fatalf("binary bytes altered by auto charset detection")
		}
	})
}

func mustEncode(t *testing.T, fn func([]byte) ([]byte, error), s string) []byte {
	t.Helper()
	b, err := fn([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
