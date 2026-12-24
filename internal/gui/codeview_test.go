package gui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestResponseCodeViewReadOnlySelectionAndCopy(t *testing.T) {
	h := responseHarness(t, model.Response{Body: []byte("immutable response")}, nil)
	h.click(h.App.S.Response.CodeBody)
	if _, err := h.D.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := h.D.ShortcutChord(ui.Primary, 'c'); err != nil {
		t.Fatal(err)
	}
	if got := h.D.Clipboard(); got != "immutable response" {
		t.Fatalf("selected copy = %q", got)
	}
	// The response control is not a native editable field.
	_ = h.D.Type("overwrite")
	v := h.App.response.views[h.App.Active().ID]
	if v.code.editor.String() != "immutable response" || !h.shows("immutable response") {
		t.Fatal("typing changed read-only response")
	}
}

func assertResponseDisplaySafe(t *testing.T, h *harness) {
	t.Helper()
	v := h.App.response.views[h.App.Active().ID]
	for _, value := range []string{v.raw, v.code.snapshot.Value, v.code.editor.String()} {
		if strings.ContainsRune(value, 0) || !utf8.ValidString(value) {
			t.Fatal("binary bytes reached the response text editor")
		}
	}
	if v.code.editor.String() != v.code.snapshot.Value {
		t.Fatal("editor and rendered text have different byte offsets")
	}
	for _, label := range h.D.Snapshot().Labels {
		if strings.ContainsRune(label.Value, 0) || !utf8.ValidString(label.Value) {
			t.Fatalf("unsafe text reached the renderer: %q", label.Value)
		}
	}
}

func TestResponseCodeViewBinaryText(t *testing.T) {
	var v responseCodeView
	v.set("a\x00\xff中\xfe", [][]format.Token{{{Start: 1, End: 2, Kind: format.String}}})
	if v.snapshot.Value != "a␀�中�" || v.editor.String() != v.snapshot.Value || v.tokens != nil {
		t.Fatalf("unsafe editor text or stale token offsets: %q", v.snapshot.Value)
	}
	v.editor.MoveTo(utf8.RuneCountInString(v.snapshot.Value), false)
	if v.editor.ByteOffset(v.editor.Caret()) != len(v.snapshot.Value) {
		t.Fatal("editor byte offsets no longer match rendered text")
	}
	editor := v.editor
	v.set("a\x00\xff中\xfe", nil)
	if v.editor != editor {
		t.Fatal("unchanged binary text reset the editor")
	}
}

func TestResponseBinaryBodyDisplayAndOriginalBytes(t *testing.T) {
	body := []byte("binary\x00\xff\xfe中\nend")
	h := responseHarness(t, model.Response{Body: body, Headers: []model.KV{{Key: "Content-Type", Value: "application/octet-stream"}}}, nil)
	v := h.App.response.views[h.App.Active().ID]
	assertResponseDisplaySafe(t, h)
	h.click(h.App.S.Response.Wrap)
	assertResponseDisplaySafe(t, h)
	for _, tc := range []struct {
		label, want string
	}{
		{h.App.S.Response.BodyHex, format.HexDump(body)},
		{h.App.S.Response.BodyBase64, format.Base64Text(body)},
	} {
		h.click(h.App.S.Response.ViewMode)
		h.click(tc.label)
		if got, _, _ := v.displayedBody(); got != tc.want {
			t.Fatalf("%s changed original bytes: %q", tc.label, got)
		}
		assertResponseDisplaySafe(t, h)
	}
	h.click(h.App.S.Response.Copy)
	h.pump()
	if v.copied || !h.shows(h.App.S.Response.CopyError) || !bytes.Equal(v.source.Body, body) {
		t.Fatal("binary copy failed unsafely or changed the original response")
	}
	assertResponseDisplaySafe(t, h)
	path := filepath.Join(t.TempDir(), "response.bin")
	authMust(t, h.D.QueueSaveFile(path, nil))
	h.click(h.App.S.Response.Download)
	h.waitFor("original binary response downloaded", func() bool {
		got, err := os.ReadFile(path)
		return err == nil && bytes.Equal(got, body)
	})
}

