package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestViewerDevicePersistsWithoutChangingAddressOrDolbyVision(t *testing.T) {
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	viewer, err := store.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, device := range []string{Device4K, DeviceHD, DeviceMobile, ""} {
		saved, err := store.update("Liv", nil, ptr(DolbyVisionNo), &device, nil, nil, nil)
		if err != nil || saved.Token != viewer.Token || viewerLink("https://test.invalid", saved).Device != device {
			t.Fatalf("device %q: %v", device, err)
		}
		if _, err := store.update("Liv", ptr("New"), nil, ptr("unknown"), nil, nil, nil); err != ErrViewerInvalid {
			t.Fatal("invalid device accepted")
		}
		reloaded, ok := newViewerStore(store.path).lookup(viewer.Token)
		if !ok || reloaded != saved || reloaded.DolbyVision != DolbyVisionNo || reloaded.Profile != "kids" {
			t.Fatal("viewer settings not preserved")
		}
	}
}

func TestDeviceOrderingAndCacheIsolation(t *testing.T) {
	var calls atomic.Int32
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var releases []usenetRelease
		for i, name := range []string{"2160p.BluRay.REMUX.TrueHD", "1080p.WEB-DL.AAC", "720p.WEB-DL.AAC"} {
			id := fmt.Sprintf("11111111-1111-4111-8111-%012d", int(n)*10+i)
			releases = append(releases, usenetRelease{ID: id, Title: "Movie.1999." + name, Indexer: "Fixture", Facts: []releaseFact{{Name: "size", Values: []string{fmt.Sprint([]int64{40 << 30, 6 << 30, 1 << 30}[i])}, State: "observed"}}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": usenetResults{Releases: releases}})
	})
	for _, test := range []struct{ device, first string }{{"", "1080p"}, {Device4K, "2160p"}, {DeviceHD, "1080p"}, {DeviceMobile, "1080p"}} {
		ctx := withViewer(t.Context(), requestViewer{Device: test.device, DolbyVision: DolbyVisionNo})
		for range 2 {
			cards, err := a.streamsFor(ctx, movie)
			if err != nil || len(cards) != 4 || streamResolution(cards[0]) != test.first {
				t.Fatalf("device %q: %v %v", test.device, cards, err)
			}
			for i, card := range cards {
				name := card["name"].(string)
				if strings.Contains(name, playLabel) || strings.Contains(name, "Førstevalg") != (i == 0) {
					t.Fatalf("ambiguous pick %d: %s", i, name)
				}
			}
			if !anyStartsAtOnce(cards) {
				t.Fatal("lost ready file")
			}
		}
	}
	// All four device preferences share one raw upstream search while keeping
	// their per-device cached card order isolated.
	if calls.Load() != 1 {
		t.Fatalf("searches: %d, want 1 shared raw search across device preferences", calls.Load())
	}
	a.dropStreams(movie)
	a.streamsMu.Lock()
	defer a.streamsMu.Unlock()
	if len(a.streamsCache) != 0 {
		t.Fatal("stale device variant")
	}
}

func TestDevicePicksAndMeasuredKidsSpeech(t *testing.T) {
	a := newAddon(config{KidsMode: true, ReadyFirst: true, UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	card := func(id, res, sound string, gb int64) map[string]any {
		return map[string]any{"url": id, "name": res, "title": sound, "behaviorHints": map[string]any{"videoSize": gb << 30}}
	}
	originals := []map[string]any{card("large", "1080p", "DTS-HD", 12), card("uhd", "4K", "Atmos", 22), card("hd", "1080p", "AAC", 6), card("pack", "720p", "Hele sæsonen i én pakke", 1), card("small", "720p", "AAC", 2)}
	for device, want := range map[string]string{"": "large", DeviceMobile: "small", DeviceHD: "hd", Device4K: "uhd"} {
		cards := append([]map[string]any(nil), originals...)
		orderForDevice(cards, device, false)
		if cards[0]["url"] != want {
			t.Errorf("%q: got %v", device, cards)
		}
		confirmed := a.fileStream(managedFile{ID: "confirmed", DestinationRelative: "Film.720p.mkv", QualityEvidence: &fileQualityEvidence{Facts: qualityFacts{AudioLanguages: []string{"da"}}}})
		tagged := a.usenet.releaseStream(usenetRelease{ID: "dub", Title: "Film.2160p.DKDUB"}, cardPlain)
		cards = append(cards, tagged, confirmed)
		a.orderProfileStreams(cards)
		orderForDevice(cards, device, true)
		got := tvChoices(cards)
		if got[0]["url"] != confirmed["url"] || got[1]["url"] != tagged["url"] {
			t.Fatalf("kids %q: %v", device, got)
		}
	}
}

func TestTVMeasuredResolutionWinsAndUnknownCannotFillHDSlot(t *testing.T) {
	a := newAddon(config{ReadyFirst: true}, nil, cinemeta{})
	var cards []map[string]any
	for i := range 4 {
		cards = append(cards, map[string]any{"url": fmt.Sprint(i), "name": "4K"})
	}
	hd := a.fileStream(managedFile{ID: "hd", DestinationRelative: "Movie.2160p.mkv", QualityEvidence: &fileQualityEvidence{Facts: qualityFacts{Resolution: "1080p"}}})
	unknown := map[string]any{"url": "unknown", "name": "Ukendt kvalitet"}
	if got := tvChoices(append(cards, unknown)); got[3]["url"] != "3" {
		t.Fatal("unknown displaced a 4K card")
	}
	cards[2] = unknown
	if got := tvChoices(append(cards, hd)); got[1]["url"] != hd["url"] || streamResolution(got[1]) != "1080p" {
		t.Fatalf("measured HD missing: %v", got)
	}
}

func TestAdaptivePreviewAndInvalidation(t *testing.T) {
	hd := map[string]any{"name": "1080p", "behaviorHints": map[string]any{"filename": "Movie.1080p.mkv"}}
	uhd := map[string]any{"name": "4K"}
	for _, tc := range []struct {
		cards []map[string]any
		want  time.Duration
	}{{[]map[string]any{hd}, 300 * time.Millisecond}, {[]map[string]any{uhd}, 1200 * time.Millisecond}, {[]map[string]any{hd, uhd}, 0}} {
		if delay := previewDelay(tc.cards); delay != tc.want {
			t.Fatal(delay)
		}
	}
	a := newAddon(config{}, nil, cinemeta{})
	key := "movie:tt0133093|device:hd"
	load, _, _ := a.startStreamLoad(t.Context(), key)
	defer a.finishStreamLoad(key, load)
	load.preview = []map[string]any{hd}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, cards, err := a.startStreamLoad(ctx, key); err != nil || len(cards) != 1 {
		t.Fatal("lost active preview", err)
	}
	a.invalidateRelease("Movie.1080p")
	if _, cards, err := a.startStreamLoad(ctx, key); err != context.DeadlineExceeded || len(cards) != 0 {
		t.Fatal("invalidated preview returned", err)
	}
}

func TestSelectedHDRestrictsEveryFallback(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	u := a.usenet
	movie := target{Kind: "movie", IMDb: "tt0133093"}
	chosen := choiceInfo{target: movie, year: 1999, title: "Movie.1999.2160p", resolution: "1080p", evidence: "Indexer reported", rank: 1, indexer: "A", seenAt: time.Now()}
	u.choices["chosen"] = storeChoice(chosen).choice(movie)
	for _, res := range []string{"2160p", "1440p", "unknown", "1080p", "720p"} {
		alt := chosen
		alt.title, alt.resolution, alt.rank, alt.indexer = "Copy."+res, res, 2, "B"
		u.choices["alternative"] = alt
		u.preparedTitles[normalizeReleaseTitle(alt.title)] = "/nuvio/test/movie.mkv"
		want := isHD(res)
		if _, _, ok := u.fallback("chosen"); ok != want {
			t.Errorf("prepared %s: %v", res, ok)
		}
		if _, _, ok := u.alternateChoice("chosen", true); ok != want {
			t.Errorf("ranked %s: %v", res, ok)
		}
		alt.title = chosen.title
		u.choices["alternative"] = alt
		if _, _, ok := u.alternateChoice("chosen", false); ok != want {
			t.Errorf("same name %s: %v", res, ok)
		}
	}
	// A release the owner has blocked, or one that failed for this title, does not
	// take over either, even when it is ready.
	t.Cleanup(func() { setReleaseBans(nil); setReleaseFailures(nil, time.Now()) })
	alt := chosen
	alt.title, alt.rank, alt.indexer = "Copy.1080p", 2, "B"
	u.choices["alternative"] = alt
	setReleaseBans([]ReleaseBan{{Key: normalizeReleaseBanKey(alt.title), Release: alt.title}})
	if _, _, ok := u.fallback("chosen"); ok {
		t.Error("a blocked release took over")
	}
	setReleaseBans(nil)
	setReleaseFailures([]ReleaseFailure{{ScopeKey: releaseScopeKey(movie.Kind, movie.IMDb), ReleaseKey: normalizeReleaseTitle(alt.title), ExpiresAt: time.Now().Add(time.Hour)}}, time.Now())
	if _, _, ok := u.fallback("chosen"); ok {
		t.Error("a failed release took over")
	}
	if fitsResolution("720p", "1080p") || fitsResolution("1080p", "") || !fitsResolution("1080p", "720p") {
		t.Fatal("wrong HD ceiling")
	}
}
