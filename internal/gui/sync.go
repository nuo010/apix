package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/apix/apix/internal/gist"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/s3"
	"github.com/apix/apix/internal/storage"
	"github.com/apix/apix/internal/syncing"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type syncConfig struct {
	Provider   string `json:"provider"`
	URL        string `json:"url,omitempty"`
	User       string `json:"user,omitempty"`
	File       string `json:"file,omitempty"`
	Region     string `json:"region,omitempty"`
	Bucket     string `json:"bucket,omitempty"`
	AccessKey  string `json:"accessKey,omitempty"`
	SnippetID  string `json:"snippetId,omitempty"`
	APIAddress string `json:"apiAddress,omitempty"`
	PathStyle  bool   `json:"pathStyle,omitempty"`
	// ServerSecret and BackupPassword are kept next to the other sync settings so
	// a scheduled upload still has the credentials it needs after a restart.
	ServerSecret   string `json:"serverSecret,omitempty"`
	BackupPassword string `json:"backupPassword,omitempty"`
	// Scheduled uploads the local data every IntervalMinutes, overwriting the
	// remote backup. Zero IntervalMinutes with Scheduled on uploads every hour.
	Scheduled       bool      `json:"scheduled,omitempty"`
	IntervalMinutes int       `json:"intervalMinutes,omitempty"`
	LastSync        time.Time `json:"lastSync,omitzero"`
}

const defaultUploadIntervalMinutes = 60
const minUploadIntervalMinutes = 5
const maxUploadIntervalMinutes = 24 * 60

var uploadIntervalChoices = []int{5, 15, 30, 60, 120, 240, 480, 1440}

type syncState struct {
	config                                                                             syncConfig
	serverPassword, backupPassword                                                     string
	editURL, editUser, editFile, editServerPassword, editBackupPassword                string
	editProvider, editRegion, editBucket, editAccessKey, editSnippetID, editAPIAddress string
	editPathStyle                                                                      bool
	showServerPassword, showBackupPassword                                             bool
	open, passwordOpen, restoreOpen                                                    bool
	errorText                                                                          string
	running                                                                            bool
	job                                                                                *syncJob
	effect                                                                             *ui.EffectState[syncResult, *syncJob]
	webDAVTest                                                                         *ui.EffectState[struct{}, syncing.WebDAVConfig]
	testConfig                                                                         syncing.WebDAVConfig
	testDone                                                                           bool
	testError                                                                          error
	nextUpload                                                                         time.Time
	loaded                                                                             bool
}

type syncJob struct {
	action, file, password string
	server                 syncing.WebDAVConfig
	config                 syncConfig
	local                  syncing.Snapshot
}

type syncResult struct {
	action    string
	snapshot  syncing.Snapshot
	snippetID string
}

func (a *App) loadSyncSettings() {
	s := &a.settings.sync
	a.settings.dir, a.settings.dirError = storage.Dir()
	if a.settings.dir == "" {
		return
	}
	var config syncConfig
	if err := storage.ReadJSON(filepath.Join(a.settings.dir, "sync-config.json"), &config); err == nil {
		s.config = config
		s.serverPassword, s.backupPassword = config.ServerSecret, config.BackupPassword
	} else if !errors.Is(err, os.ErrNotExist) {
		s.errorText = err.Error()
	}
	s.nextUpload = time.Now().Add(uploadInterval(s.config))
}

// uploadInterval is how long a scheduled upload waits between runs.
func uploadInterval(config syncConfig) time.Duration {
	minutes := config.IntervalMinutes
	if minutes <= 0 {
		minutes = defaultUploadIntervalMinutes
	}
	minutes = min(max(minutes, minUploadIntervalMinutes), maxUploadIntervalMinutes)
	return time.Duration(minutes) * time.Minute
}

