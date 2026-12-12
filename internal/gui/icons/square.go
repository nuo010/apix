package icons

import "github.com/vivaui/viva/gfx"

// Square is the stop control: an outline square, not a close mark.
var Square = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 4),
		gfx.LineTo(20, 4),
		gfx.LineTo(20, 20),
		gfx.LineTo(4, 20),
		gfx.ClosePath(),
	},
}
