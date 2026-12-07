package gui

import "strings"

// InitializeCollectionWorkspace seeds an empty store once at desktop startup.
func (a *App) InitializeCollectionWorkspace() error {
	settings := a.Svc.Settings.Get()
	if settings.CollectionWorkspaceInitialized {
		return a.normalizeEnvironmentNames()
	}
	if len(a.Svc.Collections.List()) == 0 {
		if _, err := a.Svc.Collections.Create(a.S.Collections.WorkspaceDefaultName); err != nil {
			return err
		}
	}
	if len(a.Svc.Environments.List()) == 0 && settings.ActiveEnvID == "" {
		env, err := a.Svc.Environments.Create(a.S.Env.DefaultName)
		if err != nil {
			return err
		}
		settings.ActiveEnvID, settings.DefaultEnvID = env.ID, env.ID
	}
	settings.CollectionWorkspaceInitialized = true
	if err := a.Svc.Settings.Save(settings); err != nil {
		return err
	}
	return a.normalizeEnvironmentNames()
}

func (a *App) normalizeEnvironmentNames() error {
	settings := a.Svc.Settings.Get()
	envs := a.Svc.Environments.List()
	if settings.DefaultEnvID == "" {
		for _, env := range envs {
			if a.defaultEnvironment(env) {
				settings.DefaultEnvID = env.ID
				if err := a.Svc.Settings.Save(settings); err != nil {
					return err
				}
				break
			}
		}
	}
	seen := []string{}
	if env, ok := a.Svc.Environments.Get(settings.DefaultEnvID); ok {
		seen = append(seen, strings.TrimSpace(env.Name))
	}
	for _, env := range envs {
		if env.ID == settings.DefaultEnvID {
			continue
		}
		name := strings.TrimSpace(env.Name)
		for _, previous := range seen {
			if strings.EqualFold(name, previous) {
				env.Name = a.uniqueEnvironmentName(name)
				if err := a.Svc.Environments.Save(env); err != nil {
					return err
				}
				name = env.Name
				break
			}
		}
		seen = append(seen, name)
	}
	return nil
}

func (a *App) workspaceCollectionID() string {
	if a.active >= 0 && a.active < len(a.tabs) {
		if id := a.Active().CollectionID; id != "" {
			if _, ok := a.Svc.Collections.Get(id); ok {
				return id
			}
		}
	}
	selectedID := a.Svc.Settings.Get().WorkspaceCollectionID
	if selectedID != "" {
		if _, ok := a.Svc.Collections.Get(selectedID); ok {
			return selectedID
		}
	}
	var firstID, firstName string
	for _, col := range a.Svc.Collections.List() {
		if col.ID == "" {
			continue
		}
		if firstID == "" || col.Name < firstName || (col.Name == firstName && col.ID < firstID) {
			firstID, firstName = col.ID, col.Name
		}
	}
	return firstID
}
