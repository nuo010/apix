package gui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/mcp"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/update"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const settingsVersion = update.Current

// The settings dialog stays inset from the window. The nav is only as wide as
// the longest section name; the content column holds the rows. Its layer sits
// under the default modal layer (widget base + 2) so update, sync, and cookie
// dialogs open above it.
const (
	settingsDialogWidth  float32 = Space6 * 36
	settingsDialogHeight float32 = Space6 * 26
	settingsNavWidth             = Space6 * 7
	settingsContentPad           = Space3
	settingsDialogLayer  uint16  = 11
	defaultModalLayer    uint16  = 12
)

func settingsDialogSize(bounds gfx.Rect) (width, height float32) {
	width = min(settingsDialogWidth, max(bounds.Width-32, 1))
	height = min(settingsDialogHeight, max(bounds.Height-32, 1))
	return width, height
}

// settingsDialogBodyHeight is the dialog body under the title and above the
// empty footer, so the section list can scroll instead of being clipped.
func settingsDialogBodyHeight(metrics gfx.Metrics, dialogHeight float32) float32 {
	padding := metrics.PadSurface + metrics.GapItem
	header := metrics.FontSizeM + 3
	body := dialogHeight - 2*padding - header - metrics.ControlHeight - metrics.GapItem*6
	return max(body, metrics.ControlHeight*4)
}

type closeWindowChoice uint8

const (
	closeWindowTray closeWindowChoice = iota
	closeWindowQuit
)

var closeWindowChoices = []closeWindowChoice{closeWindowTray, closeWindowQuit}

// settingsState holds the dialog's controls and folder-reveal effect.
type settingsState struct {
	open                                     bool
	dialogBody                               float32
	section                                  studioSettingsSection
	current                                  model.Settings
	language                                 i18n.Lang
	showRequestInspector                     bool
	allowMultipleInstances                   bool
	confirmCloseUnsaved                      bool
	showSystemTrayIcon                       bool
	closeWindow                              closeWindowChoice
	followRedirects, verifyTLS               bool
	timeout                                  int
	responseDisplay, responseDownload        requestNumberSetting
	responseLimitsDraft, responseLimitsSaved [2]int
	dir                                      string
	dirError                                 error
	reveal                                   *ui.EffectState[struct{}, string]
	check                                    func(context.Context) (update.Release, error)
	checking                                 *ui.EffectState[update.Release, string]
	checkingAuto                             bool
	startupCheckEnabled                      bool
	startupCheckStarted                      bool
	latest                                   update.Release
	checkError                               error
	checked                                  bool
	updateConfirm                            bool
	install                                  func(context.Context, func(update.InstallProgress)) error
	installing                               *ui.EffectState[struct{}, string]
	installMailbox                           *updateProgressMailbox
	installWake                              *ui.EffectState[struct{}, int]
	installProgress                          update.InstallProgress
	installHasProgress                       bool
	installProgressSeq                       int
	installError                             error
	quit                                     func()
	restartFailed                            bool
	sync                                     syncState
	previewFormat                            string
	previewLight, previewDark                string
	previewLabels                            [2]string
	railSwitchFormat                         string
	railSwitchLang                           i18n.Lang
	railSwitchLabels                         [railItemCount]string
	railVisible                              [railItemCount]bool
	diagnostics                              update.Diagnostics
	diagnosticsCached                        update.Diagnostics
	diagVersion, diagRuntime                 string
	diagReport                               string
}

type updateProgressMailbox struct {
	mu      sync.Mutex
	ready   chan struct{}
	latest  update.InstallProgress
	pending bool
	closed  bool
}

func newUpdateProgressMailbox() *updateProgressMailbox {
	return &updateProgressMailbox{ready: make(chan struct{}, 1)}
}

func (m *updateProgressMailbox) publish(progress update.InstallProgress) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	m.latest = progress
	m.pending = true
	select {
	case m.ready <- struct{}{}:
	default:
	}
}

func (m *updateProgressMailbox) drain(closed bool) (update.InstallProgress, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = m.closed || closed
	progress, changed := m.latest, m.pending
	m.pending = false
	select {
	case <-m.ready:
	default:
	}
	return progress, changed
}

func (a *App) ConfigureUpdates(quit func(), restartFailed bool) {
	a.settings.restartFailed = restartFailed
	a.settings.quit = func() {
		// Application.Quit bypasses the close request, so this is the last
		// moment the live window frame is still readable.
		a.rememberWindowGeometry()
		quit()
	}
}

