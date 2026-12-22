package stremio

import (
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestStoppedPlayerLeavesTheLiveView proves that a player closing its
// connection in the middle of a file is noticed every time. The failed write
// can reach the handler before net/http has cancelled the request.
func TestStoppedPlayerLeavesTheLiveView(t *testing.T) {
	_, mm, kids := newKidsAddonWithService(t)
	mm.files["file-emhe"] = mm.details["m-emhe"]["files"].([]any)[0].(map[string]any)
	kids.cfg.AddonToken = kidsTestToken
	// A file far larger than the socket buffers, so the player always leaves
	// in the middle of a transfer.
	big := 0
	err := filepath.WalkDir(kids.cfg.AltMountRoot, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			big++
			return os.Truncate(path, 256<<20)
		}
		return err
	})
	if err != nil || big == 0 {
		t.Fatalf("grow the test files: %d %v", big, err)
	}
	owner := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://owner.example.test", AltMountRoot: kids.cfg.AltMountRoot}, kids.mm, cinemeta{})
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, _ := store.add("Liv", "kids", nil)
	tracker := newPlaybackTracker("")
	handler, err := newProfileHandler(store, tracker, owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	stuck := 0
	const watches = 200
	for watch := range watches {
		connection, err := net.Dial("tcp", server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fmt.Fprintf(connection, "GET /%s/play/file-emhe/episode.mkv HTTP/1.1\r\nHost: example.test\r\nRange: bytes=0-\r\n\r\n", liv.Token)
		if _, err := io.CopyN(io.Discard, connection, 2<<20); err != nil {
			t.Fatalf("watch %d: %v", watch, err)
		}
		connection.Close()
		deadline := time.Now().Add(5 * time.Second)
		for {
			tracker.mu.Lock()
			open, closed := 0, true
			for _, session := range tracker.sessions {
				open += session.open
				closed = closed && !session.clientClosedAt.IsZero()
			}
			tracker.mu.Unlock()
			if open == 0 {
				if !closed {
					stuck++
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the transfer never ended")
			}
			time.Sleep(time.Millisecond)
		}
	}
	if stuck > 0 {
		t.Fatalf("%d of %d stopped players still looked like they were playing", stuck, watches)
	}
}

// A film stopped a moment ago has left Afspilning and is not in the history
// yet. Something was played all the same.
func TestPlayedKnowsWhatStoppedAMomentAgo(t *testing.T) {
	server := &Server{tracker: newPlaybackTracker("")}
	if server.Played() {
		t.Fatal("played before anything was")
	}
	now := time.Now()
	server.tracker.sessions["one"] = &liveSession{
		PlaybackSession: PlaybackSession{ID: "one", Title: "Frost", IMDb: "tt2294629", SizeBytes: 100 << 20, BytesSent: 60 << 20, PositionBytes: 60 << 20, StartedAt: now.Add(-time.Minute), LastActivity: now.Add(-20 * time.Second)},
		clientClosedAt:  now.Add(-20 * time.Second),
	}
	if live, history := server.Playback(false); len(live)+len(history) != 0 {
		t.Fatalf("the test no longer tests anything: %v %v", live, history)
	}
	if !server.Played() {
		t.Fatal("what was just stopped does not count")
	}
}
