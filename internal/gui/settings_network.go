package gui

import (
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/mtls"
	"github.com/vivaui/viva/ui"
)

type proxySettingsUIState struct {
	loaded   bool
	proxyURL string
	noProxy  string
}

type mtlsUIState struct {
	addOpen bool
	host    string
	port    string
	certPEM string
	keyPEM  string
	caPEM   string
	note    string
	err     string
}

// p1RequestSettings renders P1 network/script settings cards inside Settings -> Requests.
func (a *App) p1RequestSettings(c ui.C) {
	p := a.ensureP1()
	s := &a.S.P1
	current := a.Svc.Settings.Get()

	if !p.proxyUI.loaded {
		p.proxyUI.proxyURL = current.ProxyURL
		p.proxyUI.noProxy = current.NoProxy
		p.proxyUI.loaded = true
	}

	settingsCard(c, a.S.Scripts.Title, func() {
		persist := current.PersistScriptVars
		settingsRow(c, s.PersistScriptVars, s.PersistScriptVarsDesc, func() {
			if settingsSwitch(c, &persist, "").Label(s.PersistScriptVars).Changed() {
				current.PersistScriptVars = persist
				a.saveSettingsAfter(c, current)
			}
		})
	})
	settingsCard(c, s.CookiesSection, func() {
		persistCookies := current.PersistentCookies
		settingsRow(c, s.CookiesPersistent, s.CookiesPersistentDesc, func() {
			if settingsSwitch(c, &persistCookies, "").Label(s.CookiesPersistent).Changed() {
				current.PersistentCookies = persistCookies
				a.saveSettingsAfter(c, current)
			}
		})
		ui.Divider(c)
		settingsRow(c, s.CookiesStored, s.CookiesManageDesc, func() {
			if ui.Button(c, s.CookiesManager).Icon(icons.Cookie).Outline().Clicked() {
				p.cookiesUI.open = true
			}
		})
	})

	// Global Proxy settings card
	settingsCard(c, s.ProxySection, func() {
		ui.Column(c).FillWidth().Gap(Space2).PadY(Space2).Children(func() {
			ui.Wrap(c, s.ProxySaveHint).FillWidth().Muted().FontSize(c.Theme().Metrics.FontSizeS)
			ui.Text(c, s.ProxyURL)
			ui.Wrap(c, s.ProxyURLDesc).Muted().FontSize(c.Theme().Metrics.FontSizeS).FillWidth()
			ui.TextField(c, &p.proxyUI.proxyURL, s.ProxyURL, s.ProxyURLHint).FillWidth()

			ui.Text(c, s.NoProxy)
			ui.Wrap(c, s.NoProxyDesc).Muted().FontSize(c.Theme().Metrics.FontSizeS).FillWidth()
			ui.TextField(c, &p.proxyUI.noProxy, s.NoProxy, s.NoProxyHint).FillWidth()

			dirty := strings.TrimSpace(p.proxyUI.proxyURL) != strings.TrimSpace(current.ProxyURL) ||
				strings.TrimSpace(p.proxyUI.noProxy) != strings.TrimSpace(current.NoProxy)
			ui.Row(c).FillWidth().Items(ui.Center).Gap(Space3).Children(func() {
				status, color := s.ProxySaved, c.Theme().MutedForeground
				if dirty {
					status, color = s.ProxyUnsaved, a.palette.Warning
				}
				ui.Wrap(c, status).Grow(1).MinWidth(0).FontSize(c.Theme().Metrics.FontSizeS).Color(color)
				if ui.Button(c, a.S.Settings.Save).Icon(icons.Check).Disabled(!dirty).Clicked() {
					next := current
					next.ProxyURL = strings.TrimSpace(p.proxyUI.proxyURL)
					next.NoProxy = strings.TrimSpace(p.proxyUI.noProxy)
					a.saveSettingsAfter(c, next)
				}
			})
		})
	})

	// Client Certificates (mTLS) card
	settingsCard(c, s.CertsSection, func() {
		theme := c.Theme()
		ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).PadY(Space1).Children(func() {
			ui.Wrap(c, s.CertsDesc).Muted().FontSize(theme.Metrics.FontSizeS).Grow(1)
			if ui.Button(c, s.CertsAdd).Icon(icons.Plus).Outline().Clicked() {
				p.mtlsUI = mtlsUIState{addOpen: true}
			}
		})
		certs := p.certs.List()
		if len(certs) == 0 {
			ui.Text(c, s.CertsEmpty).Muted().FontSize(theme.Metrics.FontSizeS).PadY(Space2)
			return
		}
		for _, cert := range certs {
			entry := cert
			ui.Divider(c)
			ui.Row(c.Key("cert-" + entry.ID)).FillWidth().Gap(Space2).PadY(Space2).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.LockKeyhole).Size(Space4, Space4).Color(theme.Primary)
				ui.Column(c).Grow(1).Gap(Space1).Children(func() {
					target := entry.Host
					if entry.Port != "" {
						target += ":" + entry.Port
					}
					ui.Text(c, target).Bold().Ellipsis()
					detail := s.CertPrivateHint
					if entry.Note != "" {
						detail = entry.Note + " · " + detail
					}
					ui.Text(c, detail).Muted().FontSize(theme.Metrics.FontSizeS).Ellipsis()
				})
				enabled := entry.Enabled
				if settingsSwitch(c, &enabled, "").Label(s.CertEnabled + " " + entry.Host).Changed() {
					c.After(func() {
						entry.Enabled = enabled
						if _, err := p.certs.Upsert(entry); err != nil {
							a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
						}
					})
				}
				if ui.Button(c, s.CertDelete).Icon(icons.Trash2).Ghost().Color(theme.Danger).Clicked() {
					c.After(func() {
						if err := p.certs.Delete(entry.ID); err != nil {
							a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
						}
					})
				}
			})
		}
	})
}