// EnableStartupUpdateCheck starts a single background release check on the
// first paint. Tests leave it off so headless runs never hit the network.
func (a *App) EnableStartupUpdateCheck() {
	a.settings.startupCheckEnabled = true
}

func (a *App) startUpdateCheck(auto bool) {
	state := &a.settings
	if state.checking != nil {
		return
	}
	check := state.check
	if check == nil {
		check = func(ctx context.Context) (update.Release, error) { return update.Latest(ctx, nil, update.Feed) }
	}
	state.checked, state.checkError, state.latest = false, nil, update.Release{}
	state.checkingAuto = auto
	state.checking = ui.NewEffect[update.Release, string](check)
}

func (a *App) hasAvailableUpdate() bool {
	state := &a.settings
	return state.checked && state.checkError == nil && update.Newer(settingsVersion, state.latest.Version)
}

func (a *App) canInstallUpdate() bool {
	return a.settings.quit != nil
}

func (a *App) openUpdateDialog() {
	a.settings.updateConfirm = true
	a.settings.installError = nil
}

var settingsThemes = []string{"light", "dark", "system"}
var settingsFontSizes = []string{themes.FontSizeSmall, themes.FontSizeMedium, themes.FontSizeLarge}
var settingsHistoryLimits = []int{50, 100, 200, 500, 1000}
var settingsTimeouts = []int{10, 30, 60, 120, 300, model.NoTimeout}

func (a *App) declareSettingsEffects(c ui.C) {
	state := &a.settings
	if state.startupCheckEnabled && !state.startupCheckStarted {
		state.startupCheckStarted = true
		a.startUpdateCheck(true)
	}
	if state.reveal != nil {
		ui.Effect(c, state.reveal, state.dir)
		if _, err, ok := state.reveal.Take(); ok {
			state.reveal = nil
			if err != nil {
				a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
			}
		}
	}
	if state.checking != nil {
		ui.Effect(c, state.checking, update.Feed)
		if release, err, ok := state.checking.Take(); ok {
			auto := state.checkingAuto
			state.checking = nil
			state.checkingAuto = false
			state.latest, state.checkError, state.checked = release, err, true
			if !auto && a.hasAvailableUpdate() {
				a.openUpdateDialog()
			}
		}
	}
	if state.installing != nil {
		ui.Effect(c, state.installing, state.latest.Version)
		if _, err, ok := state.installing.Take(); ok {
			if state.installMailbox != nil {
				if progress, changed := state.installMailbox.drain(true); changed {
					state.installProgress = progress
					state.installHasProgress = true
				}
			}
			state.installing, state.installError = nil, err
			state.installMailbox, state.installWake = nil, nil
		} else if state.installWake != nil {
			if _, _, ok := state.installWake.Take(); ok {
				if progress, changed := state.installMailbox.drain(false); changed {
					state.installProgress = progress
					state.installHasProgress = true
				}
				state.installProgressSeq++
			}
			ui.Effect(c.Part("update-progress"), state.installWake, state.installProgressSeq)
		}
	}
	if state.restartFailed {
		state.restartFailed = false
		a.Toast(a.S.Settings.InstallFailed, a.S.Settings.UpdateRestored, ui.ToastError)
	}
	a.declareSync(c)
}

func (a *App) openSettings() { a.settings.open = true }

// settingsDialog declares the settings dialog and the dialogs it can open.
func (a *App) settingsDialog(c ui.C) {
	a.settingsModal(c)
	a.syncDialog(c)
	a.updateDialog(c)
}

func (a *App) settingsModal(c ui.C) {
	if !a.settings.open {
		return
	}
	width, height := settingsDialogSize(c.Bounds())
	a.settings.dialogBody = settingsDialogBodyHeight(c.Theme().Metrics, height)
	dialog := ui.Dialog(c, ui.DialogSpec{
		Title: a.S.Settings.Title, Width: width, Height: height, Layer: settingsDialogLayer,
		Scope: ui.ID(c.Key("settings-scope")), DismissID: ui.ID(c.Key("settings-dismiss")), CloseID: ui.ID(c.Key("settings-close")),
	}).Body(func() {
		metrics := c.Theme().Metrics
		pad := metrics.PadSurface + metrics.GapItem
		// The dialog title sits in an open header. This rule closes it, under the
		// close button and out to the side borders.
		ui.Slot(c).Absolute().Left(-pad).Right(-pad).Top(-(metrics.GapItem * 2)).Height(1).Background(c.Theme().Border)
		a.settingsPage(c)
	})
	if dialog.Dismissed() {
		a.settings.open = false
	}
}

