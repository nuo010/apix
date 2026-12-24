package gui

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/netlog"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// netlogLine is one row of the per-send network log: a summary note or a
// timed transport event.
type netlogLine struct {
	icon    gfx.Icon
	color   ui.Color
	tag     string
	text    string
	at      time.Duration
	elapsed time.Duration
	timed   bool
}

// responseNetlogView shows the transport log of this tab's last send, with
// log / request / response sub-views like a desktop HTTP client.
func (a *App) responseNetlogView(c ui.C, t *Tab, v *responseView) {
	ev, ok := a.ensureP1().netlog.Get(t.netlogID)
	if !ok {
		a.responseEmpty(c, icons.Activity, a.S.Response.Netlog.Empty)
		return
	}
	theme, l := c.Theme(), &a.S.Response.Netlog
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(Space3).Children(func() {
		ui.Column(c).Width(Space6 * 3).Shrink(0).Gap(Space1).FocusGroup(ui.FocusVertical).Children(func() {
			for i, label := range []string{l.Log, l.Request, l.Response} {
				tab := ui.TabBase(c.KeyInt(i), &v.netlogTab, i, label).FillWidth().PadX(Space2).PadY(Space1).
					Radius(theme.Metrics.RadiusControl).
					Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
				if v.netlogTab == i {
					tab.Background(theme.Accent)
				}
				tab.Children(func() {
					text := ui.Text(c, label).FontSize(theme.Metrics.FontSizeS)
					if v.netlogTab == i {
						text.Color(theme.AccentForeground).Bold()
					} else {
						text.Muted()
					}
				})
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			switch v.netlogTab {
			case 1:
				a.responseNetlogRequest(c, v, ev)
			case 2:
				a.responseNetlogResponse(c, v, ev)
			default:
				a.responseNetlogLines(c, ev)
			}
		})
	})
}

func (a *App) responseNetlogLines(c ui.C, ev netlog.Event) {
	theme := c.Theme()
	lines := a.netlogLines(ev)
	ui.Scroll(c).FillWidth().Grow(1).MinWidth(0).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(Space1).Pad(Space1).Children(func() {
			for i, line := range lines {
				ui.Row(c.KeyInt(i)).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
					ui.Icon(c, line.icon).Size(compactIconSize, compactIconSize).Color(line.color)
					if line.tag != "" {
						ui.Text(c, line.tag).Bold().FontSize(theme.Metrics.FontSizeS).Color(line.color).Shrink(0)
					}
					if line.timed {
						ui.Text(c, fmt.Sprintf(a.S.Response.Netlog.Offset, formatNetDuration(line.at))).
							Mono().FontSize(theme.Metrics.FontSizeS).Muted().Width(Space6 * 4).Shrink(0)
					}
					message := line.text
					if line.elapsed > 0 {
						elapsed := fmt.Sprintf(a.S.Response.Netlog.Elapsed, formatNetDuration(line.elapsed))
						if message == "" {
							message = elapsed
						} else {
							message += ", " + elapsed
						}
					}
					ui.Wrap(c, message).Grow(1).MinWidth(0).Mono().FontSize(theme.Metrics.FontSizeS)
				})
			}
			ui.Divider(c)
			for _, group := range []struct {
				key, title string
				headers    []model.KV
			}{
				{"request", a.S.P1.NetLogRequestHeaders, ev.RequestHeaders},
				{"response", a.S.P1.NetLogResponseHeaders, ev.ResponseHeaders},
			} {
				ui.Column(c.Key(group.key)).FillWidth().Gap(Space1).Children(func() {
					ui.Text(c, group.title).Bold().FontSize(theme.Metrics.FontSizeS)
					ui.Paragraph(c, formatHeaderLines(group.headers, a.S.P1.NetLogNoHeaders), 0).FillWidth().Mono().FontSize(theme.Metrics.FontSizeS)
				})
			}
			a.netlogBodyView(c.Key("sent-body"), a.S.Response.Netlog.RequestBody, ev.RequestBody, ev.RequestBodyBytes, ev.RequestBodyTruncated, ev.RequestBodyBinary)
			a.netlogBodyView(c.Key("received-body"), a.S.Response.Netlog.ResponseBody, ev.ResponseBody, ev.Size, ev.ResponseBodyTruncated, ev.ResponseBodyBinary)
		})
	})
}