func TestResponseCodeViewCurrentLineCaretAndPosition(t *testing.T) {
	const source = "{\n  \"message\": \"中文🙂\",\n  \"ok\": true\n}"
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh", "en"} {
			for _, mode := range []responseMode{responseJSON, responseRaw} {
				t.Run(fmt.Sprintf("%s/%s/%d", theme, language, mode), func(t *testing.T) {
					h := responseHarness(t, model.Response{Body: []byte(source)}, nil)
					settings := h.Svc.Settings.Get()
					settings.Theme, settings.Language, settings.JSONIndent = theme, language, 2
					authMust(t, h.Svc.Settings.Save(settings))
					h.App.ApplySettings(settings)
					v := h.App.response.views[h.App.Active().ID]
					v.mode = mode
					responsePaint(h)
					for _, token := range []string{"中", "🙂", "true"} {
						offset := strings.Index(v.code.snapshot.Value, token)
						point := jsonEditorPoint(h, h.App.S.Response.CodeBody, &v.code.view, offset)
						authMust(t, h.D.Click(point.X, point.Y))
						if v.code.snapshot.Caret != offset || !v.code.snapshot.CurrentLine || !v.code.snapshot.ShowCaret || !v.code.snapshot.ReadOnly {
							t.Fatalf("click %q did not enable read-only caret feedback: %+v", token, v.code.snapshot)
						}
						caret, visible := v.code.view.CaretBounds()
						if !visible {
							t.Fatal("clicked caret has no visible bounds")
						}
						tint := h.App.theme.Foreground
						tint.Alpha *= 0.05
						linePainted, caretPainted := false, false
						for _, p := range h.D.Snapshot().Primitives {
							if p.Color == tint && p.Bounds.Width > Space6 && p.Bounds.Y == caret.Y && p.Bounds.Height == caret.Height {
								linePainted = true
							}
							if p.Color == h.App.theme.Foreground && p.Bounds.X == caret.X && p.Bounds.Width == caret.Width && p.Bounds.Y >= caret.Y && p.Bounds.Bottom() <= caret.Bottom() {
								caretPainted = true
							}
						}
						if !linePainted || !caretPainted {
							t.Fatalf("click %q: current line painted=%t, caret painted=%t", token, linePainted, caretPainted)
						}
					}
					point := jsonEditorPoint(h, h.App.S.Response.CodeBody, &v.code.view, strings.Index(v.code.snapshot.Value, "🙂"))
					authMust(t, h.D.Click(point.X, point.Y))
					want := fmt.Sprintf(h.App.S.Response.CaretPosition, 2, 17)
					if !h.shows(want) {
						t.Fatalf("Unicode position missing %q", want)
					}
					authMust(t, h.D.Key(gfx.KeyDown, 0))
					if !h.shows(fmt.Sprintf(h.App.S.Response.CaretPosition, 3, 13)) {
						t.Fatal("keyboard navigation did not update cursor position")
					}
					_ = h.D.Type("overwrite")
					if v.code.editor.String() != v.code.snapshot.Value {
						t.Fatal("caret feedback made response editable")
					}
					h.App.NewTab().Response = &model.Response{Body: []byte("other")}
					responsePaint(h)
					h.App.active = 0
					responsePaint(h)
					if !h.shows(fmt.Sprintf(h.App.S.Response.CaretPosition, 3, 13)) {
						t.Fatal("switching tabs lost cursor position")
					}
				})
			}
		}
	}
}

func TestResponseCodeViewCurrentLinePositionAfterWrapScrollAndFold(t *testing.T) {
	body := "{\n" + strings.Repeat("\"padding\": {\"x\": 1},\n", 80) + "\"target\": \"" + strings.Repeat("long-value 中文 ", 80) + "\"\n}"
	h := responseHarness(t, model.Response{Body: []byte(body)}, nil)
	settings := h.Svc.Settings.Get()
	settings.Language, settings.Theme, settings.JSONIndent = "en", "light", 2
	authMust(t, h.Svc.Settings.Save(settings))
	h.App.ApplySettings(settings)
	responsePaint(h)
	v := h.App.response.views[h.App.Active().ID]
	h.click(h.App.S.Response.Wrap)
	h.click(fmt.Sprintf(h.App.S.P3.EditorFoldLine, "{}", 2))
	v.query, v.find = "long-value", true
	responsePaint(h)
	h.click(h.App.S.Response.CloseSearch)
	offset := strings.Index(v.pretty, "long-value") + 2
	point := jsonEditorPoint(h, h.App.S.Response.CodeBody, &v.code.view, offset)
	authMust(t, h.D.Click(point.X, point.Y))
	if v.code.view.ScrollY() <= 0 || !v.code.snapshot.CurrentLine || !v.code.snapshot.ShowCaret || !h.shows(fmt.Sprintf(h.App.S.Response.CaretPosition, 242, 16)) {
		t.Fatal("wrap, scroll or fold changed logical cursor position")
	}
}

