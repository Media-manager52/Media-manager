package stremio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A dead release (missing articles) with no copy elsewhere moves on to the
// next release of the same episode in the order the viewer saw, skipping
// releases with weaker Danish subtitle evidence. Only one extra attempt.
func TestDeadReleaseFallsBackToNextShownRelease(t *testing.T) {
	weaker := "22222222-2222-4222-8222-222222222222"
	next := "33333333-3333-4333-8333-333333333333"
	later := "44444444-4444-4444-8444-444444444444"
	var calls atomic.Int32
	var prepared []string
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		prepared = append(prepared, r.URL.Path)
		if strings.Contains(r.URL.Path, choiceID) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"path":"/nuvio/Next.S01E04/file.mkv"}}`))
	}))
	defer mm.Close()
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "nuvio", "Next.S01E04"), 0755)
	_ = os.WriteFile(filepath.Join(root, "nuvio", "Next.S01E04", "file.mkv"), []byte("0123456789"), 0644)
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: testToken}, nil, cinemeta{})
	base := choiceInfo{target: target{Kind: "series", IMDb: "tt7631058", Season: 1, Episode: 4}, year: 2022, evidence: "Indexer reported Danish subtitles"}
	add := func(id, indexer, title, evidence string, rank int) {
		info := base
		info.indexer, info.title, info.evidence, info.rank = indexer, title, evidence, rank
		a.usenet.choices[id] = info
	}
	add(choiceID, "A", "Dead.S01E04.1080p.WEB-DL-X", base.evidence, 1)
	add(weaker, "B", "Weaker.S01E04.1080p.WEB-DL-Y", "", 2)
	add(next, "C", "Next.S01E04.1080p.WEB-DL-Z", base.evidence, 3)
	add(later, "D", "Later.S01E04.720p.WEB-DL-Z", base.evidence, 4)
	r := httptest.NewRequest("GET", "/"+testToken+"/usenet/"+choiceID, nil)
	r.Header.Set("Range", "bytes=2-4")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 206 || w.Body.String() != "234" {
		t.Fatalf("response=%d %q", w.Code, w.Body.String())
	}
	if calls.Load() != 2 || !strings.Contains(prepared[1], next) {
		t.Fatalf("preparations=%d %v, want the dead one then %s", calls.Load(), prepared, next)
	}
	if info := a.usenet.choice(choiceID); info.title != "Next.S01E04.1080p.WEB-DL-Z" {
		t.Fatalf("binding=%+v", info)
	}
}

// A release that was never shown in a list (rank 0) or another episode is
// never used as the automatic replacement.
func TestNextReleaseNeedsSameEpisodeAndShownCard(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	selected := choiceInfo{target: target{Kind: "series", IMDb: "tt7631058", Season: 1, Episode: 4}, year: 2022, indexer: "A", title: "Dead.S01E04", rank: 1}
	a.usenet.choices[choiceID] = selected
	hidden := selected
	hidden.indexer, hidden.title, hidden.rank = "B", "Hidden.S01E04", 0
	a.usenet.choices["22222222-2222-4222-8222-222222222222"] = hidden
	otherEpisode := selected
	otherEpisode.indexer, otherEpisode.title, otherEpisode.rank = "C", "Other.S01E05", 2
	otherEpisode.target.Episode = 5
	a.usenet.choices["33333333-3333-4333-8333-333333333333"] = otherEpisode
	if id, _, ok := a.usenet.alternateChoice(choiceID, true); ok {
		t.Fatalf("unexpected replacement %s", id)
	}
}

// Reaching the cap forgets only the oldest quarter, never the choice a viewer
// is picking from right now.
func TestChoiceCapKeepsRecentChoices(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	old := time.Now().Add(-time.Hour)
	for i := 0; i < maxChoices; i++ {
		a.usenet.choices[fmt.Sprintf("old-%d", i)] = choiceInfo{seenAt: old.Add(time.Duration(i) * time.Millisecond)}
	}
	a.usenet.choices["recent"] = choiceInfo{seenAt: time.Now()}
	a.usenet.mu.Lock()
	a.usenet.capChoicesLocked()
	a.usenet.mu.Unlock()
	if _, ok := a.usenet.choices["recent"]; !ok {
		t.Fatal("recent choice was forgotten")
	}
	if _, ok := a.usenet.choices["old-0"]; ok {
		t.Fatal("oldest choice was kept")
	}
	if n := len(a.usenet.choices); n < maxChoices*3/4-1 || n >= maxChoices {
		t.Fatalf("choices after cap=%d", n)
	}
}

// A finished preparation whose file AltMount removed is prepared again
// instead of failing with the vanished file; a fresh one is left alone.
func TestStalePreparedFileIsPreparedAgain(t *testing.T) {
	root := t.TempDir()
	var calls atomic.Int32
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = os.MkdirAll(filepath.Join(root, "nuvio", "New"), 0755)
		_ = os.WriteFile(filepath.Join(root, "nuvio", "New", "file.mkv"), []byte("0123456789"), 0644)
		_, _ = w.Write([]byte(`{"data":{"path":"/nuvio/New/file.mkv"}}`))
	}))
	defer mm.Close()
	state := t.TempDir()
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: state, AltMountRoot: root, MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: testToken}, nil, cinemeta{})
	a.usenet.choices[choiceID] = choiceInfo{target: target{Kind: "movie", IMDb: "tt0133093"}, year: 1999, indexer: "A", title: "Gone.1999.1080p"}
	stale, _ := json.Marshal(preparedStream{URL: "/nuvio/Gone/file.mkv", At: time.Now().Add(-time.Hour)})
	_ = os.WriteFile(filepath.Join(state, choiceID+".json"), stale, 0600)
	raw, err := a.usenet.prepare(t.Context(), choiceID)
	if err != nil || raw != "/nuvio/New/file.mkv" || calls.Load() != 1 {
		t.Fatalf("raw=%q err=%v calls=%d", raw, err, calls.Load())
	}
	// Fresh but not yet visible: keep waiting for the mount, do not re-prepare.
	second := "22222222-2222-4222-8222-222222222222"
	fresh, _ := json.Marshal(preparedStream{URL: "/nuvio/NotYet/file.mkv", At: time.Now()})
	_ = os.WriteFile(filepath.Join(state, second+".json"), fresh, 0600)
	if raw, _ := a.usenet.prepare(t.Context(), second); raw != "/nuvio/NotYet/file.mkv" || calls.Load() != 1 {
		t.Fatalf("fresh record re-prepared: raw=%q calls=%d", raw, calls.Load())
	}
}