func (a *App) netlogLines(ev netlog.Event) []netlogLine {
	l := &a.S.Response.Netlog
	theme := &a.theme
	opts := ev.Options
	toggle := func(on bool) string {
		if on {
			return l.Enabled
		}
		return l.Disabled
	}
	proxy := ev.ProxyUsed
	if proxy == "" {
		proxy = l.Direct
	}
	host := ev.URL
	if u, err := url.Parse(ev.URL); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	bodyLabel := a.requestBodyModeLabel(ev.BodyMode)
	protocol := a.S.Request.HTTPVersionAuto
	switch opts.HTTPVersion {
	case model.HTTPVersion11:
		protocol = a.S.Request.HTTPVersion11
	case model.HTTPVersion2:
		protocol = a.S.Request.HTTPVersion2
	}
	timeout := l.NoTimeout
	if opts.TimeoutMs != model.NoTimeout {
		timeout = fmt.Sprintf(l.Timeout, opts.TimeoutMs/1000)
	}
	lines := []netlogLine{
		{icon: icons.Info, color: theme.MutedForeground, tag: l.Prepared},
		{icon: icons.FilePlus, color: theme.MutedForeground, text: fmt.Sprintf(l.BodyType, bodyLabel)},
		{icon: icons.Hash, color: theme.MutedForeground, text: fmt.Sprintf(l.QueryCount, ev.EnabledParams, ev.TotalParams)},
		{icon: icons.RefreshCw, color: theme.MutedForeground, text: fmt.Sprintf(l.RedirectCookie, toggle(opts.FollowRedirects != model.ToggleOff), toggle(ev.CookieManaged))},
		{icon: icons.LockKeyhole, color: theme.MutedForeground, text: fmt.Sprintf(l.TLSTimeout, toggle(ev.TLSVerified), timeout)},
		{icon: icons.Globe, color: theme.MutedForeground, text: fmt.Sprintf(l.ProtocolPreference, protocol)},
		{icon: icons.Globe, color: theme.MutedForeground, text: fmt.Sprintf(l.ProxyLine, proxy)},
		{icon: icons.Play, color: theme.Primary, tag: l.Start, text: string(ev.Method) + " " + ev.URL, timed: true},
	}
	for _, hop := range ev.Redirects {
		lines = append(lines, netlogLine{icon: icons.RefreshCw, color: theme.MutedForeground, tag: l.Redirected,
			text: strings.TrimSpace(fmt.Sprintf("%d %s %s · %s", hop.StatusCode, hop.Method, hop.Target, responseRedirectReason(hop.Reason, i18n.ResponseRedirectsFor(a.S.Lang)))), elapsed: hop.Duration})
	}
	phase := func(kind model.PhaseKind) (model.Phase, bool) {
		for _, p := range ev.Timeline {
			if p.Kind == kind {
				return p, true
			}
		}
		return model.Phase{}, false
	}
	if !ev.Conn.Reused {
		if p, ok := phase(model.PhaseDNS); ok {
			lines = append(lines,
				netlogLine{icon: icons.Search, color: a.palette.CodeNumber, tag: l.DNSStart, text: host, at: p.Start, timed: true},
				netlogLine{icon: icons.Search, color: a.palette.CodeNumber, tag: l.DNSDone,
					text: fmt.Sprintf(l.DNSAddrs, host, strings.Join(ev.Conn.DNSAddrs, ", ")), at: p.Start + p.Duration, elapsed: p.Duration, timed: true})
		}
		if p, ok := phase(model.PhaseConnect); ok {
			target := host
			if ev.Conn.RemoteAddr != "" {
				target = host + "/" + ev.Conn.RemoteAddr
			}
			lines = append(lines, netlogLine{icon: icons.Link, color: a.palette.Get, tag: l.ConnectStart,
				text: fmt.Sprintf(l.ConnectVia, target, proxy), at: p.Start, timed: true},
				netlogLine{icon: icons.Link, color: a.palette.Get, tag: l.ConnectDone, at: p.Start + p.Duration, elapsed: p.Duration, timed: true})
		}
		if p, ok := phase(model.PhaseTLS); ok {
			lines = append(lines,
				netlogLine{icon: icons.LockKeyhole, color: a.palette.CodeKey, tag: l.TLSStart, at: p.Start, timed: true},
				netlogLine{icon: icons.LockKeyhole, color: a.palette.CodeKey, tag: l.TLSDone,
					text: fmt.Sprintf(l.TLSDetail, ev.Conn.TLSVersion, ev.Conn.TLSCipher), at: p.Start + p.Duration, elapsed: p.Duration, timed: true},
				netlogLine{icon: icons.Fingerprint, color: theme.MutedForeground, text: fmt.Sprintf(l.CertCheck, toggle(ev.TLSVerified))})
		}
	}
	if p, ok := phase(model.PhaseSend); ok {
		connKind := l.NewConn
		if ev.Conn.Reused {
			connKind = l.Reused
		}
		lines = append(lines,
			netlogLine{icon: icons.Link, color: a.palette.Get, tag: l.GotConn,
				text: fmt.Sprintf(l.ConnDetail, connKind, proxy, ev.Proto, ev.Conn.LocalAddr, ev.Conn.RemoteAddr),
				at:   p.Start, elapsed: p.Start, timed: true},
			netlogLine{icon: icons.Send, color: a.palette.Post, tag: l.Sent, at: p.Start + p.Duration, elapsed: p.Duration, timed: true})
	}
	if p, ok := phase(model.PhaseWait); ok {
		lines = append(lines, netlogLine{icon: icons.Clock, color: a.palette.Warning, tag: l.FirstByte, at: p.Start + p.Duration, elapsed: p.Duration, timed: true})
	}
	if ev.Status != "" {
		at := ev.Duration
		if p, ok := phase(model.PhaseDownload); ok {
			at = p.Start
		}
		lines = append(lines, netlogLine{icon: icons.Info, color: a.palette.StatusColor(theme, ev.StatusCode),
			tag: l.ResponseReceived, text: strings.TrimSpace(ev.Proto + " " + ev.Status), at: at, timed: true})
	}
	if p, ok := phase(model.PhaseDownload); ok {
		lines = append(lines, netlogLine{icon: icons.Download, color: a.palette.CodeString, tag: l.DownloadDone,
			text: format.ByteSize(ev.Size), at: p.Start + p.Duration, elapsed: p.Duration, timed: true})
	}
	tag, status, icon, color := l.Done, ev.Status, icons.CircleCheck, a.palette.StatusColor(theme, ev.StatusCode)
	if ev.Error != "" {
		tag, status, icon, color = l.Failed, ev.Error, icons.X, theme.Danger
	}
	lines = append(lines, netlogLine{icon: icon, color: color,
		tag: tag, text: status, at: ev.Duration, elapsed: ev.Duration, timed: true})
	return lines
}

