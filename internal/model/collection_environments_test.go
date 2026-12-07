package model

import "testing"

func TestCollectionEnvironmentScopeEqual(t *testing.T) {
	base := &CollectionEnvironmentScope{
		VisibleIDs: []string{"env-1"},
		ActiveID:   "env-1",
		Local: []Environment{{
			Version:   1,
			ID:        "local-1",
			Name:      "Local",
			Variables: []KV{{Key: "host", Value: "localhost", Description: "local"}},
		}},
	}
	if !base.Equal(base.Clone()) {
		t.Fatal("cloned scope should equal original")
	}
	if (*CollectionEnvironmentScope)(nil).Equal(base) || base.Equal(nil) {
		t.Fatal("nil scope should not equal non-nil scope")
	}
	if !(*CollectionEnvironmentScope)(nil).Equal(nil) {
		t.Fatal("nil scope should equal nil scope")
	}

	nilVisible := &CollectionEnvironmentScope{VisibleIDs: nil}
	emptyVisible := &CollectionEnvironmentScope{VisibleIDs: []string{}}
	if nilVisible.Equal(emptyVisible) {
		t.Fatal("nil VisibleIDs (show all) must not equal empty VisibleIDs (show none)")
	}

	changedVar := base.Clone()
	changedVar.Local[0].Variables[0].Value = "127.0.0.1"
	if base.Equal(changedVar) {
		t.Fatal("scope with modified variable should not equal original")
	}

	changedActive := base.Clone()
	changedActive.ActiveID = "env-2"
	if base.Equal(changedActive) {
		t.Fatal("scope with modified ActiveID should not equal original")
	}
}
