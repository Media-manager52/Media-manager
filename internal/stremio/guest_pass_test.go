package stremio

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestGuestPassStopsWorkingAtItsEnd(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	soon := time.Now().Add(time.Hour)
	guest, err := viewers.add("Gæst", "kids", &soon)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := viewers.lookup(guest.Token); !ok {
		t.Fatal("an active guest pass was refused")
	}
	server := newTeenKidsServerWith(t, viewers)
	if response, _ := get(t, server.URL+"/"+guest.Token+"/manifest.json"); response.StatusCode != http.StatusOK {
		t.Fatalf("active pass status %d", response.StatusCode)
	}

	past := time.Now().Add(-time.Minute)
	if _, err := viewers.update("Gæst", nil, nil, nil, nil, nil, &past); err != nil {
		t.Fatal(err)
	}
	if _, ok := viewers.lookup(guest.Token); ok {
		t.Fatal("an ended guest pass still works")
	}
	if response, _ := get(t, server.URL+"/"+guest.Token+"/manifest.json"); response.StatusCode != http.StatusNotFound {
		t.Fatalf("ended pass status %d", response.StatusCode)
	}
	// The owner still sees the person, so the pass can be renewed or removed.
	if list := viewers.list(); len(list) != 1 || list[0].ExpiresAt == nil {
		t.Fatalf("list = %+v", list)
	}

	// A zero time removes the end: the same address works again.
	if _, err := viewers.update("Gæst", nil, nil, nil, nil, nil, &time.Time{}); err != nil {
		t.Fatal(err)
	}
	if viewer, ok := viewers.lookup(guest.Token); !ok || viewer.ExpiresAt != nil {
		t.Fatalf("renewed pass = %+v, %v", viewer, ok)
	}
}