func (a *App) responseNetlogRequest(c ui.C, v *responseView, ev netlog.Event) {
	theme, s := c.Theme(), &a.S.P1
	rows := netlogHeaderRows(ev.RequestHeaders)
	ui.Scroll(c).FillWidth().Grow(1).MinWidth(0).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			ui.Row(c).Gap(Space2).Items(ui.Center).Children(func() {
				a.MethodBadge(c, ev.RequestMethod)
				ui.Wrap(c, ev.RequestURL).Grow(1).MinWidth(0).Mono().FontSize(theme.Metrics.FontSizeS)
			})
			if ev.ProxyUsed != "" {
				studioDetail(c, s.NetLogProxy, ev.ProxyUsed)
			}
			ui.Text(c, s.NetLogRequestHeaders).Bold().FontSize(theme.Metrics.FontSizeS)
			if !ev.RequestHeadersObserved && len(rows) > 0 {
				ui.Wrap(c, a.S.Response.Netlog.HeaderEstimate).Muted().FontSize(theme.Metrics.FontSizeS)
			}
			a.netlogHeaderTable(c, &v.netlogReqTable, rows, "netlog-req-rows")
			a.netlogBodyView(c, a.S.Response.Netlog.RequestBody, ev.RequestBody, ev.RequestBodyBytes, ev.RequestBodyTruncated, ev.RequestBodyBinary)
		})
	})
}

