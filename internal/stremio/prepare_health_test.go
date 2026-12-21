package stremio

import (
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

func TestPrepareHealthAcrossRestart(t *testing.T) {
	for _, tc := range []struct {
		status            int
		code              string
		blocked, fallback bool
		nights            int // before the night job skips it
	}{
		{422, "streaming_release_dead", true, true, nightsForFinal},
		{502, "streaming_release_ambiguous", true, false, nightsForFailed},
		{502, "streaming_preparation_failed", false, false, nightsForFailed},
		{502, "streaming_release_failed", true, true, nightsForFailed},
		{502, "streaming_episode_missing", false, true, nightsForFinal},
		{503, "streaming_preparation_unavailable", false, false, 0},
		{503, "streaming_retrieval_unavailable", true, true, nightsForUncertain},
		{504, "streaming_preparation_timeout", false, false, 0},
		{429, "rate_limited", false, false, 0},
		{500, "internal_error", false, false, 0},
		{410, "streaming_choice_expired", false, false, 0},
	} {
		t.Run(tc.code, func(t *testing.T) {
			var calls atomic.Int32
			mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"error":{"code":%q}}`, tc.code)
			}))
			defer mm.Close()
			cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, AddonToken: testToken}
			info := choiceInfo{target: target{Kind: "movie", IMDb: "tt1234567"}, title: "Movie", indexer: "A", healthKey: healthKey("A", "Movie", "77", "Group")}
			for pass := range 2 {
				u := newAddon(cfg, nil, cinemeta{}).usenet
				u.choices[choiceID] = info
				_, err := u.prepare(t.Context(), choiceID)
				if err == nil || safePreparationFailure(err) != tc.fallback || u.isBlocked(info.healthKey) != tc.blocked || blockablePrepareError(err) != tc.blocked {
					t.Fatalf("pass %d: error=%v fallback=%v blocked=%v blockable=%v", pass, err, safePreparationFailure(err), u.isBlocked(info.healthKey), blockablePrepareError(err))
				}
				if got := nightsBeforeSkip(err); got != tc.nights {
					t.Fatalf("pass %d: %d nights, want %d", pass, got, tc.nights)
				}
			}
			if calls.Load() != 1 {
				t.Fatalf("retrieved %d times", calls.Load())
			}
		})
	}
}

func TestOldCardSkipsDeadAndUsesOneReplacement(t *testing.T) {
	var calls atomic.Int32
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnprocessableEntity)
	}))
	defer mm.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, AddonToken: testToken}
	info := choiceInfo{target: target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 2}, year: 2020, title: "Show.S01E02", indexer: "A", rank: 1, seenAt: time.Now(), healthKey: healthKey("A", "Show.S01E02", "77", "Group")}
	u := newAddon(cfg, nil, cinemeta{}).usenet
	u.markReleaseDead(info.healthKey, info.indexer, info.title)
	original := u.dead[info.healthKey]
	second := info
	second.indexer = "B"
	second.healthKey = healthKey("B", info.title, "77", "Group")
	for range 2 {
		u = newAddon(cfg, nil, cinemeta{}).usenet
		u.choices[choiceID] = info
		u.choices["22222222-2222-4222-8222-222222222222"] = second
		_, err := u.prepare(t.Context(), choiceID)
		if !safePreparationFailure(err) || !u.dead[info.healthKey].Equal(original) {
			t.Fatal("retried or changed existing failure")
		}
		u.tryFallback(t.Context(), choiceID, err)
	}
	if calls.Load() != 1 || !u.isBlocked(second.healthKey) {
		t.Fatalf("got %d upstream calls; want only the alternative", calls.Load())
	}
}

func TestDeadReleaseExpiresAndOtherProviderStillPlays(t *testing.T) {
	const other = "22222222-2222-4222-8222-222222222222"
	const fresh = "33333333-3333-4333-8333-333333333333"
	const file = "/nuvio/Ready/file.mkv"
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, file), []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if (n == 1 && !strings.Contains(r.URL.Path, other)) || (n == 2 && !strings.Contains(r.URL.Path, fresh)) {
			t.Errorf("unexpected choice at call %d", n)
		}
		fmt.Fprintf(w, `{"data":{"path":%q}}`, file)
	}))
	defer mm.Close()
	u := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, AltMountRoot: root, AddonToken: testToken}, nil, cinemeta{}).usenet
	first := choiceInfo{target: target{Kind: "movie", IMDb: "tt1234567"}, year: 2020, title: "Example", indexer: "A", healthKey: healthKey("A", "Example", "77", "Group")}
	second := first
	second.indexer = "B"
	second.healthKey = healthKey("B", first.title, "77", "Group")
	u.choices[choiceID], u.choices[other] = first, second
	u.markReleaseDead(first.healthKey, first.indexer, first.title)
	_, err := u.prepare(t.Context(), choiceID)
	raw, info, ok := u.tryFallback(t.Context(), choiceID, err)
	if !ok || raw != file || info.indexer != "B" || calls.Load() != 1 || !u.isBlocked(first.healthKey) {
		t.Fatalf("fallback=%t, provider=%s, calls=%d", ok, info.indexer, calls.Load())
	}
	u.mu.Lock()
	u.dead[first.healthKey] = time.Now().Add(-deadReleaseTTL - time.Minute)
	u.choices[fresh] = first
	u.mu.Unlock()
	if raw, err := u.prepare(t.Context(), fresh); err != nil || raw != file || calls.Load() != 2 || u.isBlocked(first.healthKey) {
		t.Fatalf("after expiry: %v, calls=%d", err, calls.Load())
	}
}
