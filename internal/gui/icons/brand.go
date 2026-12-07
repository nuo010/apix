package icons

import "github.com/vivaui/viva/gfx"

// Apix is the vector brand mark matching assets/icon.svg: an A monogram whose
// crossbar fires out as a teal send arrow.
var Apix = gfx.Icon{
	ViewBox: 1024,
	Stroke:  92,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(296, 780),
		gfx.LineTo(490, 250),
		gfx.MoveTo(490, 250),
		gfx.LineTo(684, 780),
		gfx.MoveTo(374, 610),
		gfx.LineTo(640, 610),
	},
	Layers: []gfx.IconLayer{
		{
			Fill: gfx.RGB(62, 214, 198),
			Commands: []gfx.PathCommand{
				gfx.MoveTo(638, 520),
				gfx.LineTo(806, 610),
				gfx.LineTo(638, 700),
				gfx.ClosePath(),
			},
		},
	},
}