func (a *App) syncSettings(c ui.C) {
	s := &a.settings.sync
	labels := &a.S.Settings
	settingsCard(c, labels.BackupSync, func() {
		hasPassword := len(s.backupPassword) >= 8
		status, button := labels.BackupPasswordUnset, labels.SetBackupPassword
		if hasPassword {
			status, button = labels.BackupPasswordSet, labels.ChangeBackupPassword
		}
		settingsRow(c, labels.BackupPassword, status, func() {
			if ui.Button(c, button).Outline().Disabled(s.running).Clicked() {
				s.passwordOpen, s.showBackupPassword = true, false
				s.editBackupPassword, s.errorText = s.backupPassword, ""
			}
		})
		ui.Divider(c)
		settingsRow(c, labels.BackupFile, labels.BackupDescription, func() {
			if ui.Button(c, labels.Export).Icon(icons.Download).Outline().Disabled(!hasPassword || s.running).Clicked() {
				c.After(func() { a.chooseBackupFile("export") })
			}
			if ui.Button(c, labels.Restore).Icon(icons.Upload).Outline().Disabled(!hasPassword || s.running).Clicked() {
				c.After(func() { a.chooseBackupFile("restore") })
			}
		})
		ui.Divider(c)
		ui.Text(c, labels.Sync).Bold().MarginTop(Space2)
		server := labels.NotConfigured
		if s.config.URL != "" {
			server = s.config.URL
		}
		if s.config.Provider == "github" {
			server = labels.GitHub + " " + s.config.SnippetID
		}
		if s.config.Provider == "gitee" {
			server = labels.Gitee + " " + s.config.SnippetID
		}
		settingsRow(c, labels.Server, server, func() {
			for _, provider := range []struct{ id, name string }{{"webdav", labels.WebDAV}, {"s3", labels.S3}, {"github", labels.GitHub}, {"gitee", labels.Gitee}} {
				if ui.Button(c.Key(provider.id), provider.name).Outline().Disabled(s.running).Clicked() {
					s.editProvider = provider.id
					s.editURL, s.editUser, s.editFile = s.config.URL, s.config.User, s.config.File
					s.editRegion, s.editBucket, s.editAccessKey = s.config.Region, s.config.Bucket, s.config.AccessKey
					s.editSnippetID, s.editAPIAddress, s.editPathStyle = s.config.SnippetID, s.config.APIAddress, s.config.PathStyle
					s.editServerPassword, s.showServerPassword = "", false
					if provider.id == "webdav" && s.config.Provider == provider.id {
						s.editServerPassword = s.serverPassword
					}
					s.webDAVTest, s.testDone, s.testError = nil, false, nil
					s.open, s.errorText = true, ""
				}
			}
		})
		if s.config.Provider == "webdav" {
			lastSync := labels.NeverSynced
			if !s.config.LastSync.IsZero() {
				lastSync = s.config.LastSync.Local().Format(time.DateTime)
			}
			settingsRow(c, labels.LastSync, lastSync, func() {})
		}
		ui.Divider(c)
		settingsRow(c, labels.ScheduledUpload, labels.ScheduledUploadDescription, func() {
			if settingsSwitch(c, &s.config.Scheduled, "").Label(labels.ScheduledUpload).Changed() {
				s.nextUpload = time.Now().Add(uploadInterval(s.config))
				c.After(func() { a.saveSyncConfig() })
			}
		})
		if s.config.Scheduled {
			ui.Divider(c)
			settingsRow(c, labels.UploadInterval, labels.UploadIntervalDescription, func() {
				minutes := int(uploadInterval(s.config).Minutes())
				if ui.Select(c, &minutes, uploadIntervalChoices, func(m int) string {
					return strconv.Itoa(m) + " " + labels.Minutes
				}).Label(labels.UploadInterval).Width(Space6 * 7).Changed() {
					s.config.IntervalMinutes = minutes
					s.nextUpload = time.Now().Add(uploadInterval(s.config))
					c.After(func() { a.saveSyncConfig() })
				}
			})
			if s.config.Provider == "" || len(s.backupPassword) < 8 {
				ui.Wrap(c, labels.ScheduledPaused).FillWidth().Color(c.Theme().Danger)
			}
		}
		ui.Divider(c)
		settingsRow(c, labels.UploadToServer, labels.ServerDescription, func() {
			ready := s.config.Provider != "" && hasPassword && !s.running
			if ui.Button(c, labels.UploadToServer).Icon(icons.Upload).Outline().Disabled(!ready).Clicked() {
				c.After(func() { a.startSync("upload", "") })
			}
			if ui.Button(c, labels.RestoreRemote).Outline().Disabled(!ready).Clicked() {
				s.restoreOpen, s.errorText = true, ""
			}
		})
		if s.running {
			ui.Text(c, labels.Working).Muted()
		}
		if s.errorText != "" {
			ui.Wrap(c, s.errorText).FillWidth().Color(c.Theme().Danger)
		}
	})
}

