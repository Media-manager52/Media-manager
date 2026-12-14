package stremio

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func profile5Release(id string) usenetRelease {
	return usenetRelease{ID: id, Title: "Ice.Age.2002.2160p.APPS.WEB-DL.DV.H.265-DRX", Facts: append(measuredFacts("en"),
		releaseFact{Name: "resolution", Values: []string{"2160p"}, State: "observed"},
		releaseFact{Name: "dynamic_range", Values: []string{"dolby_vision"}, State: "observed"},
		releaseFact{Name: "dv_profile", Values: []string{"5"}, State: "observed"},
		releaseFact{Name: "dv_compatibility", Values: []string{"0"}, State: "observed"})}
}

func TestDolbyVisionChoicePerViewer(t *testing.T) {
	entries := []streamEntry{{release: profile5Release("p5")}, {release: usenetRelease{ID: "hdr", Title: "Ice.Age.2002.2160p.WEB-DL.HDR.H.265-GRP"}}}
	ctx := func(choice string) context.Context {
		return withViewer(context.Background(), requestViewer{Name: "Far", Profile: "main", DolbyVision: choice})
	}
	yes := applyDolbyVisionChoice(ctx(DolbyVisionYes), entries)
	if len(yes) != 2 || needsDolbyVision(yes[0].release) || strings.Contains((streamCard{release: yes[0].release}).text(), dolbyVisionOnlyLabel) {
		t.Fatalf("DV TV still warned: %+v", yes[0].release.Facts)
	}
	if !needsDolbyVision(entries[0].release) {
		t.Fatal("the cached list was changed in place")
	}
	for _, choice := range []string{DolbyVisionUnknown, DolbyVisionNo} {
		if out := applyDolbyVisionChoice(ctx(choice), entries); len(out) != 2 || !needsDolbyVision(out[0].release) {
			t.Fatalf("%q changed the indexer cards", choice)
		}
	}
	if dolbyVisionCacheSuffix(ctx(DolbyVisionYes)) == dolbyVisionCacheSuffix(ctx(DolbyVisionNo)) || dolbyVisionCacheSuffix(ctx(DolbyVisionUnknown)) != "" || dolbyVisionCacheSuffix(ctx("odd")) != "" {
		t.Fatal("lists for different choices share a cache entry")
	}
}

func TestViewerDolbyVisionChoiceIsStored(t *testing.T) {
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	if _, err := store.add("Far", "main", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.update("far", nil, ptr("maybe"), nil, nil, nil, nil); err == nil {
		t.Fatal("invalid choice stored")
	}
	if _, err := store.update("Nobody", nil, ptr(DolbyVisionYes), nil, nil, nil, nil); err != ErrViewerNotFound {
		t.Fatalf("unknown viewer: %v", err)
	}
	viewer, err := store.update("far", nil, ptr(DolbyVisionYes), nil, nil, nil, nil)
	if err != nil || viewer.DolbyVision != DolbyVisionYes {
		t.Fatalf("set: %+v %v", viewer, err)
	}
	reloaded := newViewerStore(store.path)
	if found, ok := reloaded.lookup(viewer.Token); !ok || found.DolbyVision != DolbyVisionYes {
		t.Fatalf("not stored: %+v", found)
	}
}

func TestNoDolbyVisionLeavesProfile5OutOfTheWholeList(t *testing.T) {
	_, a := newTestAddon(t, &fakeMM{}, t.TempDir())
	a.cfg.UsenetEnabled, a.cfg.UsenetStateDir = true, t.TempDir()
	a.usenet = newUsenet(a)
	p5 := "11111111-1111-4111-8111-111111111111"
	a.usenet.mu.Lock()
	a.usenet.choices[p5] = choiceInfo{title: "Ice.Age.2002.DV-DRX", needsDolbyVision: true}
	a.usenet.mu.Unlock()
	library := map[string]any{"name": "1080p", "url": "https://addon.invalid/t/play/abc"}
	profile5 := map[string]any{"name": "4K Dolby Vision", "url": "https://addon.invalid/t/usenet/" + p5}
	no := withViewer(context.Background(), requestViewer{Name: "Far", DolbyVision: DolbyVisionNo})
	if out := a.withoutDolbyVisionOnly(no, []map[string]any{profile5, library}); len(out) != 1 || out[0]["url"] != library["url"] {
		t.Fatalf("library card did not replace the profile-5 card: %v", out)
	}
	if out := a.withoutDolbyVisionOnly(no, []map[string]any{profile5}); len(out) != 1 {
		t.Fatal("the only card was left out")
	}
	if out := a.withoutDolbyVisionOnly(context.Background(), []map[string]any{profile5, library}); len(out) != 2 {
		t.Fatal("a viewer without a choice lost a card")
	}
}

func TestAReplacementNeverBringsDolbyVisionOnly(t *testing.T) {
	tgt := target{Kind: "movie", IMDb: "tt0268380"}
	chosen := choiceInfo{target: tgt, year: 2002}
	if samePlaybackTarget(chosen, choiceInfo{target: tgt, year: 2002, needsDolbyVision: true}) {
		t.Fatal("a profile-5 file may replace a file every TV shows right")
	}
	chosen.needsDolbyVision = true
	if !samePlaybackTarget(chosen, choiceInfo{target: tgt, year: 2002}) {
		t.Fatal("a profile-5 choice cannot fall back to a normal file")
	}
}
