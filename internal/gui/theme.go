package gui

import (
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"strconv"
	"time"
)

const (
	Space1 float32 = 4
	Space2 float32 = 8
	Space3 float32 = 12
	Space4 float32 = 16
	Space6 float32 = 24
)

const (
	TitlebarHeight      float32 = 40
	RailWidth           float32 = 48
	rightRailWidth      float32 = RailWidth
	SidebarWidth        float32 = 248
	TabBarHeight        float32 = 30
	requestTabHeight    float32 = 2 * Space4
	requestStripHeight          = requestTabHeight + 2*Space1
	defaultWindowWidth  float32 = 1220
	defaultWindowHeight float32 = 800
	windowMinWidth      float32 = 960
	windowMinHeight     float32 = 600
	sidebarMinWidth     float32 = 220
	sidebarMaxWidth     float32 = 640
	compactIconSize     float32 = 16
	collectionRowHeight float32 = Space6
	collectionIndent    float32 = Space3
	railButtonSize      float32 = 40
)

type Palette = themes.Palette

func (a *App) Palette() *Palette { return &a.palette }

// studioInspectorWidth is the open width of every right-rail panel.
const studioInspectorWidth = Space6 * 13

func (a *App) studioInspectorFits(c ui.C, reserved float32) bool {
	return c.Bounds().Width-a.sideSplit.Pos-RailWidth-reserved >= studioInspectorWidth+Space6*31+Space3
}

func (a *App) MethodBadge(c ui.C, method model.Method) ui.Box {
	color := a.palette.MethodColor(method)
	size := c.Theme().Metrics.FontSizeS
	return ui.Row(c).Shrink(0).Items(ui.Center).Children(func() {
		ui.Text(c, string(method)).Mono().FontSize(size).Weight(themes.WeightSemibold).Color(color).
			Background(a.palette.MethodBackground(method)).Radius(gfx.RadiusFull).PadX(Space1).Shrink(0)
	})
}

func settingsSwitch(c ui.C, value *bool, label string) ui.Box {
	return ui.SwitchBase(c, value, label).Size(Space6+Space3, Space4+Space1).
		Shrink(0).HitOutset(Space2, Space1, Space2, Space1).Draw(paintSettingsSwitch)
}

func paintSettingsSwitch(d *ui.DrawContext) {
	r, state := d.Rect, d.State
	state.Disabled = d.Frame.Disabled(d.Node)
	target := float32(0)
	if state.Checked {
		target = 1
	}
	progress := d.Canvas.Animate(d.Node.ID, components.SwitchCheckedSlot, target, d.Theme.Transition)
	look := components.SwitchRecipe(*d.Theme, state, progress)
	look.Track = d.Theme.Input.Mix(d.Theme.MutedForeground, 0.25).Mix(d.Theme.Primary, progress)
	if !state.Disabled {
		if state.Pressed {
			look.Track = look.Track.Mix(d.Theme.Foreground, 0.16)
		} else if state.Hovered {
			look.Track = look.Track.Mix(d.Theme.Foreground, 0.08)
		}
	}
	border := d.Theme.MutedForeground.Mix(d.Theme.Primary, progress).WithAlpha(0.45)
	if state.Disabled {
		look.Track.Alpha *= 0.45
		border.Alpha *= 0.45
	}
	d.Canvas.Rounded(r, r.Height/2, look.Track)
	d.Canvas.RoundedOutline(r, r.Height/2, 1, border)
	if look.Bordered {
		width := look.RingWidth
		ring := gfx.Rect{X: r.X - width, Y: r.Y - width, Width: r.Width + 2*width, Height: r.Height + 2*width}
		d.Canvas.RoundedOutline(ring, ring.Height/2, width, look.Ring)
	}
	inset := Space1 / 2
	size := r.Height - 2*inset
	d.Canvas.Rounded(gfx.Rect{
		X: r.X + inset + (r.Width-size-2*inset)*progress, Y: r.Y + inset,
		Width: size, Height: size,
	}, size/2, look.Thumb)
}

func statusDot(c ui.C, color ui.Color) {
	ui.Slot(c).Size(Space2+1, Space2+1).Radius(gfx.RadiusFull).Background(color).Shrink(0)
}

const scrollbarSize = 7

func controlFeedback(box ui.Box, theme *ui.Theme) ui.Box {
	return box.Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).
		Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
}

func shortcutChip(c ui.C, key string) {
	theme := c.Theme()
	ui.Text(c, key).Mono().FontSize(theme.Metrics.FontSizeS).Color(theme.Foreground).
		Background(theme.Muted).PadX(Space2).PadY(Space1 / 2).Radius(gfx.RadiusFull).Shrink(0)
}

