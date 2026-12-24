package gui

import (
	"fmt"
	"strconv"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/stats"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

func (a *App) statsView(c ui.C) {
	p := a.ensureP1()
	s := &a.S.P1
	theme := c.Theme()
	summary := stats.Compute(a.Svc.History.List(), p.netlog.List())

	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, s.StatsTitle).Bold()
		ui.Spacer(c)
		if ui.Button(c, s.StatsExportJSON).Icon(icons.Copy).Small().Outline().Disabled(summary.Total == 0).Clicked() {
			c.After(func() {
				raw, err := stats.ExportJSON(summary)
				if err != nil {
					a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
					return
				}
				if err := app.SetClipboardText(string(raw)); err != nil {
					a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
					return
				}
				a.Toast(s.StatsExportCopied, "", ui.ToastSuccess)
			})
		}
		if ui.Button(c, s.StatsExportCSV).Icon(icons.Download).Small().Outline().Disabled(summary.Total == 0).Clicked() {
			c.After(func() {
				csvText, err := stats.ExportCSV(summary)
				if err != nil {
					a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
					return
				}
				if err := app.SetClipboardText(csvText); err != nil {
					a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
					return
				}
				a.Toast(s.StatsExportCopied, "", ui.ToastSuccess)
			})
		}
	})

	if summary.Total == 0 {
		ui.Column(c).FillWidth().Grow(1).Center().Gap(Space3).Children(func() {
			ui.Icon(c, icons.Activity).Size(2*Space6, 2*Space6).Color(theme.MutedForeground)
			ui.Paragraph(c, s.StatsEmpty, 0).Muted()
		})
		return
	}

	ui.Scroll(c).FillWidth().Grow(1).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(Space4).Children(func() {
			// KPI cards row
			ui.Row(c).FillWidth().Gap(Space3).Children(func() {
				statsMetricCard(c.Key("kpi-total"), s.StatsTotal, strconv.Itoa(summary.Total), theme.Foreground)
				statsMetricCard(c.Key("kpi-rate"), s.StatsSuccessRate, fmt.Sprintf("%.1f%%", summary.SuccessRate), theme.Success)
				statsMetricCard(c.Key("kpi-avg"), s.StatsAvgLatency, formatStatsDuration(summary.AvgMs), theme.Primary)
				statsMetricCard(c.Key("kpi-p95"), s.StatsP95, formatStatsDuration(summary.P95Ms), theme.Primary)
				statsMetricCard(c.Key("kpi-size"), s.StatsTotalSize, formatStatsBytes(summary.TotalBytes), theme.Foreground)
			})

			// Status distribution & latency percentiles
			ui.Row(c).FillWidth().Gap(Space4).Children(func() {
				ui.Column(c).Basis(0).Grow(1).MinWidth(0).Children(func() {
					studioCard(c, s.StatsStatusDist, icons.Layers, func() {
						studioDetail(c, "2xx", strconv.Itoa(summary.Success2xx))
						studioDetail(c, "3xx", strconv.Itoa(summary.Redirect3xx))
						studioDetail(c, "4xx", strconv.Itoa(summary.Client4xx))
						studioDetail(c, "5xx", strconv.Itoa(summary.Server5xx))
						studioDetail(c, a.S.History.Error, strconv.Itoa(summary.NetworkErr))
					})
				})
				ui.Column(c).Basis(0).Grow(1).MinWidth(0).Children(func() {
					studioCard(c, s.StatsLatencyDist, icons.Timer, func() {
						studioDetail(c, s.StatsMinMax, formatStatsDuration(summary.MinMs)+" / "+formatStatsDuration(summary.MaxMs))
						studioDetail(c, s.StatsP50, formatStatsDuration(summary.P50Ms))
						studioDetail(c, s.StatsP90, formatStatsDuration(summary.P90Ms))
						studioDetail(c, s.StatsP95, formatStatsDuration(summary.P95Ms))
						studioDetail(c, s.StatsP99, formatStatsDuration(summary.P99Ms))
						studioDetail(c, s.StatsAvgSize, formatStatsBytes(summary.AvgBytes))
					})
				})
			})

			// Latency buckets & error categories
			ui.Row(c).FillWidth().Gap(Space4).Children(func() {
				ui.Column(c).Basis(0).Grow(1).MinWidth(0).Children(func() {
					studioCard(c, s.StatsLatencyBuckets, icons.Clock, func() {
						for i, b := range summary.Buckets {
							ui.Row(c.KeyInt(i)).FillWidth().Gap(Space2).Children(func() {
								ui.Text(c, b.Label).Muted().Width(6 * Space4)
								ui.Text(c, strconv.Itoa(b.Count)).Bold()
							})
						}
					})
				})
				ui.Column(c).Basis(0).Grow(1).MinWidth(0).Children(func() {
					studioCard(c, s.StatsErrorCats, icons.TriangleAlert, func() {
						if len(summary.Errors) == 0 {
							ui.Text(c, s.StatsNoErrors).Muted()
							return
						}
						for i, e := range summary.Errors {
							ui.Row(c.KeyInt(i)).FillWidth().Gap(Space2).Children(func() {
								ui.Text(c, e.Category).Color(theme.Danger).Width(6 * Space4)
								ui.Text(c, strconv.Itoa(e.Count)).Bold()
							})
						}
					})
				})
			})
		})
	})
}

func statsMetricCard(c ui.C, label, value string, color ui.Color) {
	theme := c.Theme()
	ui.Column(c).Basis(0).Grow(1).MinWidth(0).Pad(Space3).Gap(Space1).
		Background(theme.Card).Border(1, theme.Border).Radius(theme.Metrics.RadiusSurface).Children(func() {
		ui.Text(c, label).Muted().FontSize(theme.Metrics.FontSizeS).Ellipsis()
		ui.Text(c, value).Bold().FontSize(theme.Metrics.FontSizeL).Color(color).Ellipsis()
	})
}

func formatStatsDuration(ms float64) string {
	switch {
	case ms >= 60000:
		return fmt.Sprintf("%.1f min", ms/60000)
	case ms >= 1000:
		return fmt.Sprintf("%.1f s", ms/1000)
	default:
		return fmt.Sprintf("%.0f ms", ms)
	}
}

func formatStatsBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.2f MiB", float64(n)/float64(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