func (a *App) responseNetlogResponse(c ui.C, v *responseView, ev netlog.Event) {
	theme, s := c.Theme(), &a.S.P1
	rows := netlogHeaderRows(ev.ResponseHeaders)
	ui.Scroll(c).FillWidth().Grow(1).MinWidth(0).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			ui.Row(c).Gap(Space2).Items(ui.Center).Children(func() {
				statusDot(c, a.palette.StatusColor(theme, ev.StatusCode))
				ui.Text(c, ev.Status).Color(a.palette.StatusColor(theme, ev.StatusCode)).FontSize(theme.Metrics.FontSizeS)
				ui.Text(c, ev.Proto).Muted().FontSize(theme.Metrics.FontSizeS)
				ui.Text(c, formatNetDuration(ev.Duration)).Muted().FontSize(theme.Metrics.FontSizeS)
				ui.Text(c, format.ByteSize(ev.Size)).Muted().FontSize(theme.Metrics.FontSizeS)
			})
			if ev.Error != "" {
				ui.Paragraph(c, ev.Error, 0).FillWidth().Color(theme.Danger).Mono().FontSize(theme.Metrics.FontSizeS)
			}
			ui.Text(c, s.NetLogResponseHeaders).Bold().FontSize(theme.Metrics.FontSizeS)
			a.netlogHeaderTable(c, &v.netlogRespTable, rows, "netlog-resp-rows")
			a.netlogBodyView(c, a.S.Response.Netlog.ResponseBody, ev.ResponseBody, ev.Size, ev.ResponseBodyTruncated, ev.ResponseBodyBinary)
		})
	})
}

func (a *App) netlogBodyView(c ui.C, title, body string, size int64, truncated, binary bool) {
	labels, sizeS := a.S.Response.Netlog, c.Theme().Metrics.FontSizeS
	ui.Column(c).FillWidth().Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
			ui.Text(c, title).Bold().FontSize(sizeS)
			if body != "" && ui.Button(c, a.S.Response.Copy).Small().Ghost().Icon(icons.Copy).Clicked() {
				a.responseCopy(c, body)
			}
		})
		switch {
		case binary:
			ui.Text(c, fmt.Sprintf(labels.BinaryBody, format.ByteSize(size))).Muted().FontSize(sizeS)
		case body != "":
			ui.Paragraph(c, body, 0).FillWidth().Mono().FontSize(sizeS)
		default:
			ui.Text(c, labels.NoBody).Muted().FontSize(sizeS)
		}
		if truncated {
			ui.Wrap(c, labels.BodyLimited).Muted().FontSize(sizeS)
		}
	})
}

func netlogHeaderRows(headers []model.KV) ui.TableRows {
	rows := make(ui.TableRows, 0, len(headers))
	for _, h := range headers {
		if h.Disabled || h.Key == "" {
			continue
		}
		rows = append(rows, []string{h.Key, h.Value})
	}
	return rows
}

func (a *App) netlogHeaderTable(c ui.C, state *ui.TableState, rows ui.TableRows, part string) {
	theme := c.Theme()
	if len(rows) == 0 {
		ui.Text(c, a.S.P1.NetLogNoHeaders).Muted().FontSize(theme.Metrics.FontSizeS)
		return
	}
	table := ui.Table(c, state, ui.TableSpec{
		Rows:        ui.ID(c.Part(part)).Scope(),
		Headers:     []string{a.S.Response.HeaderName, a.S.Response.HeaderValue},
		Columns:     []components.TableColumn{{Width: Space6 * 10}, {}},
		Source:      &rows,
		RowHeight:   theme.Metrics.ControlHeight,
		FontSize:    theme.Metrics.FontSizeS,
		CellPadding: Space2,
		FitHeadings: true,
	}).FillWidth().Height(float32(len(rows)+1)*theme.Metrics.ControlHeight).
		Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Clip()
	if row, ok := table.RowClicked(); ok {
		state.Select(row)
	}
	a.responseTableCopyMenu(c, table, state, rows)
}
