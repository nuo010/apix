package model

import "slices"

type CollectionEnvironmentScope struct {
	VisibleIDs []string      `json:"visibleIds,omitzero"`
	Local      []Environment `json:"local,omitempty"`
	ActiveID   string        `json:"activeId,omitempty"`
}

func (scope *CollectionEnvironmentScope) Clone() *CollectionEnvironmentScope {
	if scope == nil {
		return nil
	}
	copy := *scope
	copy.VisibleIDs = slices.Clone(scope.VisibleIDs)
	copy.Local = slices.Clone(scope.Local)
	for index := range copy.Local {
		copy.Local[index].Variables = slices.Clone(copy.Local[index].Variables)
	}
	return &copy
}

func (scope *CollectionEnvironmentScope) Shows(id string) bool {
	return id != "" && (scope == nil || scope.VisibleIDs == nil || slices.Contains(scope.VisibleIDs, id))
}

func (scope *CollectionEnvironmentScope) FindLocal(id string) (Environment, bool) {
	if scope != nil && id != "" {
		for _, env := range scope.Local {
			if env.ID == id {
				return env, true
			}
		}
	}
	return Environment{}, false
}

func (scope *CollectionEnvironmentScope) Equal(other *CollectionEnvironmentScope) bool {
	if scope == other {
		return true
	}
	if scope == nil || other == nil {
		return false
	}
	if scope.ActiveID != other.ActiveID || (scope.VisibleIDs == nil) != (other.VisibleIDs == nil) || !slices.Equal(scope.VisibleIDs, other.VisibleIDs) {
		return false
	}
	if len(scope.Local) != len(other.Local) {
		return false
	}
	for i := range scope.Local {
		a, b := scope.Local[i], other.Local[i]
		if a.Version != b.Version || a.ID != b.ID || a.Name != b.Name || !slices.Equal(a.Variables, b.Variables) {
			return false
		}
	}
	return true
}
