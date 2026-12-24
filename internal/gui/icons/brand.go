package icons

import "github.com/vivaui/viva/gfx"

// Apix is the vector brand mark matching the glyph of assets/icon.svg: a white
// {A} monogram drawn to sit on the brand-blue tile the shell paints behind it.
// gfx draws Layers after Commands, so the tile itself cannot live in the icon.
var Apix = gfx.Icon{
	ViewBox: 1024,
	Stroke:  60,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(396, 312),
		gfx.LineTo(366, 312),
		gfx.CubicTo(322, 312, 300, 336, 300, 380),
		gfx.LineTo(300, 462),
		gfx.CubicTo(300, 494, 282, 512, 250, 512),
		gfx.CubicTo(282, 512, 300, 530, 300, 562),
		gfx.LineTo(300, 644),
		gfx.CubicTo(300, 688, 322, 712, 366, 712),
		gfx.LineTo(396, 712),
		gfx.MoveTo(628, 312),
		gfx.LineTo(658, 312),
		gfx.CubicTo(702, 312, 724, 336, 724, 380),
		gfx.LineTo(724, 462),
		gfx.CubicTo(724, 494, 742, 512, 774, 512),
		gfx.CubicTo(742, 512, 724, 530, 724, 562),
		gfx.LineTo(724, 644),
		gfx.CubicTo(724, 688, 702, 712, 658, 712),
		gfx.LineTo(628, 712),
	},
	Layers: []gfx.IconLayer{
		{
			Fill:     gfx.RGB(255, 255, 255),
			FillRule: gfx.PathFillEvenOdd,
			Commands: []gfx.PathCommand{
				gfx.MoveTo(489, 362),
				gfx.LineTo(535, 362),
				gfx.LineTo(649, 664),
				gfx.LineTo(589, 664),
				gfx.LineTo(566, 603),
				gfx.LineTo(458, 603),
				gfx.LineTo(435, 664),
				gfx.LineTo(375, 664),
				gfx.ClosePath(),
				gfx.MoveTo(512, 460),
				gfx.LineTo(550.9, 563),
				gfx.LineTo(473.1, 563),
				gfx.ClosePath(),
			},
		},
	},
}
