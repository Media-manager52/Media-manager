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
	if out := applyDolbyVisionChoice(ctx(DolbyVisionNo), entries); len(out) != 1 || out[0].release.ID != "hdr" {
		t.Fatalf("no DV: %+v", out)
	}
	if out := applyDolbyVisionChoice(ctx(DolbyVisionNo), entries[:1]); len(out) != 1 {
		t.Fatal("the only card was left out")
	}
	yes := applyDolbyVisionChoice(ctx(DolbyVisionYes), entries)
	if len(yes) != 2 || needsDolbyVision(yes[0].release) || strings.Contains((streamCard{release: yes[0].release}).text(), dolbyVisionOnlyLabel) {
		t.Fatalf("DV TV still warned: %+v", yes[0].release.Facts)
	}
	if !needsDolbyVision(entries[0].release) {
		t.Fatal("the cached list was changed in place")
	}
	if out := applyDolbyVisionChoice(ctx(DolbyVisionUnknown), entries); len(out) != 2 || !needsDolbyVision(out[0].release) {
		t.Fatal("unknown choice changed the list")
	}
	if dolbyVisionCacheSuffix(ctx(DolbyVisionYes)) == dolbyVisionCacheSuffix(ctx(DolbyVisionNo)) || dolbyVisionCacheSuffix(ctx(DolbyVisionUnknown)) != "" {
		t.Fatal("lists for different choices share a cache entry")
	}
}

func TestViewerDolbyVisionChoiceIsStored(t *testing.T) {
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	if _, err := store.add("Far", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.setDolbyVision("far", "maybe"); err == nil {
		t.Fatal("invalid choice stored")
	}
	if _, err := store.setDolbyVision("Nobody", DolbyVisionYes); err != ErrViewerNotFound {
		t.Fatalf("unknown viewer: %v", err)
	}
	viewer, err := store.setDolbyVision("far", DolbyVisionYes)
	if err != nil || viewer.DolbyVision != DolbyVisionYes {
		t.Fatalf("set: %+v %v", viewer, err)
	}
	reloaded := newViewerStore(store.path)
	if found, ok := reloaded.lookup(viewer.Token); !ok || found.DolbyVision != DolbyVisionYes {
		t.Fatalf("not stored: %+v", found)
	}
}
