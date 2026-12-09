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
	TitlebarHeight      float32 = 48
	RailWidth           float32 = 64
	rightRailWidth      float32 = 40
	SidebarWidth        float32 = 248
	TabBarHeight        float32 = 30
	requestTabHeight    float32 = 34
	compactIconSize     float32 = 16
	collectionRowHeight float32 = 34
	collectionIndent    float32 = 16
	railButtonSize      float32 = 40
)

type Palette = themes.Palette

func (a *App) Palette() *Palette { return &a.palette }

const studioInspectorWidth = Space6 * 11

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
