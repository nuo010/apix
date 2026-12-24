package gui

import "strings"

// InitializeCollectionWorkspace seeds an empty store once at desktop startup.
func (a *App) InitializeCollectionWorkspace() error {
	settings := a.Svc.Settings.Get()
	if !settings.CollectionWorkspaceInitialized && len(a.Svc.Collections.List()) == 0 {
		if _, err := a.Svc.Collections.Create(a.S.Collections.WorkspaceDefaultName); err != nil {
			return err
		}
	}
	if err := a.normalizeEnvironmentNames(); err != nil {
		return err
	}
	settings = a.Svc.Settings.Get()
	if _, ok := a.Svc.Environments.Get(settings.DefaultEnvID); !ok {
		env, err := a.Svc.Environments.Create(a.uniqueEnvironmentName(a.S.Env.DefaultName))
		if err != nil {
			return err
		}
		settings.DefaultEnvID = env.ID
	}
	if _, ok := a.Svc.Environments.Get(settings.ActiveEnvID); !ok {
		settings.ActiveEnvID = settings.DefaultEnvID
	}
	settings.CollectionWorkspaceInitialized = true
	if !settings.Equal(a.Svc.Settings.Get()) {
		return a.Svc.Settings.Save(settings)
	}
	return nil
}

func (a *App) normalizeEnvironmentNames() error {
	settings := a.Svc.Settings.Get()
	envs := a.Svc.Environments.List()
	if _, ok := a.Svc.Environments.Get(settings.DefaultEnvID); !ok {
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