func (a *App) updateDialog(c ui.C) {
	state, s := &a.settings, &a.S.Settings
	busy := state.installing != nil
	canInstall := a.canInstallUpdate()
	ui.ModalWith(c, &state.updateConfirm, s.UpdateConfirm, ui.ModalSpec{NoClose: busy}, func() {
		switch {
		case busy:
			a.updateInstallProgress(c)
		case state.installError != nil:
			message := state.installError.Error()
			if errors.Is(state.installError, update.ErrInstallLocation) {
				message = s.UpdateLocationUnsupported
			}
			ui.Wrap(c, s.InstallFailed+": "+message).Color(c.Theme().Danger)
		default:
			ui.Text(c, s.CurrentVersion+" v"+settingsVersion).Muted()
			if version := state.latest.Version; version != "" {
				ui.Text(c, s.UpdateAvailable+" v"+version).Color(c.Theme().Success)
			}
			a.updateReleaseNotes(c)
			if canInstall {
				ui.Wrap(c, s.RestartWarning)
			} else {
				ui.Wrap(c, s.UpdatePlatformUnsupported)
			}
		}
	}, func() {
		if busy {
			return
		}
		if ui.Button(c, s.Cancel).Outline().Clicked() {
			state.updateConfirm = false
		}
		if canInstall {
			if ui.Button(c, s.InstallUpdate).Icon(icons.Download).Clicked() {
				c.After(func() {
					install := state.install
					if install == nil {
						install = state.latest.InstallWithProgress
					}
					quit := state.quit
					mailbox := newUpdateProgressMailbox()
					state.installError = nil
					state.installProgress = update.InstallProgress{}
					state.installHasProgress = false
					state.installProgressSeq = 0
					state.installMailbox = mailbox
					state.installWake = ui.NewEffect[struct{}, int](func(ctx context.Context) (struct{}, error) {
						select {
						case <-ctx.Done():
							return struct{}{}, ctx.Err()
						case <-mailbox.ready:
							return struct{}{}, nil
						}
					})
					state.installing = ui.NewEffect[struct{}, string](func(ctx context.Context) (struct{}, error) {
						err := install(ctx, mailbox.publish)
						if err == nil {
							quit()
						}
						return struct{}{}, err
					})
				})
			}
		}
	})
	if busy {
		state.updateConfirm = true
	}
}

func (a *App) updateReleaseNotes(c ui.C) {
	notes := a.settings.latest.ReleaseNotes
	if len(notes) == 0 {
		return
	}
	ui.Scroll(c.Key("release-notes")).FillWidth().MaxHeight(Space6 * 6).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(Space1).Children(func() {
			for i, note := range notes {
				row := c.KeyInt(i)
				ui.Row(row).FillWidth().Items(ui.Start).Gap(Space1).Children(func() {
					ui.Text(row, fmt.Sprintf(a.S.Settings.UpdateNoteNumber, i+1)).Width(Space6 + Space2).Shrink(0)
					ui.Wrap(row, note).Grow(1).MinWidth(0)
				})
			}
		})
	})
}

func (a *App) updateInstallProgress(c ui.C) {
	state, s, theme := &a.settings, &a.S.Settings, c.Theme()
	progress := state.installProgress
	stageLabel := s.UpdateConnecting
	var detail string
	determinate := false
	var fraction float32

	if state.installHasProgress {
		switch progress.Stage {
		case update.StageDownloading:
			stageLabel = s.UpdateDownloading
			if progress.Total > 0 {
				determinate = true
				fraction = progress.Fraction()
				pct := int(fraction * 100)
				detail = fmt.Sprintf("%s / %s · %d%%", format.ByteSize(progress.Downloaded), format.ByteSize(progress.Total), pct)
			} else if progress.Downloaded > 0 {
				detail = format.ByteSize(progress.Downloaded)
			}
		case update.StagePreparing:
			stageLabel = s.UpdatePreparing
			determinate = true
			fraction = 1
			detail = "100%"
		}
	}

	ui.Column(c).FillWidth().Gap(Space3).Children(func() {
		ui.Wrap(c, s.InstallingUpdate).FillWidth()
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
				if state.installHasProgress && progress.Stage == update.StagePreparing {
					ui.Spinner(c)
				}
				ui.Text(c, stageLabel).FontSize(theme.Metrics.FontSizeS).Muted().Grow(1).MinWidth(0).Ellipsis()
				if detail != "" {
					ui.Text(c, detail).FontSize(theme.Metrics.FontSizeS).Muted().Mono().Shrink(0)
				}
			})
			bar := ui.Progress(c, fraction).FillWidth().Label(s.UpdateProgress)
			if !determinate {
				bar.Indeterminate()
			}
		})
	})
}

