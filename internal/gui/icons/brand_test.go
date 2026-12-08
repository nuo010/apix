package icons

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

// TestApixMirrorsBrandSVG pins the compiled brand mark to the {A} design of
// assets/icon.svg: stroked braces plus a white A whose inner triangle is an
// even-odd hole, not the retired send-arrow monogram.
func TestApixMirrorsBrandSVG(t *testing.T) {
	if Apix.ViewBox != 1024 || Apix.Stroke != 60 {
		t.Fatalf("Apix view box/stroke = %v/%v, want the icon.svg glyph (1024/60)", Apix.ViewBox, Apix.Stroke)
	}
	contours := Apix.Contours()
	if len(contours) != 2 {
		t.Fatalf("Apix commands form %d contours, want 2 braces", len(contours))
	}
	if len(Apix.Layers) != 1 {
		t.Fatalf("Apix has %d layers, want the single A glyph", len(Apix.Layers))
	}
	layer := Apix.Layers[0]
	if layer.FillRule != gfx.PathFillEvenOdd {
		t.Fatal("A glyph lost its even-odd rule; the crossbar hole would fill in")
	}
	if layer.Fill.Red != 1 || layer.Fill.Green != 1 || layer.Fill.Blue != 1 || layer.Fill.Alpha != 1 {
		t.Fatalf("A glyph fill = %+v, want opaque white", layer.Fill)
	}
	if len(layer.Commands) == 0 || layer.Commands[0] != gfx.MoveTo(489, 362) {
		t.Fatalf("A glyph starts at %+v, want the icon.svg outline at 489,362", layer.Commands[0])
	}
}