func (a *App) mtlsAddDialog(c ui.C) {
	p := a.ensureP1()
	m := &p.mtlsUI
	if !m.addOpen {
		return
	}
	s := &a.S.P1
	ui.ModalWith(c, &m.addOpen, s.CertsAdd, ui.ModalSpec{Width: Space6 * 22}, func() {
		ui.Column(c).Gap(Space2).Children(func() {
			ui.Row(c).FillWidth().Gap(Space2).Children(func() {
				ui.Column(c).Grow(2).Gap(Space1).Children(func() {
					ui.Text(c, s.CertHost).FontSize(c.Theme().Metrics.FontSizeS)
					ui.TextField(c, &m.host, s.CertHost, s.CertHostHint).FillWidth()
				})
				ui.Column(c).Grow(1).Gap(Space1).Children(func() {
					ui.Text(c, s.CertPort).FontSize(c.Theme().Metrics.FontSizeS)
					ui.TextField(c, &m.port, s.CertPort, s.CertPortHint).FillWidth()
				})
			})
			ui.Text(c, s.CertPEM).FontSize(c.Theme().Metrics.FontSizeS)
			ui.TextArea(c, &m.certPEM, s.CertPEM, s.CertPEMHint).Mono().FillWidth().Height(Space6 * 3)
			ui.Text(c, s.CertKeyPEM).FontSize(c.Theme().Metrics.FontSizeS)
			ui.TextArea(c, &m.keyPEM, s.CertKeyPEM, s.CertKeyPEMHint).Mono().FillWidth().Height(Space6 * 3)
			ui.Text(c, s.CertCAPEM).FontSize(c.Theme().Metrics.FontSizeS)
			ui.TextField(c, &m.caPEM, s.CertCAPEM, s.CertCAPEMHint).FillWidth()
			ui.Text(c, s.CertNote).FontSize(c.Theme().Metrics.FontSizeS)
			ui.TextField(c, &m.note, s.CertNote, "").FillWidth()
			if m.err != "" {
				ui.Wrap(c, m.err).Color(c.Theme().Danger).FillWidth()
			}
		})
	}, func() {
		if ui.Button(c, a.S.Settings.Cancel).Outline().Clicked() {
			m.addOpen = false
		}
		if ui.Button(c, a.S.Settings.Save).Icon(icons.Check).Clicked() {
			c.After(func() {
				_, err := p.certs.Upsert(mtls.CertEntry{
					Host:    m.host,
					Port:    m.port,
					CertPEM: m.certPEM,
					KeyPEM:  m.keyPEM,
					CAPEM:   m.caPEM,
					Note:    m.note,
					Enabled: true,
				})
				if err != nil {
					m.err = err.Error()
					return
				}
				m.addOpen = false
				m.err = ""
				a.Toast(s.CertSaved, "", ui.ToastSuccess)
			})
		}
	})
}

// requestProxyControls renders per-request proxy override inputs in Request -> Settings.
func (a *App) requestProxyControls(c ui.C, t *Tab) {
	s := &a.S.P1
	options := &t.Request.Options
	ui.Divider(c)
	ui.Column(c).FillWidth().Gap(Space1).Children(func() {
		ui.Text(c, s.RequestProxy).Bold()
		if ui.TextField(c, &options.ProxyURL, s.RequestProxy, s.RequestProxyHint).FillWidth().Changed() {
			t.Dirty = true
		}
		ui.Text(c, s.RequestNoProxy).Bold()
		if ui.TextField(c, &options.NoProxy, s.RequestNoProxy, s.RequestNoProxyHint).FillWidth().Changed() {
			t.Dirty = true
		}
	})
}