func (a *App) settingsPage(c ui.C) {
	state := &a.settings
	state.current = a.Svc.Settings.Get()
	mode := themes.Mode(state.current.Theme)
	fontSize := themes.FontSize(state.current.FontSize)
	jsonIndent := state.current.JSONIndentWidth()
	state.language = i18n.Lang(state.current.Language)
	state.showRequestInspector = state.current.ShowRequestInspector
	state.allowMultipleInstances = state.current.AllowMultipleInstances
	state.confirmCloseUnsaved = !state.current.DisableCloseConfirmation
	state.showSystemTrayIcon = !state.current.HideSystemTrayIcon
	state.closeWindow = closeWindowTray
	if state.current.QuitOnWindowClose {
		state.closeWindow = closeWindowQuit
	}
	for id := range railItemCount {
		state.railVisible[id] = !id.hidden(state.current.HiddenRail)
	}
	if state.railSwitchFormat != a.S.Settings.ShowRailItem || state.railSwitchLang != a.S.Lang {
		state.railSwitchFormat = a.S.Settings.ShowRailItem
		state.railSwitchLang = a.S.Lang
		for id := range railItemCount {
			state.railSwitchLabels[id] = fmt.Sprintf(a.S.Settings.ShowRailItem, id.label(a.S))
		}
	}
	state.followRedirects, state.verifyTLS = !state.current.NoFollowRedirects, !state.current.InsecureTLS
	state.timeout = state.current.RequestTimeoutSec
	if state.timeout == 0 {
		state.timeout = 60
	}
	s := &a.S.Settings
	theme := c.Theme()
	appearance := func() {
		settingsCard(c, "", func() {
			settingsRow(c, s.Theme, s.ThemeDescription, func() {
				if ui.Choice(c, &mode, settingsThemes, a.settingsThemeLabel).Width(Space6 * 14).Changed() {
					state.current.Theme = mode
					a.saveSettingsAfter(c, state.current)
				}
			})
			ui.Divider(c)
			settingsRow(c, s.FontSize, s.FontSizeDescription, func() {
				if ui.Choice(c, &fontSize, settingsFontSizes, a.settingsFontSizeLabel).Changed() {
					state.current.FontSize = fontSize
					a.saveSettingsAfter(c, state.current)
				}
			})
			ui.Divider(c)
			settingsRow(c, s.JSONIndent, s.JSONIndentDescription, func() {
				if ui.Choice(c, &jsonIndent, []int{2, 4}, func(width int) string {
					return fmt.Sprintf(s.JSONIndentSpaces, width)
				}).Changed() {
					state.current.JSONIndent = jsonIndent
					a.saveSettingsAfter(c, state.current)
				}
			})
			ui.Divider(c)
			settingsRow(c, s.Language, s.LanguageDescription, func() {
				if ui.Choice(c, &state.language, i18n.Langs, a.settingsLanguageLabel).Changed() {
					state.current.Language = string(state.language)
					a.saveSettingsAfter(c, state.current)
				}
			})
			ui.Divider(c)
			settingsRow(c, s.ShowRequestInspector, s.ShowRequestInspectorDescription, func() {
				if settingsSwitch(c, &state.showRequestInspector, "").Label(s.ShowRequestInspector).Changed() {
					state.current.ShowRequestInspector = state.showRequestInspector
					a.saveSettingsAfter(c, state.current)
				}
			})
		})
		a.studioThemePreview(c, mode)
	}
	general := func() {
		a.railVisibilitySettingsCard(c)
		settingsCard(c, "", func() {
			settingsRow(c, s.AllowMultipleInstances, s.AllowMultipleInstancesDescription, func() {
				if settingsSwitch(c, &state.allowMultipleInstances, "").Label(s.AllowMultipleInstances).Changed() {
					state.current.AllowMultipleInstances = state.allowMultipleInstances
					a.saveSettingsAfter(c, state.current)
				}
			})
			ui.Divider(c)
			settingsRow(c, s.ConfirmCloseUnsaved, s.ConfirmCloseUnsavedDescription, func() {
				if settingsSwitch(c, &state.confirmCloseUnsaved, "").Label(s.ConfirmCloseUnsaved).Changed() {
					state.current.DisableCloseConfirmation = !state.confirmCloseUnsaved
					a.saveSettingsAfter(c, state.current)
				}
			})
			ui.Divider(c)
			settingsRow(c, s.ShowSystemTrayIcon, s.ShowSystemTrayIconDescription, func() {
				if settingsSwitch(c, &state.showSystemTrayIcon, "").Label(s.ShowSystemTrayIcon).Changed() {
					state.current.HideSystemTrayIcon = !state.showSystemTrayIcon
					a.saveSettingsAfter(c, state.current)
				}
			})
			ui.Divider(c)
			settingsRow(c, s.CloseWindow, "", func() {
				if ui.Choice(c, &state.closeWindow, closeWindowChoices, a.settingsCloseWindowLabel).Changed() {
					state.current.QuitOnWindowClose = state.closeWindow == closeWindowQuit
					a.saveSettingsAfter(c, state.current)
				}
			})
		})
	}
	requests := func() {
		ui.Wrap(c, s.RequestSaveHint).FillWidth().Muted().FontSize(theme.Metrics.FontSizeS)
		settingsCard(c, s.RequestDefaults, func() {
			settingsRow(c, s.Timeout, s.TimeoutDescription, func() {
				if ui.Select(c, &state.timeout, settingsTimeouts, a.settingsTimeoutLabel).
					Label(s.Timeout).Width(Space6 * 6).Changed() {
					state.current.RequestTimeoutSec = state.timeout
					a.saveSettingsAfter(c, state.current)
				}
			})
			ui.Divider(c)
			settingsRow(c, s.FollowRedirects, s.FollowRedirectsDescription, func() {
				if settingsSwitch(c, &state.followRedirects, "").Label(s.FollowRedirects).Changed() {
					state.current.NoFollowRedirects = !state.followRedirects
					a.saveSettingsAfter(c, state.current)
				}
			})
			ui.Divider(c)
			settingsRow(c, s.VerifyTLS, s.VerifyTLSDescription, func() {
				if settingsSwitch(c, &state.verifyTLS, "").Label(s.VerifyTLS).Changed() {
					state.current.InsecureTLS = !state.verifyTLS
					a.saveSettingsAfter(c, state.current)
				}
			})
			if state.current.InsecureTLS {
				ui.Wrap(c, s.TLSWarning).FillWidth().FontSize(theme.Metrics.FontSizeS).Color(a.palette.Warning)
			}
		})
		settingsCard(c, s.History, func() {
			settingsRow(c, s.HistoryLimit, s.HistoryDescription, func() {
				if ui.Select(c, &state.current.HistoryLimit, settingsHistoryLimits, a.settingsHistoryLabel).
					Label(s.HistoryLimit).Width(Space6 * 6).Changed() {
					a.saveSettingsAfter(c, state.current)
				}
			})
		})
		a.p1RequestSettings(c)
	}
	responses := func() {
		labels := &a.S.Request
		current := [2]int{state.current.ResponseDisplayKB, state.current.ResponseDownloadMB}
		if state.responseLimitsSaved != current {
			state.responseLimitsDraft, state.responseLimitsSaved = current, current
		}
		draft := &state.responseLimitsDraft
		ui.Wrap(c, s.ResponseSaveHint).FillWidth().Muted().FontSize(theme.Metrics.FontSizeS)
		settingsCard(c, "", func() {
			settingsRow(c, labels.ResponseDisplayKB, labels.ResponseDisplayDescription, func() {
				draft[0], _ = state.responseDisplay.input(c.Key("display-limit"), labels.ResponseDisplayKB, strconv.Itoa(responseDisplayLimit/1024), draft[0], uint64(maxResponseDisplayKB), false)
			})
			ui.Divider(c)
			settingsRow(c, labels.ResponseDownloadMB, labels.ResponseDownloadDescription, func() {
				draft[1], _ = state.responseDownload.input(c.Key("download-limit"), labels.ResponseDownloadMB, responseDownloadPlaceholder(0), draft[1], maxResponseDownloadMB, true)
			})
			dirty := *draft != current
			displayValid := settingsResponseLimitValid(state.responseDisplay.text, uint64(maxResponseDisplayKB), false)
			downloadValid := settingsResponseLimitValid(state.responseDownload.text, maxResponseDownloadMB, true)
			ui.Divider(c)
			ui.Row(c).FillWidth().Items(ui.Center).Gap(Space3).PadY(Space2).Children(func() {
				status, color := s.ResponseSaved, theme.MutedForeground
				switch {
				case !displayValid:
					status, color = s.ResponseDisplayInvalid, theme.Danger
				case !downloadValid:
					status, color = s.ResponseDownloadInvalid, theme.Danger
				case dirty:
					status, color = s.ResponseUnsaved, a.palette.Warning
				}
				ui.Wrap(c, status).Grow(1).MinWidth(0).FontSize(theme.Metrics.FontSizeS).Color(color)
				if ui.Button(c, s.Save).Icon(icons.Check).Disabled(!dirty || !displayValid || !downloadValid).Clicked() {
					next := state.current
					next.ResponseDisplayKB, next.ResponseDownloadMB = draft[0], draft[1]
					a.saveSettingsAfter(c, next)
				}
			})
		})
	}
	data := func() {
		settingsCard(c, "", func() {
			directory := state.dir
			if state.dirError != nil {
				directory = state.dirError.Error()
			}
			settingsRow(c, s.DataDirectory, directory, func() {
				if state.dirError == nil && ui.Button(c, s.OpenFolder).Outline().Disabled(state.reveal != nil).Clicked() {
					c.After(func() { state.reveal = ui.NewEffectKeyed[struct{}, string](revealSettingsFolder) })
				}
			})
		})
		a.syncSettings(c)
	}
	integrations := func() {
		a.mcpSettingsCard(c)
	}
	about := func() {
		autoUpdate := !state.current.DisableAutoUpdate
		a.buildInfoCard(c)
		settingsCard(c, "", func() {
			settingsRow(c, s.SoftwareUpdates, "", func() {
				if ui.Button(c, s.CheckUpdates).Icon(icons.RefreshCw).Outline().Disabled(state.checking != nil).Clicked() {
					c.After(func() { a.startUpdateCheck(false) })
				}
			})
			if state.checking != nil {
				ui.Text(c, s.CheckingUpdates).Muted()
			} else if state.checked {
				switch {
				case errors.Is(state.checkError, update.ErrNoRelease):
					ui.Text(c, s.NoRelease).Muted()
				case state.checkError != nil:
					ui.Wrap(c, s.UpdateFailed+": "+state.checkError.Error()).FillWidth().Color(theme.Danger)
				case update.Newer(settingsVersion, state.latest.Version):
					ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).Children(func() {
						ui.Text(c, s.UpdateAvailable+" v"+state.latest.Version).Color(theme.Success).Grow(1)
						if ui.Button(c, s.DownloadUpdate).Icon(icons.Download).Clicked() {
							a.openUpdateDialog()
						}
					})
					a.updateReleaseNotes(c)
				default:
					ui.Text(c, s.UpToDate).Muted()
				}
			}
			ui.Divider(c)
			settingsRow(c, s.AutoUpdate, s.AutoUpdateDescription, func() {
				if settingsSwitch(c, &autoUpdate, "").Label(s.AutoUpdate).Changed() {
					state.current.DisableAutoUpdate = !autoUpdate
					a.saveSettingsAfter(c, state.current)
				}
			})
		})
	}
	a.studioSettingsPage(c, mode, appearance, general, requests, responses, data, integrations, about)
}

