package model

import "testing"

func TestTreeInsertFindRemove(t *testing.T) {
	var items []Item
	items, _ = InsertItem(items, "", Item{Type: ItemFolder, ID: "f", Name: "F"})
	items, ok := InsertItem(items, "f", Item{Type: ItemRequest, ID: "r", Request: &Request{ID: "r"}})
	if !ok {
		t.Fatal("insert into folder failed")
	}
	if _, ok := InsertItem(items, "r", Item{ID: "x"}); ok {
		t.Fatal("insert under a request must fail")
	}
	if FindItem(items, "r") == nil {
		t.Fatal("nested item not found")
	}
	n := 0
	WalkRequests(items, func(*Request) { n++ })
	if n != 1 {
		t.Fatalf("walked %d requests", n)
	}
	items, ok = RemoveItem(items, "r")
	if !ok || FindItem(items, "r") != nil || len(items) != 1 {
		t.Fatal("remove failed")
	}
}

func TestTreeInsertItemAt(t *testing.T) {
	items := []Item{
		{ID: "a", Type: ItemRequest},
		{ID: "f", Type: ItemFolder, Items: []Item{{ID: "b", Type: ItemRequest}, {ID: "c", Type: ItemRequest}}},
	}
	items, ok := InsertItemAt(items, "f", Item{ID: "d", Type: ItemRequest}, 1)
	if !ok {
		t.Fatal("insert into folder failed")
	}
	if got := FindItem(items, "f").Items; len(got) != 3 || got[1].ID != "d" {
		t.Fatalf("folder children = %+v, want d between b and c", got)
	}
	// Out-of-range positions land at the end rather than dropping the item.
	items, _ = InsertItemAt(items, "f", Item{ID: "e", Type: ItemRequest}, 99)
	items, _ = InsertItemAt(items, "", Item{ID: "top", Type: ItemFolder}, -3)
	if got := FindItem(items, "f").Items; got[len(got)-1].ID != "e" {
		t.Fatalf("index past the end appended at %+v", got)
	}
	if items[len(items)-1].ID != "top" {
		t.Fatalf("negative index inserted at %+v", items)
	}
	if _, ok := InsertItemAt(items, "missing", Item{ID: "x"}, 0); ok {
		t.Fatal("insert under a missing folder succeeded")
	}
}
