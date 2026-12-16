package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestViewerPreferencesDefaultAndPersistPerPerson(t *testing.T) {
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := store.add("Liv", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	mads, err := store.add("Mads", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Unset preferences fall back to Automatisk (device) and Ingen krav (language).
	if liv.Device != "" || liv.Language != "" || deviceHint(liv.Device) != "Vi følger profilens normale rækkefølge." || languageHint(liv.Language) == "" {
		t.Fatalf("new viewer defaults = %+v", liv)
	}
	if link := viewerLink("https://test.invalid", liv); link.Device != "" || link.Language != "" {
		t.Fatalf("viewer link defaults = %+v", link)
	}
	for _, language := range []string{LanguageDanishAudio, LanguageDanishSubtitles, LanguageAny} {
		saved, err := store.update("Liv", nil, nil, nil, nil, nil, nil, &language)
		if err != nil || saved.Language != language || saved.Token != liv.Token {
			t.Fatalf("language %q: %+v %v", language, saved, err)
		}
		reloaded, ok := newViewerStore(store.path).lookup(liv.Token)
		if !ok || reloaded.Language != language || reloaded.Device != "" {
			t.Fatalf("language %q not reloaded: %+v", language, reloaded)
		}
	}
	if other, ok := store.lookup(mads.Token); !ok || other.Language != "" {
		t.Fatalf("another person's language changed: %+v", other)
	}
	if _, err := store.update("Liv", nil, nil, nil, nil, nil, nil, ptr("klingon")); err != ErrViewerInvalid {
		t.Fatalf("invalid language err = %v", err)
	}
}

func TestLanguagePreferenceOrdersCardsAndIsolatesCache(t *testing.T) {
	cards := func() []map[string]any {
		return []map[string]any{
			{"url": "plain", "name": "4K", "title": "Engelsk tale"},
			{"url": "audio", "name": "1080p", "title": "Dansk tale"},
			{"url": "subs", "name": "1080p", "title": "Engelsk tale · Danske undertekster"},
		}
	}
	for _, tc := range []struct{ language, wants string }{
		{LanguageDanishAudio, "audio"},
		{LanguageDanishSubtitles, "subs"},
		{LanguageAny, "plain"},
	} {
		got := cards()
		orderForPreferences(got, nil, nil, "", tc.language, false)
		if got[0]["url"] != tc.wants {
			t.Fatalf("language %q first card = %v, want %s", tc.language, got[0], tc.wants)
		}
	}
	ctxAny := withViewer(context.Background(), requestViewer{})
	ctxAudio := withViewer(context.Background(), requestViewer{Language: LanguageDanishAudio})
	ctxSubs := withViewer(context.Background(), requestViewer{Language: LanguageDanishSubtitles})
	if viewerCacheSuffix(ctxAny) != "" || viewerCacheSuffix(ctxAudio) == viewerCacheSuffix(ctxSubs) || viewerCacheSuffix(ctxAudio) == "" {
		t.Fatalf("language cache suffixes not isolated: %q %q %q", viewerCacheSuffix(ctxAny), viewerCacheSuffix(ctxAudio), viewerCacheSuffix(ctxSubs))
	}
}

func TestLanguagePreferenceChangesNextSourceList(t *testing.T) {
	var calls atomic.Int32
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, _ *http.Request) {
		n := calls.Add(1)
		base := int(n) * 10
		releases := []usenetRelease{
			{ID: fmt.Sprintf("11111111-1111-4111-8111-%012d", base+1), Title: "Movie.1999.2160p.WEB-DL-GRP", Indexer: "Fixture", Facts: []releaseFact{
				{Name: measuredFactName, Values: []string{"measured"}, State: "observed"},
				{Name: "resolution", Values: []string{"2160p"}, State: "observed"},
				{Name: "audio_languages", Values: []string{"en"}, State: "observed"},
				{Name: "size", Values: []string{"40000000000"}, State: "observed"},
			}},
			{ID: fmt.Sprintf("11111111-1111-4111-8111-%012d", base+2), Title: "Movie.1999.1080p.WEB-DL.DKDUB-GRP", Indexer: "Fixture", Facts: []releaseFact{
				{Name: measuredFactName, Values: []string{"measured"}, State: "observed"},
				{Name: "resolution", Values: []string{"1080p"}, State: "observed"},
				{Name: "audio_languages", Values: []string{"da"}, State: "observed"},
				{Name: "size", Values: []string{"6000000000"}, State: "observed"},
			}},
			{ID: fmt.Sprintf("11111111-1111-4111-8111-%012d", base+3), Title: "Movie.1999.1080p.WEB-DL-GRP", Indexer: "Fixture", Facts: []releaseFact{
				{Name: measuredFactName, Values: []string{"measured"}, State: "observed"},
				{Name: "resolution", Values: []string{"1080p"}, State: "observed"},
				{Name: "audio_languages", Values: []string{"en"}, State: "observed"},
				{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"},
				{Name: "size", Values: []string{"5000000000"}, State: "observed"},
			}},
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": usenetResults{Releases: releases}})
	})
	audioCtx := withViewer(t.Context(), requestViewer{Language: LanguageDanishAudio})
	subsCtx := withViewer(t.Context(), requestViewer{Language: LanguageDanishSubtitles})
	audioCards, err := a.streamsFor(audioCtx, movie)
	if err != nil || len(audioCards) == 0 {
		t.Fatalf("audio cards: %v %v", audioCards, err)
	}
	firstAudio := audioCards[0]["title"].(string)
	if !strings.Contains(firstAudio, "Dansk tale") {
		t.Fatalf("danish audio preference did not put Danish speech first: %s", firstAudio)
	}
	subsCards, err := a.streamsFor(subsCtx, movie)
	if err != nil || len(subsCards) == 0 {
		t.Fatalf("subtitle cards: %v %v", subsCards, err)
	}
	firstSubs := subsCards[0]["title"].(string)
	if !strings.Contains(firstSubs, "Danske undertekster") {
		t.Fatalf("danish subtitle preference did not put Danish subtitles first: %s", firstSubs)
	}
	if calls.Load() != 1 {
		t.Fatalf("upstream searches = %d, want one shared raw search", calls.Load())
	}
}

func TestPortalSavesAllThreePreferencesPerPersonAndRejectsInvalid(t *testing.T) {
	f := newPortalFixture(t)
	other, err := f.viewers.add("Mads", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, body := f.post(t, f.server.URL, url.Values{
		"device": {"hd"}, "dolby_vision": {"no"}, "language": {"danish_subtitles"},
	})
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Gemt.") {
		t.Fatalf("save status %d body lacks confirmation", response.StatusCode)
	}
	saved, _ := f.viewers.lookup(f.liv.Token)
	if saved.Device != DeviceHD || saved.DolbyVision != DolbyVisionNo || saved.Language != LanguageDanishSubtitles {
		t.Fatalf("saved = %+v", saved)
	}
	if unchanged, _ := f.viewers.lookup(other.Token); unchanged.Device != "" || unchanged.DolbyVision != "" || unchanged.Language != "" {
		t.Fatalf("another person changed: %+v", unchanged)
	}
	_, page := get(t, f.server.URL+"/"+f.liv.Token+"/"+portalSegment)
	for _, want := range []string{
		"Hvilken slags skærm", "4K-tv", "HD-tv", "Mobil", "Automatisk", "Dolby Vision", "Ja", "Nej", "Ved ikke",
		"Sprog", "Dansk tale", "Dansk tekst", "Ingen krav",
		`value="hd" selected`, `value="no" selected`, `value="danish_subtitles" selected`,
		"Vi vælger 1080p-versioner der starter hurtigere.", "Vi vælger versioner med danske undertekster først.",
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("reloaded Min side lacks %q", want)
		}
	}
	for _, form := range []url.Values{
		{"device": {"8k"}, "dolby_vision": {"no"}, "language": {"danish_audio"}},
		{"device": {"hd"}, "dolby_vision": {"maybe"}, "language": {"danish_audio"}},
		{"device": {"hd"}, "dolby_vision": {"no"}, "language": {"klingon"}},
	} {
		_, body := f.post(t, f.server.URL, form)
		if !strings.Contains(body, "Det valg findes ikke. Prøv igen.") {
			t.Fatalf("invalid form accepted: %v", form)
		}
		saved, _ = f.viewers.lookup(f.liv.Token)
		if saved.Device != DeviceHD || saved.DolbyVision != DolbyVisionNo || saved.Language != LanguageDanishSubtitles {
			t.Fatalf("invalid form changed preferences: %+v", saved)
		}
	}
}

func TestGuestPassCannotChangeOwnersPreferences(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	owner, err := viewers.add("Mor", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(time.Hour)
	guest, err := viewers.add("Gæst", "main", &end)
	if err != nil {
		t.Fatal(err)
	}
	profile := &addon{cfg: config{PublicBaseURL: "https://addon.example.test"}, minSide: newMinSideLimiter()}
	post := func(token string, form map[string][]string) int {
		body := ""
		for key, values := range form {
			for _, value := range values {
				if body != "" {
					body += "&"
				}
				body += key + "=" + value
			}
		}
		request := httptest.NewRequest(http.MethodPost, "https://addon.example.test/"+token+"/min-side", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", "https://addon.example.test")
		recorder := httptest.NewRecorder()
		servePortal(recorder, request, viewers, nil, guest, profile, token)
		return recorder.Code
	}
	if code := post(guest.Token, url.Values{"device": {"mobile"}, "language": {"danish_audio"}}); code != http.StatusOK {
		t.Fatalf("guest post status %d", code)
	}
	if updated, _ := viewers.lookup(guest.Token); updated.Device != DeviceMobile || updated.Language != LanguageDanishAudio {
		t.Fatalf("guest preferences not saved: %+v", updated)
	}
	if unchanged, _ := viewers.lookup(owner.Token); unchanged.Device != "" || unchanged.DolbyVision != "" || unchanged.Language != "" {
		t.Fatalf("guest changed the owner's settings: %+v", unchanged)
	}
}

func TestPortalPreferenceFormUsesRateLimit(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := viewers.add("Liv", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	profile := &addon{cfg: config{PublicBaseURL: "https://addon.example.test"}, minSide: &minSideLimiter{
		limit: 1, window: time.Minute, now: func() time.Time { return now }, entries: map[string]minSideEntry{},
	}}
	post := func(device string) string {
		request := httptest.NewRequest(http.MethodPost, "https://addon.example.test/"+liv.Token+"/min-side", strings.NewReader("device="+device))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", "https://addon.example.test")
		recorder := httptest.NewRecorder()
		servePortal(recorder, request, viewers, nil, liv, profile, liv.Token)
		return recorder.Body.String()
	}
	if body := post(DeviceHD); !strings.Contains(body, "Gemt.") {
		t.Fatal("first post not saved")
	}
	if body := post(Device4K); !strings.Contains(body, "mange ændringer") {
		t.Fatal("rate limit not explained in Danish")
	}
	if saved, _ := viewers.lookup(liv.Token); saved.Device != DeviceHD {
		t.Fatalf("rate-limited post changed viewer: %+v", saved)
	}
}