func settingsResponseLimitValid(text string, maxValue uint64, zeroUnlimited bool) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return true
	}
	value, err := strconv.Atoi(text)
	return err == nil && value >= 0 && uint64(value) <= maxValue && (value > 0 || zeroUnlimited)
}

func (a *App) railVisibilitySettingsCard(c ui.C) {
	state, s, theme := &a.settings, &a.S.Settings, c.Theme()
	ui.Column(c).FillWidth().Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).MarginBottom(Space1).Children(func() {
			ui.Text(c, s.NavigationRail).Bold().Grow(1).Ellipsis()
			if ui.Button(c, s.ResetRail).Outline().Disabled(!state.current.HiddenRail.AnyHidden()).Clicked() {
				state.current.HiddenRail = model.RailHidden{}
				a.saveSettingsAfter(c, state.current)
			}
		})
		ui.Wrap(c, s.NavigationRailDescription).FillWidth().Muted().FontSize(theme.Metrics.FontSizeS).MarginBottom(Space1)
		for id := railItemID(0); id < railItemCount; id++ {
			ui.Divider(c)
			ui.Row(c.KeyInt(int(id))).FillWidth().PadY(Space2).Items(ui.Center).Children(func() {
				a.railVisibilityToggleCell(c, id)
			})
		}
	})
}

