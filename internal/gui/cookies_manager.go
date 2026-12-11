package gui

import (
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/ui"
)

type cookieManagerState struct {
	open     bool
	filter   string
	editing  bool
	domain   string
	path     string
	name     string
	value    string
	secure   bool
	httpOnly bool
	err      string
}

func (a *App) cookieManagerButton(c ui.C) {
	if ui.Button(c, a.S.P1.CookiesManager).Icon(icons.Cookie).Small().Outline().Clicked() {
		a.ensureP1().cookiesUI.open = true
	}
}

func (a *App) cookieManagerDialog(c ui.C) {
	p := a.ensureP1()
	cm := &p.cookiesUI
	if !cm.open {
		return
	}
	s := &a.S.P1
	theme := c.Theme()

	ui.ModalWith(c, &cm.open, s.CookiesManagerTitle, ui.ModalSpec{Width: Space6 * 28, Height: Space6 * 22}, func() {
		ui.Column(c).Fill().Gap(Space3).Children(func() {
			ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				ui.TextField(c, &cm.filter, s.CookiesFilter, s.CookiesFilter).Icon(icons.Search).Grow(1).MinWidth(0)
				if ui.Button(c, s.CookiesAdd).Icon(icons.Plus).Small().Shrink(0).Clicked() {
					cm.editing = true
					cm.domain, cm.path, cm.name, cm.value = "", "/", "", ""
					cm.secure, cm.httpOnly, cm.err = false, false, ""
				}
				if ui.Button(c, s.CookiesClearAll).Icon(icons.Trash2).Small().Destructive().Shrink(0).Disabled(len(p.cookies.List()) == 0).Clicked() {
					c.After(func() { _ = p.cookies.ClearAll() })
				}
			})

			if cm.editing {
				ui.Column(c).FillWidth().Pad(Space3).Gap(Space2).Background(theme.Muted).Radius(theme.Metrics.RadiusControl).Children(func() {
					ui.Row(c).FillWidth().Gap(Space2).Children(func() {
						ui.TextField(c, &cm.domain, s.CookiesDomain, "example.com").Grow(2)
						ui.TextField(c, &cm.path, s.CookiesPath, "/").Grow(1)
					})
					ui.Row(c).FillWidth().Gap(Space2).Children(func() {
						ui.TextField(c, &cm.name, s.CookiesName, "session").Grow(1)
						ui.TextField(c, &cm.value, s.CookiesValue, "value").Grow(2)
					})
					ui.Row(c).FillWidth().Gap(Space3).Items(ui.Center).Children(func() {
						ui.Checkbox(c, &cm.secure, s.CookiesSecure)
						ui.Checkbox(c, &cm.httpOnly, s.CookiesHTTPOnly)
						ui.Spacer(c)
						if ui.Button(c, s.CookiesCancel).Small().Outline().Clicked() {
							cm.editing = false
							cm.err = ""
						}
						if ui.Button(c, s.CookiesSave).Icon(icons.Check).Small().Clicked() {
							c.After(func() {
								if err := p.cookies.Upsert(model.Cookie{
									Domain:   cm.domain,
									Path:     cm.path,
									Name:     cm.name,
									Value:    cm.value,
									Secure:   cm.secure,
									HTTPOnly: cm.httpOnly,
								}); err != nil {
									cm.err = s.CookiesInvalid
									return
								}
								cm.editing = false
								cm.err = ""
							})
						}
					})
					if cm.err != "" {
						ui.Text(c, cm.err).Color(theme.Danger).FontSize(theme.Metrics.FontSizeS)
					}
				})
			}

			query := strings.ToLower(strings.TrimSpace(cm.filter))
			list := p.cookies.List()
			ui.Scroll(c).FillWidth().Grow(1).Scrollbars().Children(func() {
				ui.Column(c).FillWidth().Gap(Space1).Children(func() {
					shown := 0
					for _, ck := range list {
						item := ck
						if query != "" && !strings.Contains(strings.ToLower(item.Domain), query) && !strings.Contains(strings.ToLower(item.Name), query) {
							continue
						}
						shown++
						rowKey := "ck-" + item.Domain + "|" + item.Path + "|" + item.Name
						ui.Row(c.Key(rowKey)).FillWidth().Pad(Space2).Gap(Space2).Items(ui.Center).
							Background(theme.Card).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
								ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
									ui.Text(c, item.Name).Bold().Ellipsis()
									ui.Text(c, item.Domain+item.Path).Muted().FontSize(theme.Metrics.FontSizeS).Ellipsis()
									if item.Secure {
										ui.Text(c, s.CookiesSecure).FontSize(theme.Metrics.FontSizeS).Color(theme.Primary)
									}
									if item.HTTPOnly {
										ui.Text(c, s.CookiesHTTPOnly).FontSize(theme.Metrics.FontSizeS).Muted()
									}
								})
								ui.Text(c, item.Value).Mono().FontSize(theme.Metrics.FontSizeS).Ellipsis()
							})
							if ui.Button(c, s.CookiesEdit).Icon(icons.Pencil).Small().IconOnly().Ghost().Clicked() {
								cm.editing = true
								cm.domain, cm.path, cm.name, cm.value = item.Domain, item.Path, item.Name, item.Value
								cm.secure, cm.httpOnly, cm.err = item.Secure, item.HTTPOnly, ""
							}
							if ui.Button(c, s.CookiesDelete).Icon(icons.Trash2).Small().IconOnly().Ghost().Color(theme.Danger).Clicked() {
								c.After(func() {
									_ = p.cookies.Delete(item.Domain, item.Path, item.Name)
								})
							}
						})
					}
					if shown == 0 {
						ui.Text(c, s.CookiesEmpty).Muted().Pad(Space4)
					}
				})
			})
		})
	}, func() {
		if ui.Button(c, a.S.Settings.Close).Outline().Clicked() {
			cm.open = false
		}
	})
}
