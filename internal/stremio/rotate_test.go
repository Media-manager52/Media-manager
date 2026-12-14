package stremio

import (
	"context"
	"path/filepath"
	"testing"
)

func TestRotateGivesANewAddressAndKeepsThePerson(t *testing.T) {
	for _, withBackend := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "viewers.json")
		store := newViewerStore(path)
		if withBackend {
			var err error
			store, err = newViewerStoreWithBackend(context.Background(), path, &memoryViewerBackend{})
			if err != nil {
				t.Fatal(err)
			}
		}
		before, err := store.add("Liv", "kids", nil)
		if err != nil {
			t.Fatal(err)
		}
		after, err := store.rotate("liv")
		if err != nil {
			t.Fatal(err)
		}
		if after.Token == before.Token || after.ID != before.ID || after.Profile != "kids" {
			t.Fatalf("backend=%v before=%+v after=%+v", withBackend, before, after)
		}
		if _, ok := store.lookup(before.Token); ok {
			t.Fatalf("backend=%v: old address still works", withBackend)
		}
		if viewer, ok := store.lookup(after.Token); !ok || viewer.Name != "Liv" {
			t.Fatalf("backend=%v: new address does not work", withBackend)
		}
		if _, err := store.rotate("Nobody"); err != ErrViewerNotFound {
			t.Fatalf("unknown err = %v", err)
		}
	}
}