func (a *App) railVisibilityToggleCell(c ui.C, id railItemID) {
	state, theme := &a.settings, c.Theme()
	label := id.label(a.S)
	experimental := id.experimental()
	ui.Row(c.Key(id.key())).Basis(0).Grow(1).MinWidth(0).Gap(Space2).Items(ui.Center).Children(func() {
		info := ui.Row(c.Key("label")).Grow(1).MinWidth(0).Gap(Space2).Items(ui.Center)
		if experimental {
			info.Hit(ui.ID(c.Key("info")), label).Tooltip(a.S.Settings.Experimental)
		}
		info.Children(func() {
			ui.Icon(c, id.icon()).Size(Space4, Space4).Color(theme.MutedForeground)
			ui.Text(c, label).MinWidth(0).Ellipsis()
			if experimental {
				a.experimentalBadge(c.Key("badge"))
			}
			ui.Spacer(c)
		})
		sw := settingsSwitch(c, &state.railVisible[id], "").Label(state.railSwitchLabels[id])
		if experimental {
			sw.Tooltip(a.S.Settings.Experimental)
		}
		if sw.Changed() {
			id.setHidden(&state.current.HiddenRail, !state.railVisible[id])
			a.saveSettingsAfter(c, state.current)
		}
	})
}

func (a *App) experimentalBadge(c ui.C) {
	theme := c.Theme()
	color := a.palette.Warning
	ui.Row(c).Shrink(0).Items(ui.Center).PadX(Space2).Radius(gfx.RadiusFull).
		Background(color.WithAlpha(0.16)).Border(1, color.WithAlpha(0.45)).Children(func() {
		ui.Text(c, a.S.Settings.Experimental).FontSize(theme.Metrics.FontSizeS).Bold().Color(color)
	})
}