func (a *App) saveSyncConfig() {
	s := &a.settings.sync
	if a.settings.dirError != nil {
		s.errorText = a.settings.dirError.Error()
		return
	}
	if err := storage.WriteJSON(filepath.Join(a.settings.dir, "sync-config.json"), s.config); err != nil {
		s.errorText = err.Error()
	}
}

func (a *App) syncDialog(c ui.C) {
	s := &a.settings.sync
	labels := &a.S.Settings
	if s.open {
		title := labels.Configure
		if s.editProvider == "webdav" {
			title = labels.ConfigureWebDAV
		}
		ui.ModalWith(c, &s.open, title, ui.ModalSpec{Width: 560}, func() {
			ui.Column(c).FillWidth().Gap(Space3).Children(func() {
				switch s.editProvider {
				case "s3":
					ui.TextField(c, &s.editURL, labels.Endpoint, "https://s3.example.com").FillWidth()
					ui.TextField(c, &s.editRegion, labels.Region, "us-east-1").FillWidth()
					ui.TextField(c, &s.editBucket, labels.Bucket, "").FillWidth()
					ui.TextField(c, &s.editFile, labels.ObjectKey, s3.DefaultKey).FillWidth()
					ui.TextField(c, &s.editAccessKey, labels.AccessKey, "").FillWidth()
					ui.TextField(c, &s.editServerPassword, labels.SecretKey, "").FillWidth().Secure()
					settingsSwitch(c, &s.editPathStyle, "").Label(labels.PathStyle)
				case "github", "gitee":
					ui.TextField(c, &s.editSnippetID, labels.SnippetID, "").FillWidth()
					ui.TextField(c, &s.editFile, labels.SnippetFile, gist.DefaultFile).FillWidth()
					ui.TextField(c, &s.editAPIAddress, labels.APIAddress, "").FillWidth()
					ui.TextField(c, &s.editServerPassword, labels.ServerPassword, "").FillWidth().Secure()
				default:
					for _, field := range []struct {
						label, placeholder string
						value              *string
						visible            *bool
					}{
						{labels.WebDAVAddress, "https://example.com/dav/", &s.editURL, nil},
						{labels.WebDAVRemotePath, "apix/backup.apixbak", &s.editFile, nil},
						{labels.Username, "", &s.editUser, nil},
						{labels.ServerPassword, "", &s.editServerPassword, &s.showServerPassword},
					} {
						ui.Row(c.Key(field.label)).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
							ui.Wrap(c, field.label).Width(Space6 * 6).Shrink(0)
							input := ui.TextField(c, field.value, field.label, field.placeholder).Grow(1).MinWidth(0)
							if field.visible != nil {
								action := func() ui.Box {
									if *field.visible {
										return input.Action(icons.EyeOff, labels.HidePassword+": "+field.label)
									}
									return input.Action(icons.Eye, labels.ShowPassword+": "+field.label)
								}
								if action().ActionClicked() {
									*field.visible = !*field.visible
									action()
								}
								if !*field.visible {
									input.Secure()
								}
							}
						})
					}
				}
				if s.editProvider == "webdav" && s.testConfig == s.webDAVDraft() {
					switch {
					case s.webDAVTest != nil:
						ui.Text(c, labels.TestingConnection).Muted()
					case s.testDone && s.testError == nil:
						ui.Wrap(c, labels.ConnectionOK).FillWidth().Color(c.Theme().Success)
					case s.testDone:
						ui.Wrap(c, labels.ConnectionFailed).FillWidth().Color(c.Theme().Danger)
					}
				}
				if s.errorText != "" {
					ui.Wrap(c, s.errorText).FillWidth().Color(c.Theme().Danger)
				}
			})
		}, func() {
			if s.editProvider == "webdav" && ui.Button(c, labels.TestConnection).Outline().Disabled(s.webDAVTest != nil).Clicked() {
				s.testConfig, s.testDone, s.testError = s.webDAVDraft(), false, nil
				s.webDAVTest = ui.NewEffectKeyed(testWebDAV)
			}
			if ui.Button(c, labels.Cancel).Outline().Clicked() {
				s.open = false
				s.errorText = ""
			}
			if ui.Button(c, labels.Save).Clicked() {
				c.After(func() { a.configureSync() })
			}
		})
	}
	if s.passwordOpen {
		ui.ModalWith(c, &s.passwordOpen, labels.BackupPassword, ui.ModalSpec{Width: 480, Description: labels.BackupPasswordHint}, func() {
			input := ui.TextField(c, &s.editBackupPassword, labels.NewBackupPassword, labels.NewBackupPassword).FillWidth()
			action := func() ui.Box {
				if s.showBackupPassword {
					return input.Action(icons.EyeOff, labels.HidePassword)
				}
				return input.Action(icons.Eye, labels.ShowPassword)
			}
			if action().ActionClicked() {
				s.showBackupPassword = !s.showBackupPassword
				action()
			}
			if !s.showBackupPassword {
				input.Secure()
			}
			if s.errorText != "" {
				ui.Wrap(c, s.errorText).FillWidth().Color(c.Theme().Danger)
			}
		}, func() {
			if ui.Button(c, labels.Cancel).Outline().Clicked() {
				s.passwordOpen, s.editBackupPassword, s.errorText = false, "", ""
			}
			if ui.Button(c, labels.Save).Clicked() {
				c.After(a.saveBackupPassword)
			}
		})
	}
	if s.restoreOpen {
		ui.ModalWith(c, &s.restoreOpen, labels.ConfirmRestore, ui.ModalSpec{Width: 520, Description: labels.RestoreWarning}, func() {}, func() {
			if ui.Button(c, labels.Cancel).Outline().Clicked() {
				s.restoreOpen = false
			}
			if ui.Button(c, labels.RestoreRemote).Clicked() {
				c.After(func() {
					s.restoreOpen = false
					a.startSync("remote-restore", "")
				})
			}
		})
	}
}

