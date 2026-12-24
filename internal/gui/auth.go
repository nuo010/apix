package gui

import (
	"errors"
	"fmt"

	"github.com/apix/apix/internal/auth"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/ui"
)

// authEditorState belongs to its request tab or collection dialog. Inherited
// descriptions cache only scheme and provenance; credentials never enter labels.
type authEditorState struct {
	kind                        model.AuthType
	location                    model.APIKeyIn
	previewKind                 model.AuthType
	source                      auth.Source
	scheme, format, description string
}

var inheritedAuthTypes = []model.AuthType{model.AuthInherit, model.AuthNone, model.AuthAPIKey, model.AuthBasic, model.AuthBearer, model.AuthDigest}

// authEditor edits a value draft, retaining inactive fields when the type changes.
// Empty legacy requests/root configs display None; empty folders display Inherit.
func (a *App) authEditor(c ui.C, cfg *model.Auth, s *authEditorState, inherit, emptyInherits bool) bool {
	s.kind = cfg.Type
	if s.kind == "" {
		s.kind = model.AuthNone
		if emptyInherits {
			s.kind = model.AuthInherit
		}
	}
	choices := model.AuthTypes
	if inherit {
		choices = inheritedAuthTypes
	}
	labels := &a.S.Request
	changed := false
	ui.Column(c).FillWidth().Gap(Space3).PadY(Space1).Children(func() {
		a.authFormRow(c, labels.AuthType, func() {
			if ui.Select(c, &s.kind, choices, a.requestAuthTypeLabel).Label(labels.AuthType).
				Width(Space6 * 11).ListMaxWidth(Space6 * 11).Changed() {
				changed = true
				cfg.Type = s.kind
				if cfg.Type == model.AuthAPIKey && cfg.In == "" {
					cfg.In = model.APIKeyInHeader
				}
			}
		})
		a.authTypeInfo(c, s.kind)
		switch s.kind {
		case model.AuthBearer:
			changed = a.authField(c, &cfg.Token, labels.Token, labels.TokenHint, true) || changed
		case model.AuthBasic, model.AuthDigest:
			changed = a.authField(c, &cfg.Username, labels.Username, labels.UsernameHint, false) || changed
			changed = a.authField(c, &cfg.Password, labels.Password, labels.PasswordHint, true) || changed
		case model.AuthAPIKey:
			changed = a.authField(c, &cfg.Key, labels.APIKeyName, labels.APIKeyNameHint, false) || changed
			changed = a.authField(c, &cfg.Value, labels.APIKeyValue, labels.APIKeyValueHint, true) || changed
			s.location = cfg.In
			if s.location == "" {
				s.location = model.APIKeyInHeader
			}
			a.authFormRow(c, labels.APIKeyLocation, func() {
				if ui.Select(c, &s.location, requestAPIKeyLocations, a.requestAPIKeyInLabel).
					Label(labels.APIKeyLocation).Width(Space6 * 11).ListMaxWidth(Space6 * 11).Changed() {
					cfg.In, changed = s.location, true
				}
			})
		}
	})
	return changed
}

func (a *App) authFormRow(c ui.C, caption string, control func()) {
	width := Space6 * 4
	if a.S.Lang == "en" {
		width = Space6 * 5
	}
	ui.Row(c.Key(caption)).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, caption).Width(width).Shrink(0).Color(c.Theme().MutedForeground)
		control()
	})
}

func (a *App) authField(c ui.C, value *string, label, hint string, secure bool) bool {
	changed := false
	a.authFormRow(c, label, func() {
		field := ui.TextField(c, value, label, hint).Width(Space6 * 22).Shrink(1).MinWidth(Space6 * 6)
		if secure {
			field = field.Secure()
		}
		changed = field.Changed()
	})
	return changed
}

func (a *App) authTypeInfo(c ui.C, kind model.AuthType) {
	var description string
	labels := &a.S.Request
	switch kind {
	case model.AuthInherit:
		description = labels.AuthDescInherit
	case model.AuthNone:
		description = labels.AuthDescNone
	case model.AuthAPIKey:
		description = labels.AuthDescAPIKey
	case model.AuthBasic:
		description = labels.AuthDescBasic
	case model.AuthBearer:
		description = labels.AuthDescBearer
	case model.AuthDigest:
		description = labels.AuthDescDigest
	}
	if description == "" {
		return
	}
	theme := c.Theme()
	ui.Row(c).FillWidth().Gap(Space2).PadX(Space1).Items(ui.Start).Children(func() {
		ui.Icon(c, icons.Info).Size(16, 16).Color(theme.Primary).Shrink(0).MarginTop(Space1 / 2)
		ui.Column(c).Grow(1).MinWidth(0).Gap(Space1 / 2).Children(func() {
			ui.Text(c, a.requestAuthTypeLabel(kind)).Bold().Color(theme.Primary)
			ui.Wrap(c, description).Muted().FontSize(theme.Metrics.FontSizeS)
		})
	})
}

// effectiveAuth reads the latest parent config on every preview/send/copy. A
// missing collection remains an error only for explicitly inherited requests.
func (a *App) effectiveAuth(t *Tab) (model.Auth, auth.Source, error) {
	if t.Request.Auth.Type != model.AuthInherit {
		return auth.Resolve(model.Collection{}, t.Request.ID, t.Request.Auth)
	}
	col, _ := a.Svc.Collections.Get(t.CollectionID)
	return auth.Resolve(col, t.Request.ID, t.Request.Auth)
}

func (a *App) authPreview(c ui.C, s *authEditorState, col model.Collection, itemID string) {
	cfg, source, err := auth.Resolve(col, itemID, model.Auth{Type: model.AuthInherit})
	if err != nil {
		ui.Wrap(c, a.S.Request.AuthMissingContext).Color(c.Theme().Danger)
		return
	}
	scheme := a.requestAuthTypeLabel(cfg.Type)
	format := a.S.Request.AuthFromCollection
	if source.Kind == auth.SourceFolder {
		format = a.S.Request.AuthFromFolder
	}
	if s.previewKind != cfg.Type || s.source != source || s.scheme != scheme || s.format != format {
		s.previewKind, s.source, s.scheme, s.format = cfg.Type, source, scheme, format
		s.description = fmt.Sprintf(format, scheme, source.Name)
	}
	ui.Wrap(c, s.description).Muted()
	if cfg.Type == model.AuthNone || cfg.Type == "" {
		ui.Wrap(c, a.S.Request.AuthParentNone).Muted()
	}
}

// Failures deliberately avoid reflecting credential values or backend text.
func (a *App) authFailure(t *Tab, missing bool) error {
	message := a.S.Request.AuthInvalid
	if missing {
		message = a.S.Request.AuthMissingContext
	}
	t.Err = message
	a.Toast(a.S.Request.AuthError, message, ui.ToastError)
	return errors.New(message)
}