// settingsCard and settingsRow adapt Viva's settings-row recipe to grouped controls.
func (a *App) ensureDiagnostics() {
	state := &a.settings
	if state.diagnostics == (update.Diagnostics{}) {
		state.diagnostics = update.ReadDiagnostics()
	}
	if state.diagnostics != state.diagnosticsCached {
		state.diagnosticsCached = state.diagnostics
		state.diagVersion = state.diagnostics.VersionSummary()
		state.diagRuntime = state.diagnostics.RuntimeSummary()
		state.diagReport = state.diagnostics.Report()
	}
}

func (a *App) buildInfoCard(c ui.C) {
	state, s := &a.settings, &a.S.Settings
	a.ensureDiagnostics()
	ui.Column(c).FillWidth().Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(Space2).MarginBottom(Space1).Children(func() {
			ui.Text(c, s.BuildInfo).Bold().Grow(1).MinWidth(0).Ellipsis()
			if ui.Button(c, s.CopyDiagnostics).Icon(icons.Copy).Outline().Shrink(0).Clicked() {
				report := state.diagReport
				c.After(func() {
					if err := app.SetClipboardText(report); err != nil {
						a.Toast(a.S.Settings.CopyDiagnosticsError, err.Error(), ui.ToastError)
						return
					}
					a.Toast(a.S.Settings.DiagnosticsCopied, "", ui.ToastSuccess)
				})
			}
		})
		settingsInfoRow(c, s.Version, state.diagVersion)
		ui.Divider(c)
		settingsInfoRow(c, s.Runtime, state.diagRuntime)
	})
}