func (s *syncState) webDAVDraft() syncing.WebDAVConfig {
	return syncing.WebDAVConfig{URL: s.editURL, User: s.editUser, File: s.editFile, Password: s.editedServerSecret()}
}

func (s *syncState) editedServerSecret() string {
	if s.editServerPassword == "" && s.editProvider == s.config.Provider {
		return s.serverPassword
	}
	return s.editServerPassword
}

func testWebDAV(ctx context.Context, config syncing.WebDAVConfig) (struct{}, error) {
	client, err := syncing.NewWebDAV(config)
	if err != nil {
		return struct{}{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return struct{}{}, client.Test(ctx)
}

func (a *App) configureSync() {
	s := &a.settings.sync
	s.errorText = ""
	secret := s.editedServerSecret()
	config := syncConfig{Provider: s.editProvider, URL: s.editURL, User: s.editUser, File: s.editFile,
		Region: s.editRegion, Bucket: s.editBucket, AccessKey: s.editAccessKey, PathStyle: s.editPathStyle,
		SnippetID: s.editSnippetID, APIAddress: s.editAPIAddress, Scheduled: s.config.Scheduled, IntervalMinutes: s.config.IntervalMinutes,
		ServerSecret: secret, BackupPassword: s.backupPassword}
	if _, _, err := makeRemote(config, secret); err != nil {
		s.errorText = err.Error()
		return
	}
	if config.Provider == "webdav" && s.config.Provider == "webdav" &&
		strings.TrimRight(strings.TrimSpace(config.URL), "/") == strings.TrimRight(strings.TrimSpace(s.config.URL), "/") &&
		config.User == s.config.User && defaultSyncFile(config.File, "apix/backup.apixbak") == defaultSyncFile(s.config.File, "apix/backup.apixbak") {
		config.LastSync = s.config.LastSync
	}
	s.config, s.serverPassword = config, secret
	s.nextUpload = time.Now().Add(uploadInterval(s.config))
	a.saveSyncConfig()
	if s.errorText == "" {
		s.open = false
	}
}

func (a *App) saveBackupPassword() {
	s := &a.settings.sync
	if len(s.editBackupPassword) < 8 {
		s.errorText = a.S.Settings.ShortPassword
		return
	}
	s.errorText = ""
	previous := s.config.BackupPassword
	s.config.BackupPassword = s.editBackupPassword
	a.saveSyncConfig()
	if s.errorText != "" {
		s.config.BackupPassword = previous
		return
	}
	s.backupPassword = s.editBackupPassword
	s.passwordOpen, s.editBackupPassword = false, ""
}

func (a *App) chooseBackupFile(action string) {
	s := &a.settings.sync
	s.errorText = ""
	filter := []app.FileFilter{{Name: a.S.Settings.FileType, Pattern: "*.apixbak"}}
	var path string
	var err error
	if action == "export" {
		path, err = app.SaveFile(app.SaveFileOptions{Title: a.S.Settings.Export, SuggestedName: "apix.apixbak", Filters: filter})
	} else {
		var paths []string
		paths, err = app.OpenFiles(app.OpenFileOptions{Title: a.S.Settings.Restore, Filters: filter})
		if len(paths) > 0 {
			path = paths[0]
		}
	}
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil || path == "" {
		s.errorText = a.S.Settings.FileError
		return
	}
	a.startSync(action, path)
}

func (a *App) startSync(action, file string) {
	s := &a.settings.sync
	if s.running {
		return
	}
	if a.settings.dir == "" {
		s.errorText = a.S.Settings.FileError
		return
	}
	if (action == "upload" || action == "remote-restore") && s.config.Provider == "" {
		s.errorText = a.S.Settings.NotConfigured
		return
	}
	password := s.backupPassword
	if len(password) < 8 {
		s.errorText = a.S.Settings.ShortPassword
		return
	}
	var local syncing.Snapshot
	if action == "upload" || action == "export" {
		var err error
		local, err = a.captureSyncSnapshot(action == "upload")
		if err != nil {
			s.errorText = err.Error()
			return
		}
	}
	s.job = &syncJob{action: action, file: file, password: password,
		config: s.config,
		server: syncing.WebDAVConfig{URL: s.config.URL, User: s.config.User, File: s.config.File, Password: s.serverPassword},
		local:  local}
	s.effect = ui.NewEffectKeyed(runSyncJob)
	s.running, s.errorText = true, ""
}

func runSyncJob(ctx context.Context, job *syncJob) (syncResult, error) {
	result := syncResult{action: job.action}
	switch job.action {
	case "export":
		data, err := syncing.Seal(job.local, job.password)
		if err != nil {
			return result, err
		}
		return result, storage.WriteFileAtomic(job.file, data)
	case "restore":
		data, err := os.ReadFile(job.file)
		if err != nil {
			return result, err
		}
		result.snapshot, err = syncing.Open(data, job.password)
		return result, err
	}
	server, snippet, err := makeRemote(job.config, job.server.Password)
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if job.action == "upload" {
		// Overwrite the remote with this computer's data; nothing is merged.
		if err := syncing.Replace(ctx, server, job.local, job.password); err != nil {
			return result, err
		}
		if snippet != nil {
			result.snippetID = snippet.ID()
		}
		return result, nil
	}
	remote, err := syncing.Download(ctx, server, job.password)
	if err != nil {
		return result, err
	}
	result.snapshot = remote
	if snippet != nil {
		result.snippetID = snippet.ID()
	}
	return result, nil
}

func makeRemote(config syncConfig, secret string) (syncing.Remote, *gist.Client, error) {
	switch config.Provider {
	case "s3":
		store, err := s3.New(s3.Config{Endpoint: config.URL, Region: config.Region, Bucket: config.Bucket,
			Key: defaultSyncFile(config.File, s3.DefaultKey), AccessKey: config.AccessKey, Secret: secret, PathStyle: config.PathStyle}, nil)
		return store, nil, err
	case "github", "gitee":
		provider := gist.GitHub
		if config.Provider == "gitee" {
			provider = gist.Gitee
		}
		store, err := gist.New(gist.Config{Provider: provider, Token: secret, ID: config.SnippetID,
			File: defaultSyncFile(config.File, gist.DefaultFile), APIBase: config.APIAddress}, nil)
		return store, store, err
	case "webdav":
		store, err := syncing.NewWebDAV(syncing.WebDAVConfig{URL: config.URL, User: config.User, File: config.File, Password: secret})
		return store, nil, err
	default:
		return nil, nil, errors.New("unsupported sync provider")
	}
}

func defaultSyncFile(file, fallback string) string {
	if file == "" {
		return fallback
	}
	return file
}

func (a *App) declareSync(c ui.C) {
	s := &a.settings.sync
	if !s.loaded {
		s.loaded = true
		a.loadSyncSettings()
	}
	if !s.open || s.testConfig != s.webDAVDraft() {
		s.webDAVTest, s.testDone, s.testError = nil, false, nil
	} else if s.webDAVTest != nil {
		ui.Effect(c.Key("webdav-test"), s.webDAVTest, s.testConfig)
		if _, err, ok := s.webDAVTest.Take(); ok {
			s.webDAVTest, s.testDone, s.testError = nil, true, err
		}
	}
	a.scheduleUpload(c)
	if !s.running || s.effect == nil {
		return
	}
	ui.Effect(c, s.effect, s.job)
	if result, err, ok := s.effect.Take(); ok {
		s.running, s.effect = false, nil
		if err == nil {
			err = a.finishSync(result)
		}
		s.job = nil
		if s.config.Scheduled {
			s.nextUpload = time.Now().Add(uploadInterval(s.config))
			c.Canvas().RequestFrameIn(uploadInterval(s.config))
		}
		if err != nil {
			message := err.Error()
			if s.serverPassword != "" {
				message = strings.ReplaceAll(message, s.serverPassword, "***")
				message = strings.ReplaceAll(message, url.QueryEscape(s.serverPassword), "***")
			}
			s.errorText = message
			a.Toast(a.S.Settings.SyncError, message, ui.ToastError)
			return
		}
		if s.config.Provider == "webdav" && (result.action == "upload" || result.action == "remote-restore") {
			s.config.LastSync = time.Now()
			a.saveSyncConfig()
		}
		message := a.S.Settings.UploadDone
		if result.action == "export" {
			message = a.S.Settings.BackupDone
		}
		if result.action == "restore" || result.action == "remote-restore" {
			message = a.S.Settings.RestoreDone
		}
		a.Toast(message, "", ui.ToastSuccess)
	}
}

// scheduleUpload starts a timed upload when its interval has passed. The
// canvas is asked for a frame at the deadline, so no timer or goroutine runs
// outside the declaration.
func (a *App) scheduleUpload(c ui.C) {
	s := &a.settings.sync
	if !s.config.Scheduled || s.running || s.open || s.restoreOpen || s.passwordOpen || s.config.Provider == "" || len(s.backupPassword) < 8 {
		return
	}
	wait := time.Until(s.nextUpload)
	if wait > 0 {
		if canvas := c.Canvas(); canvas != nil {
			canvas.RequestFrameIn(wait)
		}
		return
	}
	a.startSync("upload", "")
}

func (a *App) captureSyncSnapshot(shared bool) (syncing.Snapshot, error) {
	var snapshot syncing.Snapshot
	if shared {
		snapshot = syncing.Shared(a.Svc, a.ensureP1().globals)
	} else {
		snapshot = syncing.Capture(a.Svc, a.ensureP1().globals)
	}
	snapshot.Drafts = a.syncDrafts()
	var doc studioDocument
	var err error
	if a.loadStudio.loaded {
		doc = cloneStudioDocument(a.loadStudio.doc)
	} else {
		doc, err = loadStudioConfig()
		if err != nil {
			return syncing.Snapshot{}, err
		}
	}
	doc.Version = model.SchemaVersion
	snapshot.LoadStudio, err = json.Marshal(doc)
	return snapshot, err
}

func (a *App) syncDrafts() []model.Request {
	drafts := make([]model.Request, 0)
	for _, tab := range a.sessionSnapshot().Tabs {
		if tab.CollectionID == "" && tab.Request != nil {
			drafts = append(drafts, *tab.Request)
		}
	}
	return drafts
}

func (a *App) finishSync(result syncResult) error {
	s := &a.settings.sync
	if result.action == "export" {
		return nil
	}
	p := a.ensureP1()
	if result.action == "upload" {
		if result.snippetID != "" && s.config.SnippetID == "" {
			s.config.SnippetID = result.snippetID
			a.saveSyncConfig()
		}
		return nil
	}
	previous, err := a.captureSyncSnapshot(false)
	if err != nil {
		return err
	}
	toApply := result.snapshot
	if toApply.LoadStudio == nil {
		toApply.LoadStudio = previous.LoadStudio
	}
	var studio studioDocument
	if err := json.Unmarshal(toApply.LoadStudio, &studio); err != nil {
		return err
	}
	if studio.Version != model.SchemaVersion {
		return errors.New("invalid or unsupported load studio backup")
	}
	password := s.backupPassword
	if s.job != nil {
		password = s.job.password
	}
	data, err := syncing.Seal(previous, password)
	if err != nil {
		return err
	}
	if err := storage.WriteFileAtomic(filepath.Join(a.settings.dir, "before-restore.apixbak"), data); err != nil {
		return err
	}
	if toApply.Globals == nil {
		toApply.Globals = previous.Globals // legacy backup: leave this scope untouched
	}
	remote := result.action == "remote-restore"
	if remote {
		settings := a.Svc.Settings.Get()
		toApply.Settings.Theme, toApply.Settings.FontSize, toApply.Settings.Language, toApply.Settings.ActiveEnvID =
			settings.Theme, settings.FontSize, settings.Language, settings.ActiveEnvID
		found := toApply.Settings.ActiveEnvID == ""
		for _, env := range toApply.Environments {
			found = found || env.ID == toApply.Settings.ActiveEnvID
		}
		if !found {
			toApply.Settings.ActiveEnvID = ""
		}
	}
	before, _ := json.Marshal(previous)
	after, _ := json.Marshal(toApply)
	changed := !bytes.Equal(before, after)
	studioChanged := !bytes.Equal(previous.LoadStudio, toApply.LoadStudio)
	if changed {
		if err := syncing.Apply(a.Svc, toApply, p.globals); err != nil {
			return errors.Join(err, syncing.Apply(a.Svc, previous, p.globals))
		}
		if studioChanged {
			if err := saveLoadStudioConfig(studio); err != nil {
				return errors.Join(err, syncing.Apply(a.Svc, previous, p.globals),
					storage.WriteFileAtomic(filepath.Join(a.settings.dir, loadStudioConfigFile), previous.LoadStudio))
			}
		}
	}
	a.history.ready = false
	if studioChanged {
		if a.loadStudio.runJob == nil {
			a.loadStudio = loadStudioState{}
		} else {
			a.loadStudio.doc, a.loadStudio.saved = cloneStudioDocument(studio), cloneStudioDocument(studio)
			a.loadStudio.selected = 0
			a.loadStudio.numBufs = map[*int]*studioNumField{}
			a.loadStudio.sceneMenus = nil
			a.loadStudio.resetStudioPicker()
		}
	}
	if remote && result.snippetID != "" && s.config.SnippetID == "" {
		s.config.SnippetID = result.snippetID
		a.saveSyncConfig()
	}
	if !slices.Equal(previous.Globals, toApply.Globals) {
		g := &p.globalsUI
		if g.loaded {
			g.table.syncRows(&g.variables)

			if g.dirty() {
				// Keep local edits, but discard should now return to the restored data.
				g.saved = slices.Clone(toApply.Globals)
			} else {
				*g = globalsUIState{}
			}
		}
	}
	active := a.Active()
	a.tabs = slices.DeleteFunc(a.tabs, func(t *Tab) bool {
		if t.Kind == requestTabKind && t.CollectionID == "" {
			if toApply.Drafts == nil {
				return false
			}
			a.Cancel(t)
			return true
		}
		return !t.Dirty
	})
	seen := make(map[string]bool)
	for _, col := range toApply.Collections {
		model.WalkRequests(col.Items, func(req *model.Request) { seen[req.ID] = true })
	}
	for _, tab := range a.tabs {
		if tab.Kind == requestTabKind {
			seen[tab.Request.ID] = true
		}
	}
	for _, req := range toApply.Drafts {
		if req.ID == "" {
			req.ID = storage.NewID()
		}
		if seen[req.ID] {
			continue
		}
		seen[req.ID] = true
		tab := a.NewTab()
		tab.Request, tab.Dirty = req.Clone(), true
	}
	a.active = slices.Index(a.tabs, active)
	if a.active < 0 {
		a.active = slices.IndexFunc(a.tabs, func(tab *Tab) bool {
			return tab.Kind == active.Kind && tab.Request.ID == active.Request.ID
		})
	}
	a.active = max(0, a.active)
	if len(a.tabs) == 0 {
		a.NewTab()
	}
	a.ApplySettings(a.Svc.Settings.Get())
	a.persistSession()
	return nil
}
