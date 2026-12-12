package stremio

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func previewPackFixture(t *testing.T, a *addon) (choiceInfo, string) {
	t.Helper()
	const first = "/nuvio/pack/Show.S05E01.mkv"
	const second = "/nuvio/pack/Show.S05E02.mkv"
	for _, raw := range []string{first, second} {
		name := filepath.Join(a.cfg.AltMountRoot, raw)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("episode"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	info := choiceInfo{target: target{Kind: "series", IMDb: "tt0388595", Season: 5, Episode: 1}, seasonPack: true, title: "Show.S05.DANISH.1080p", measured: true, measuredPath: first, audio: []string{"da"}, subtitles: []string{"da"}}
	a.usenet.rememberPack(info, first)
	info.target.Episode = 2
	return info, second
}

func TestPackPreviewDuringSearch(t *testing.T) {
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var calls atomic.Int32
	a, _ := readyTestAddon(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-release
		fmt.Fprintf(w, `{"data":{"releases":[{"id":%q,"title":"Other.S05E02.720p.WEB-DL","indexer":"Other"}]}}`, choiceID)
	})
	info, second := previewPackFixture(t, a)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	id := readyChoiceID(info.target, second)
	for range 2 {
		cards, err := a.streamsFor(ctx, info.target)
		if err != nil || len(cards) != 1 || !strings.HasSuffix(cards[0]["url"].(string), "/usenet/"+id) || !strings.Contains(cards[0]["title"].(string), "Sprog fra sæsonpakken") {
			t.Fatal("missing saved episode or language source", err)
		}
	}
	// The link already works before the search completes, even after restart.
	restored := newAddon(a.cfg, nil, cinemeta{})
	if path, err := restored.usenet.prepare(ctx, id); err != nil || path != second {
		t.Fatal("wrong episode", err)
	}
	cancel()
	unblock()
	waitFor(t, func() bool { a.streamsMu.Lock(); defer a.streamsMu.Unlock(); return len(a.streamLoads) == 0 })
	full, err := a.streamsFor(t.Context(), info.target)
	if err != nil || len(full) != 2 || calls.Load() != 1 || !strings.HasSuffix(full[0]["url"].(string), id) || !strings.HasSuffix(full[1]["url"].(string), choiceID) {
		t.Fatal("search lost or repeated", err)
	}
}

func TestKidsPackPreviewUsesMeasuredExceptionAndFileHealth(t *testing.T) {
	a := newAddon(config{KidsMode: true, ReadyFirst: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir()}, nil, cinemeta{})
	info, second := previewPackFixture(t, a)
	preview := func() int { return len(a.readyPreview(t.Context(), info.target, nil)) }
	if preview() != 1 {
		t.Fatal("missing measured Danish season")
	}
	info.measuredPath = second
	info.audio = []string{"en"}
	a.usenet.rememberPackMeasurement(info)
	if preview() != 0 {
		t.Fatal("Danish title or season overrode episode audio")
	}
	info.audio = []string{"da"}
	a.usenet.rememberPackMeasurement(info)
	if preview() != 1 {
		t.Fatal("missing measured episode")
	}
	a.usenet.evictPreparedByPath(second)
	if preview() != 0 {
		t.Fatal("damaged episode offered")
	}
	info.target.Episode = 3
	if preview() != 0 {
		t.Fatal("nonexistent episode offered")
	}
}