type panelArrival[T comparable] struct {
	key      T
	sequence int
}

func (m *panelArrival[T]) paint(c ui.C, box ui.Box, key T) {
	if m.sequence == 0 || m.key != key {
		m.key = key
		m.sequence++
	}
	if m.sequence == 1 {
		return
	}
	id := ui.ID(c)
	slot := uint8(m.sequence)
	box.DrawOver(func(d *ui.DrawContext) {
		progress, playing := d.Canvas.PlayOnce(id, slot, true, d.Theme.Transition.Duration)
		if playing {
			remaining := 1 - progress
			d.Canvas.Rounded(d.Rect, d.Theme.Metrics.RadiusControl, d.Theme.Card.WithAlpha(0.16*remaining*remaining))
		}
	})
}

type workbenchToast struct {
	serial                  int
	title, detail           string
	kind                    ui.ToastKind
	opened, expires, closed time.Duration
	closing                 bool
	id                      gfx.ID
}

func (a *App) paintToasts(c ui.C) {
	if len(a.toasts) == 0 {
		return
	}
	canvas, theme := c.Canvas(), *c.Theme()
	now := canvas.Now()
	age := now - a.toastPaintedAt
	a.toastPaintedAt = now
	duration := theme.Transition.Duration
	if canvas.ReduceMotion() {
		duration = 0
	}
	theme.Transition = gfx.Motion{}
	held := false
	for i := range a.toasts {
		item := &a.toasts[i]
		item.id = ui.ID(c.Key("toast-" + strconv.Itoa(item.serial)))
		held = held || canvas.Hovered() == item.id || canvas.Focused() == item.id
	}
	clicked, _ := canvas.ClickTarget()
	old := a.toasts
	kept := old[:0]
	for _, item := range old {
		if item.expires == 0 {
			item.opened, item.expires = now, now+components.ToastQueueTimeout
		} else if held && !item.closing {
			item.expires += age
		}
		if !item.closing && (clicked == item.id || item.kind != ui.ToastLoading && now >= item.expires) {
			item.closing, item.closed = true, now
		}
		if !item.closing || now-item.closed < duration {
			kept = append(kept, item)
		}
	}
	clear(old[len(kept):])
	a.toasts = kept
	var reach float32
	var deadline time.Duration
	for i := len(kept) - 1; i >= 0; i-- {
		item := kept[i]
		kind := components.ToastDefault
		switch item.kind {
		case ui.ToastSuccess:
			kind = components.ToastSuccess
		case ui.ToastError:
			kind = components.ToastError
		case ui.ToastWarning:
			kind = components.ToastWarning
		case ui.ToastInfo:
			kind = components.ToastInfo
		case ui.ToastLoading:
			kind = components.ToastLoading
		}
		alpha := float32(1)
		if duration > 0 {
			if item.closing {
				progress := float32(now-item.closed) / float32(duration)
				alpha = 1 - progress*progress
			} else if elapsed := now - item.opened; elapsed < duration {
				remaining := 1 - float32(elapsed)/float32(duration)
				alpha = 1 - 0.88*remaining*remaining
			}
		}
		snapshot := components.ToastSnapshot{Title: item.title, Description: item.detail, Type: kind, OffsetY: Space2 * (1 - alpha)}
		if held {
			snapshot.OffsetY -= reach
		} else {
			snapshot.Index = uint16(len(kept) - 1 - i)
		}
		options := components.ToastOptions{Layer: ui.ToastLayer + uint16(i)}
		if !item.closing {
			options.DismissID = item.id
		}
		layout := components.PaintToast(canvas, theme.WithOpacity(alpha), c.Bounds(), snapshot, options)
		if !item.closing && canvas.FocusVisible() == item.id {
			canvas.PushLayer(options.Layer)
			canvas.RoundedOutline(layout.Close, theme.Metrics.RadiusControl, 2, theme.Ring)
			canvas.PopLayer()
		}
		reach += layout.Bounds.Height + Space3
		if item.closing || alpha < 1 {
			canvas.RequestFrameIn(time.Second / 60)
		}
		if !held && !item.closing && item.kind != ui.ToastLoading && (deadline == 0 || item.expires < deadline) {
			deadline = item.expires
		}
	}
	if deadline != 0 {
		canvas.RequestFrameIn(max(time.Millisecond, deadline-now))
	}
}

// successPulse consumes one successful action and lets Viva schedule the repaint.
func successPulse(c ui.C, trigger *bool) bool {
	_, playing := c.Canvas().PlayOnce(ui.ID(c), 0, *trigger, time.Second)
	*trigger = false
	return playing
}