func TestResponseCodeViewVirtualizesAndWraps(t *testing.T) {
	body := "top\n" + strings.Repeat("middle\n", 4998) + "bottom"
	h := responseHarness(t, model.Response{Body: []byte(body)}, nil)
	v := h.App.response.views[h.App.Active().ID]
	if v.code.view.LineCount() != 5000 || h.shows("bottom") {
		t.Fatalf("code view did not virtualize its lines: count=%d bottom=%v", v.code.view.LineCount(), h.shows("bottom"))
	}
	h.click(h.App.S.Response.CodeBody)
	var bounds gfx.Rect
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == h.App.S.Response.CodeBody {
			bounds = hit.Bounds
		}
	}
	if err := h.D.Scroll(gfx.ScrollEvent{X: bounds.X + bounds.Width/2, Y: bounds.Y + bounds.Height/2, DeltaY: 500, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if v.code.view.ScrollY() <= 0 || h.shows("top") {
		t.Fatal("wheel did not scroll code view")
	}
	h.App.Active().Response = &model.Response{Body: []byte(strings.Repeat("word ", 200))}
	responsePaint(h)
	h.click(h.App.S.Response.Wrap)
	if !v.wrap || !v.code.snapshot.Wrap || v.code.view.MaxScrollX() != 0 {
		t.Fatal("wrap toggle did not wrap the long line")
	}
}

func TestResponseImagePreviewStandardFormats(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 2, 1))
	source.Set(0, 0, color.RGBA{R: 255, A: 255})
	source.Set(1, 0, color.RGBA{B: 255, A: 255})
	for _, kind := range []string{"png", "jpeg", "gif"} {
		t.Run(kind, func(t *testing.T) {
			var encoded bytes.Buffer
			var err error
			switch kind {
			case "png":
				err = png.Encode(&encoded, source)
			case "jpeg":
				err = jpeg.Encode(&encoded, source, nil)
			case "gif":
				err = gif.Encode(&encoded, source, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			h := responseHarness(t, model.Response{Body: encoded.Bytes(), Headers: []model.KV{{Key: "Content-Type", Value: "image/" + kind}}}, nil)
			view := h.App.response.views[h.App.Active().ID]
			hasImageButton := false
			for _, label := range h.hitLabels() {
				if label == h.App.S.Response.ViewImage {
					hasImageButton = true
				}
			}
			if !view.showImage || view.previewImage.Width != 2 || view.previewImage.Height != 1 || !hasImageButton {
				t.Fatalf("%s response did not show the image: show=%t image=%+v", kind, view.showImage, view.previewImage)
			}
			for _, theme := range []string{"light", "dark"} {
				settings := h.Svc.Settings.Get()
				settings.Theme = theme
				h.App.ApplySettings(settings)
				responsePaint(h)
				h.click(h.App.S.Response.ViewImage)
				if view.showImage || view.mode != responseRaw {
					t.Fatal("image toggle did not switch to raw text")
				}
				assertResponseDisplaySafe(t, h)
				h.click(h.App.S.Response.Wrap)
				assertResponseDisplaySafe(t, h)
				h.click(h.App.S.Response.Copy)
				h.pump()
				if view.copied || !h.shows(h.App.S.Response.CopyError) || !bytes.Equal(view.source.Body, encoded.Bytes()) {
					t.Fatal("binary image copy failed unsafely or changed the original bytes")
				}
				assertResponseDisplaySafe(t, h)
				h.click(h.App.S.Response.ViewImage)
				if !view.showImage {
					t.Fatal("image toggle did not restore the picture")
				}
			}
			h.click(h.App.S.Response.ViewMode)
			h.click(h.App.S.Response.BodyHex)
			if view.showImage || view.code.snapshot.Value != format.HexDump(encoded.Bytes()) {
				t.Fatalf("%s body did not switch from the image to a hex dump", kind)
			}
			h.click(h.App.S.Response.ViewImage)
			if !view.showImage {
				t.Fatalf("%s image toggle did not return to the picture", kind)
			}
		})
	}
}

func TestResponseImageDisplayModes(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 20, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 20; x++ {
			source.Set(x, y, color.RGBA{R: uint8(x * 12), G: uint8(y * 25), B: 180, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, source); err != nil {
		t.Fatal(err)
	}
	h := responseHarness(t, model.Response{
		Body:    encoded.Bytes(),
		Headers: []model.KV{{Key: "Content-Type", Value: "image/png"}},
	}, nil)
	view := h.App.response.views[h.App.Active().ID]
	if view.imageMode != imageFit {
		t.Fatalf("default image mode = %v, want imageFit", view.imageMode)
	}
	if !h.shows("20 × 10") {
		t.Fatalf("expected image dimensions in toolbar")
	}
	for _, settings := range []model.Settings{{Language: "zh", Theme: "light"}, {Language: "en", Theme: "dark"}} {
		h.App.ApplySettings(settings)
		responsePaint(h)
		cases := []struct {
			label string
			want  responseImageMode
		}{
			{h.App.S.Response.ImageFill, imageFill},
			{h.App.S.Response.ImageStretch, imageStretch},
			{h.App.S.Response.ImageTile, imageTile},
			{h.App.S.Response.ImageOriginal, imageOriginal},
			{h.App.S.Response.ImageFit, imageFit},
		}
		for _, tc := range cases {
			h.click(h.App.S.Response.ImageMode)
			h.click(tc.label)
			if view.imageMode != tc.want {
				t.Fatalf("lang=%s theme=%s selecting %q gave mode=%v, want %v", settings.Language, settings.Theme, tc.label, view.imageMode, tc.want)
			}
		}
	}
	if len(view.previewTile.Pix) == 0 || view.previewTile.Width < 128 || view.previewTile.Height < 128 {
		t.Fatalf("expected cached tile bitmap >= 128x128 after Tile mode, got %dx%d", view.previewTile.Width, view.previewTile.Height)
	}
	h.click(h.App.S.Response.ImageMode)
	h.click(h.App.S.Response.ImageTile)
	h.click(h.App.S.Response.ViewMode)
	h.click(h.App.S.Response.BodyHex)
	for _, label := range h.hitLabels() {
		if label == h.App.S.Response.ImageMode {
			t.Fatalf("image mode selector should be hidden in Hex view")
		}
	}
	h.click(h.App.S.Response.ViewImage)
	if !view.showImage || view.imageMode != imageTile {
		t.Fatalf("returning to image view lost mode: show=%t mode=%v", view.showImage, view.imageMode)
	}
}

func TestResponseImageViewportDrawing(t *testing.T) {
	h := newHarness(t)
	viewport := gfx.Rect{Width: 640, Height: 240}
	bitmap := gfx.Bitmap{Pix: make([]byte, 80*160*4), Width: 80, Height: 160, Stride: 80 * 4}
	v := &responseView{previewImage: bitmap}
	page := ui.NewPage(ui.PageConfig{Theme: &h.App.theme})
	canvas := new(gfx.Canvas)
	draw := func() {
		canvas.Reset()
		canvas.BeginFrame()
		page.Draw(canvas, viewport, func(c ui.C) {
			ui.Column(c).Fill().Children(func() { h.App.responseImageView(c, v) })
		})
		canvas.EndFrame()
	}
	for _, mode := range responseImageModes {
		v.imageMode = mode
		draw()
		images := canvas.Images()
		if len(images) == 0 {
			t.Fatalf("mode %v did not draw an image", mode)
		}
		for _, painted := range images {
			if !painted.HasClip || painted.ClipOf.Width > viewport.Width || painted.ClipOf.Height > viewport.Height {
				t.Fatalf("mode %v image escaped the viewport: %+v", mode, painted.ClipOf)
			}
		}
		if mode == imageFit {
			r := images[0].Bounds
			if r.X < 0 || r.Y < 0 || r.X+r.Width > viewport.Width || r.Y+r.Height > viewport.Height {
				t.Fatalf("Fit did not show the complete image: %+v", r)
			}
		}
		if mode == imageStretch && images[0].Bounds != viewport {
			t.Fatalf("Stretch bounds = %+v, want %+v", images[0].Bounds, viewport)
		}
		if mode == imageOriginal && (images[0].Bounds.Width != 80 || images[0].Bounds.Height != 160) {
			t.Fatalf("Original changed image dimensions: %+v", images[0].Bounds)
		}
		if mode == imageTile && len(images) > 20 {
			t.Fatalf("Tile generated excessive draw calls: %d", len(images))
		}
	}
	v.imageMode, v.previewImage = imageOriginal, gfx.Bitmap{Pix: make([]byte, 800*400*4), Width: 800, Height: 400, Stride: 800 * 4}
	draw()
	draw()
	before := canvas.Images()[0].Bounds
	if result := page.Wheel(gfx.ScrollEvent{X: 320, Y: 120, DeltaX: 80, DeltaY: 40, Precise: true}); !result.Handled {
		t.Fatal("Original did not handle scrolling within the image pane")
	}
	draw()
	after := canvas.Images()[0].Bounds
	if after.X >= before.X || after.Y >= before.Y || after.Width != before.Width || after.Height != before.Height {
		t.Fatalf("Original did not scroll both axes at native dimensions: before=%+v after=%+v", before, after)
	}
}

func TestResponseImageRectAndTileGeometry(t *testing.T) {
	viewport := gfx.Rect{X: 100, Y: 200, Width: 800, Height: 300}

	fitTall := responseImageRect(viewport, 800, 1600, imageFit)
	if fitTall.X < viewport.X || fitTall.Y < viewport.Y ||
		fitTall.X+fitTall.Width > viewport.X+viewport.Width ||
		fitTall.Y+fitTall.Height > viewport.Y+viewport.Height {
		t.Fatalf("fit rect %+v overflowed viewport %+v", fitTall, viewport)
	}
	if diff := fitTall.Height/fitTall.Width - 2; diff < -0.01 || diff > 0.01 {
		t.Fatalf("fit tall aspect ratio = %v, want 2", fitTall.Height/fitTall.Width)
	}

	fillWide := responseImageRect(viewport, 1600, 400, imageFill)
	if fillWide.Width < viewport.Width || fillWide.Height < viewport.Height {
		t.Fatalf("fill rect %+v did not cover viewport %+v", fillWide, viewport)
	}
	if diff := fillWide.Width/fillWide.Height - 4; diff < -0.01 || diff > 0.01 {
		t.Fatalf("fill wide aspect ratio = %v, want 4", fillWide.Width/fillWide.Height)
	}

	stretch := responseImageRect(viewport, 100, 400, imageStretch)
	if stretch != viewport {
		t.Fatalf("stretch rect = %+v, want %+v", stretch, viewport)
	}

	orig := responseImageRect(viewport, 1234, 567, imageOriginal)
	if orig.Width != 1234 || orig.Height != 567 {
		t.Fatalf("original rect = %+v, want 1234x567", orig)
	}

	small := gfx.Bitmap{
		Pix:    []byte{10, 20, 30, 255, 40, 50, 60, 255},
		Width:  2,
		Height: 1,
		Stride: 8,
	}
	tiled := responseTileBitmap(small)
	if tiled.Width < 128 || tiled.Height < 128 || tiled.Width%2 != 0 {
		t.Fatalf("unexpected tiled bitmap size %dx%d", tiled.Width, tiled.Height)
	}
	lastRow := (tiled.Height - 1) * tiled.Stride
	if !bytes.Equal(tiled.Pix[lastRow:lastRow+8], small.Pix) {
		t.Fatalf("tiled bitmap last row %v != source %v", tiled.Pix[lastRow:lastRow+8], small.Pix)
	}
	large := gfx.Bitmap{Pix: make([]byte, 200*200*4), Width: 200, Height: 200, Stride: 200 * 4}
	if reused := responseTileBitmap(large); &reused.Pix[0] != &large.Pix[0] {
		t.Fatalf("expected large bitmap to be reused without copying")
	}
}

func TestResponseCodeColorsAndSearchHighlightInBothThemes(t *testing.T) {
	h := responseHarness(t, model.Response{Body: []byte(`{"key":"value","number":42,"literal":true}`)}, nil)
	for _, mode := range []string{"light", "dark"} {
		h.App.ApplySettings(model.Settings{Language: "en", Theme: mode})
		responsePaint(h)
		palette := h.App.palette
		for _, want := range []gfx.Color{palette.CodeKey, palette.CodeString, palette.CodeNumber, palette.CodeLiteral, palette.CodePunct} {
			found := false
			for _, label := range h.D.Snapshot().Labels {
				for _, run := range label.Runs {
					found = found || run.Color == want
				}
			}
			if !found {
				t.Errorf("%s code view missing syntax color %+v", mode, want)
			}
		}
		h.click(h.App.S.Response.Search)
		h.typeInto(h.App.S.Response.SearchHint, "value")
		found := false
		for _, primitive := range h.D.Snapshot().Primitives {
			found = found || primitive.Color == h.App.theme.Selection
		}
		if !found {
			t.Errorf("%s search did not highlight with theme.Selection", mode)
		}
		h.click(h.App.S.Response.CloseSearch)
		// Clear the query and selection before checking the next theme's syntax.
		v := h.App.response.views[h.App.Active().ID]
		v.query = ""
		v.code.editor.MoveTo(0, false)
	}
}

func TestResponseXMLPrettyRawBadgeAndColorsInBothThemes(t *testing.T) {
	body := "<?xml version=\"1.0\"?>\n<!-- greeting --><response id=\"1\"><message>你好 &amp; apix</message></response>"
	h := responseHarness(t, model.Response{
		StatusCode: 200, Status: "200 OK", Body: []byte(body),
		Headers: []model.KV{{Key: "Content-Type", Value: "application/xml; charset=utf-8"}},
	}, nil)
	if !h.shows("XML") {
		t.Fatal("XML response is missing XML format badge")
	}
	if !h.shows("  <message>你好 &amp; apix</message>") {
		t.Fatalf("Pretty did not show indented XML; labels=%v", h.D.Snapshot().Labels)
	}
	h.click("Copy body")
	if got := h.D.Clipboard(); got != body {
		t.Fatalf("Copy body = %q, want full original body %q", got, body)
	}
	for _, mode := range []string{"light", "dark"} {
		h.App.ApplySettings(model.Settings{Language: "en", Theme: mode})
		responsePaint(h)
		palette := h.App.palette
		for _, want := range []gfx.Color{palette.CodeKey, palette.CodeNumber, palette.CodeString, palette.CodeLiteral, palette.CodePunct, palette.CodeLineNo} {
			found := false
			for _, label := range h.D.Snapshot().Labels {
				for _, run := range label.Runs {
					found = found || run.Color == want
				}
			}
			if !found {
				t.Errorf("%s XML code view missing syntax color %+v", mode, want)
			}
		}
	}
	h.click(h.App.S.Response.ViewMode)
	h.click("Raw")
	if !h.shows(`<!-- greeting --><response id="1"><message>你好 &amp; apix</message></response>`) {
		t.Fatal("Raw did not show original compact XML")
	}
}

func TestRequestRawXMLFormatAndHighlight(t *testing.T) {
	h := newHarness(t)
	h.App.ApplySettings(model.Settings{Language: "en", Theme: "light"})
	tab := h.App.Active()
	tab.Request.Body = model.Body{
		Mode:        model.BodyRaw,
		ContentType: "application/xml",
		Text:        `<?xml version="1.0"?><req id="1"><msg>hi</msg></req>`,
	}
	responsePaint(h)
	h.click(h.App.S.Request.Body)
	h.click(h.App.S.Request.Format)
	want := "<?xml version=\"1.0\"?>\n<req id=\"1\">\n  <msg>hi</msg>\n</req>"
	if tab.Request.Body.Text != want {
		t.Fatalf("formatted request XML = %q, want %q", tab.Request.Body.Text, want)
	}
	palette := h.App.palette
	for _, wantColor := range []gfx.Color{palette.CodeKey, palette.CodeNumber, palette.CodeString, palette.CodePunct} {
		found := false
		for _, label := range h.D.Snapshot().Labels {
			for _, run := range label.Runs {
				found = found || run.Color == wantColor
			}
		}
		if !found {
			t.Errorf("request XML editor missing syntax color %+v", wantColor)
		}
	}
}
