package gui

import (
	"fmt"
	"strconv"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file holds the two renderers shared by the workbench response area and
// the history detail: the offset waterfall (时间线) and the timestamped
// lifecycle list (事件). Both areas must look and read the same.

// timelineSpan is the waterfall's full width: the send duration, widened by
// any phase that ends later.
func timelineSpan(phases []model.Phase, total time.Duration) time.Duration {
	span := total
	for _, phase := range phases {
		span = max(span, phase.Start+max(phase.Duration, 0))
	}
	return span
}

// phaseGeometry returns each phase's start offset and width share of span.
func phaseGeometry(phases []model.Phase, span time.Duration) (offsets, shares []float32) {
	offsets, shares = make([]float32, len(phases)), make([]float32, len(phases))
	if span <= 0 {
		return offsets, shares
	}
	for i, phase := range phases {
		offsets[i] = float32(float64(max(phase.Start, 0)) / float64(span))
		shares[i] = float32(float64(max(phase.Duration, 0)) / float64(span))
	}
	return offsets, shares
}

func standardTimeline(observed []model.Phase) []model.Phase {
	var rows []model.Phase
	for _, kind := range []model.PhaseKind{model.PhaseDNS, model.PhaseConnect, model.PhaseTLS, model.PhaseSend, model.PhaseWait, model.PhaseDownload} {
		row := model.Phase{Kind: kind, Duration: -1}
		for _, phase := range observed {
			if phase.Kind == kind {
				row = phase
				break
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// phaseWaterfall draws the time axis and bars. An empty phase kind spans the whole send.
func (a *App) phaseWaterfall(c ui.C, phases []model.Phase, span time.Duration) {
	theme := c.Theme()
	offsets, shares := phaseGeometry(phases, span)
	ui.Column(c).FillWidth().Gap(Space2).Children(func() {
		ui.Column(c).FillWidth().Border(1, theme.Border).Radius(theme.Metrics.RadiusSurface).
			Background(theme.Card).Pad(Space3).Gap(Space2).Children(func() {
			ui.Row(c).FillWidth().Gap(Space3).Children(func() {
				ui.Text(c, fmt.Sprintf(a.S.Response.PhaseTotal, formatNetDuration(span))).
					Width(Space6 * 6).Shrink(0).Muted().FontSize(theme.Metrics.FontSizeS)
				ui.Slot(c).Grow(1).Height(theme.Metrics.FontSizeS + Space1).Draw(func(d *ui.DrawContext) {
					r := d.Rect
					style := gfx.TextStyle{Size: d.Theme.Metrics.FontSizeS, Color: d.Theme.MutedForeground}
					for i := 0; i <= 4; i++ {
						label := formatNetDuration(span * time.Duration(i) / 4)
						w := d.Canvas.TextWidth(label, style.Size)
						x := r.X + r.Width*float32(i)/4
						bounds := gfx.Rect{X: x - w/2, Y: r.Y, Width: w, Height: r.Height}
						align := gfx.AlignCenter
						if i == 0 {
							bounds.X, align = r.X, gfx.AlignStart
						}
						if i == 4 {
							bounds.X, align = r.X+r.Width-w, gfx.AlignEnd
						}
						d.Canvas.LabelAligned(label, bounds, style, align)
					}
				})
				ui.Slot(c).Width(Space6 * 5)
			})
			for i, phase := range phases {
				ui.Row(c.KeyInt(i)).FillWidth().Gap(Space3).Items(ui.Center).Children(func() {
					label := a.responsePhaseLabel(phase.Kind)
					if phase.Kind == "" {
						label = a.S.Response.Total
					}
					ui.Text(c, label).Width(Space6 * 6).Shrink(0).FontSize(theme.Metrics.FontSizeS)
					color := a.phaseColor(phase.Kind)
					start, end := phase.Start, phase.Start+max(phase.Duration, 0)
					duration, phaseHint := formatNetDuration(phase.Duration), formatNetDuration(start)+" → "+formatNetDuration(end)
					if phase.Duration < 0 {
						duration, phaseHint = "—", a.S.Response.Netlog.PhaseUnavailable
					}
					ui.Slot(c).Grow(1).Height(Space4).Background(theme.Muted).Radius(theme.Metrics.RadiusControl).
						Hit(ui.ID(c.Key("bar")), label).
						Tooltip(phaseHint).
						Draw(func(d *ui.DrawContext) {
							drawPhaseBar(d, offsets[i], shares[i], phase.Duration, color)
						})
					ui.Text(c, duration).Width(Space6 * 5).Shrink(0).Mono().FontSize(theme.Metrics.FontSizeS)
				})
			}
		})
	})
}

func drawPhaseBar(d *ui.DrawContext, offset, share float32, duration time.Duration, color ui.Color) {
	r := d.Rect
	for q := 1; q < 4; q++ {
		d.Canvas.Fill(gfx.Rect{X: r.X + r.Width*float32(q)/4, Y: r.Y, Width: 1, Height: r.Height}, d.Theme.Border)
	}
	if duration < 0 {
		return
	}
	x := r.Width * offset
	w := min(max(r.Width*share, 2), r.Width-x)
	if duration > 0 && w < 2 && r.Width >= 2 {
		x, w = r.Width-2, 2
	}
	if w > 0 {
		d.Canvas.Rounded(gfx.Rect{X: r.X + x, Y: r.Y, Width: w, Height: r.Height}, min(d.Theme.Metrics.RadiusControl, r.Height/2), color)
	}
}

// lifecycleInput is one send's facts, from either a live response or a stored
// history entry.
type lifecycleInput struct {
	Start      time.Time
	Method     model.Method
	URL        string
	StatusCode int
	Status     string
	Duration   time.Duration
	Error      string
	Timeline   []model.Phase
}

// lifecycleEvents lists the send as timestamped events: sent, one per timeline
// phase, then the result. A zero Start falls back to now so an entry recorded
// before StartedAt existed still reads sensibly.
func (a *App) lifecycleEvents(c ui.C, in lifecycleInput) {
	text, theme := a.S.History, c.Theme()
	start := in.Start.Local()
	if start.IsZero() {
		start = time.Now()
	}
	type event struct {
		at            time.Time
		label, detail string
		color         ui.Color
	}
	events := []event{{at: start, label: text.EventSent, detail: string(in.Method) + " " + in.URL, color: theme.Primary}}
	for _, phase := range in.Timeline {
		events = append(events, event{
			at:     start.Add(phase.Start),
			label:  a.responsePhaseLabel(phase.Kind),
			detail: formatNetDuration(phase.Duration),
			color:  a.phaseColor(phase.Kind),
		})
	}
	end := start.Add(in.Duration)
	if in.Error != "" || in.StatusCode == 0 {
		detail := in.Error
		if detail == "" {
			detail = text.Error
		}
		events = append(events, event{at: end, label: text.EventFailed, detail: detail, color: theme.Danger})
	} else {
		status := in.Status
		if status == "" {
			status = strconv.Itoa(in.StatusCode)
		}
		color := a.palette.StatusColor(theme, in.StatusCode)
		events = append(events, event{at: end, label: text.EventReceived, detail: status, color: color})
		events = append(events, event{at: end, label: text.EventComplete, detail: formatNetDuration(in.Duration), color: color})
	}
	ui.Column(c).FillWidth().Gap(Space2).Children(func() {
		for i, ev := range events {
			ui.Row(c.KeyInt(i)).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(c, ev.at.Format(text.EventTimeFormat)).Mono().Muted().FontSize(theme.Metrics.FontSizeS).Width(9 * Space4).Shrink(0)
				statusDot(c, ev.color)
				ui.Text(c, ev.label).Bold().FontSize(theme.Metrics.FontSizeS).Shrink(0)
				ui.Text(c, ev.detail).Muted().FontSize(theme.Metrics.FontSizeS).Grow(1).MinWidth(0).Ellipsis().
					Hit(ui.ID(c.KeyInt(i)), ev.detail).Tooltip(ev.detail)
			})
		}
	})
}