func settingsInfoRow(c ui.C, label, value string) {
	theme := c.Theme()
	ui.Row(c).FillWidth().Gap(Space4).PadY(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, label).Shrink(0)
		ui.Row(c).Grow(1).MinWidth(0).Justify(ui.End).Children(func() {
			ui.Text(c, value).MinWidth(0).Shrink(1).Ellipsis().Muted().FontSize(theme.Metrics.FontSizeS)
		})
	})
}

func settingsCard(c ui.C, title string, body func()) {
	ui.Column(c).FillWidth().Children(func() {
		if title != "" {
			ui.Text(c, title).Bold().MarginBottom(Space2)
		}
		body()
	})
}

func settingsRow(c ui.C, title, description string, control func()) {
	theme := c.Theme()
	ui.Row(c).FillWidth().Gap(Space4).PadY(Space2).Items(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
			ui.Wrap(c, title).FillWidth()
			if description != "" {
				ui.Wrap(c, description).FillWidth().Muted().FontSize(theme.Metrics.FontSizeS)
			}
		})
		ui.Row(c).Shrink(0).Items(ui.Center).Gap(Space2).Children(control)
	})
}

// Save outside declaration so the following paint uses the new strings and theme.
func (a *App) saveSettingsAfter(c ui.C, s model.Settings) {
	c.After(func() {
		if err := a.Svc.Settings.Save(s); err != nil {
			a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
			return
		}
		a.ApplySettings(s)
	})
}

func (a *App) settingsCloseWindowLabel(choice closeWindowChoice) string {
	if choice == closeWindowQuit {
		return a.S.Settings.CloseWindowQuit
	}
	return a.S.Settings.CloseWindowTray
}

func (a *App) settingsThemeLabel(theme string) string {
	switch theme {
	case "dark":
		return a.S.Settings.Dark
	case "system":
		return a.S.Settings.System
	default:
		return a.S.Settings.Light
	}
}

func (a *App) settingsFontSizeLabel(size string) string {
	switch themes.FontSize(size) {
	case themes.FontSizeSmall:
		return a.S.Settings.FontSizeSmall
	case themes.FontSizeLarge:
		return a.S.Settings.FontSizeLarge
	default:
		return a.S.Settings.FontSizeMedium
	}
}

func (a *App) settingsLanguageLabel(lang i18n.Lang) string {
	if lang == i18n.En {
		return a.S.Settings.English
	}
	return a.S.Settings.Chinese
}

func (a *App) settingsHistoryLabel(limit int) string {
	switch limit {
	case 50:
		return "50"
	case 100:
		return "100"
	case 200:
		return "200"
	case 500:
		return "500"
	case 1000:
		return "1000"
	}
	return ""
}

func (a *App) settingsTimeoutLabel(seconds int) string {
	switch seconds {
	case 10:
		return "10"
	case 30:
		return "30"
	case 60:
		return "60"
	case 120:
		return "120"
	case 300:
		return "300"
	case model.NoTimeout:
		return a.S.Settings.NoTimeout
	}
	return ""
}

func revealSettingsFolder(ctx context.Context, dir string) (struct{}, error) {
	if err := ctx.Err(); err != nil {
		return struct{}{}, err
	}
	path, err := filepath.Abs(dir)
	if err == nil {
		err = app.RevealPath(path)
	}
	return struct{}{}, err
}

func (a *App) mcpSettingsCard(c ui.C) {
	theme, labels := c.Theme(), a.S.MCP
	cfgJSON := mcp.ClientConfigJSON("apix-mcp", a.settings.dir)
	ui.Column(c).FillWidth().Gap(Space2).Children(func() {
		ui.Text(c, labels.Title).Bold()
		ui.Wrap(c, labels.Description).FillWidth().Muted().FontSize(theme.Metrics.FontSizeS)
		ui.Text(c, labels.ToolsLabel).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
		ui.Paragraph(c, cfgJSON, 8).Mono().FillWidth().Pad(Space2).
			FontSize(theme.Metrics.FontSizeS).Background(theme.Muted).Radius(theme.Metrics.RadiusControl)
		ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
			ui.Text(c, labels.StdioHint).FontSize(theme.Metrics.FontSizeS).Muted().Grow(1).Ellipsis()
			if ui.Button(c, labels.CopyConfig).Icon(icons.Copy).Outline().Clicked() {
				snippet := cfgJSON
				c.After(func() {
					_ = app.SetClipboardText(snippet)
					a.Toast(labels.Copied, labels.Title, ui.ToastSuccess)
				})
			}
		})
	})
}
