package stremio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnerBuildRespectsBothLocksAndAudit(t *testing.T) {
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	defaults, _ := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	a := &addon{cfg: config{CatalogConfig: "config", CatalogSnapshot: filepath.Join(data, "main", "snapshot")}}
	kids := &addon{cfg: config{CatalogConfig: "kids-config", KidsMode: true, CatalogSnapshot: filepath.Join(data, "kids", "snapshot")}}
	s := Server{ctx: context.Background(), profiles: []*addon{a, kids}}
	unlock, err := a.lockRefresh(s.ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"main", "kids"} {
		if err := s.StartCatalog(id, func() error { t.Fatal("audited busy build"); return nil }); !errors.Is(err, ErrCatalogBusy) {
			t.Fatal(err)
		}
	}
	unlock()
	refused := errors.New("audit unavailable")
	if err := s.StartCatalog("kids", func() error { return refused }); err != refused {
		t.Fatal(err)
	}
	unlock, err = kids.lockRefresh(s.ctx, 0)
	if err != nil {
		t.Fatal("audit failure kept locks", err)
	}
	unlock()
}
func TestCatalogViewReadsHeldAttemptAndBoundsLog(t *testing.T) {
	dir := t.TempDir()
	body := "== 2026-01-02T03:45:00+01:00 refresh main\n" + strings.Repeat("progress\n", 60) + "WARNING: row film shrank 40 -> 1\nnew snapshot lost too much; keeping the current one\n"
	path := filepath.Join(dir, "refresh.log")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	p := CatalogProfile{Profile: "main"}
	if err := p.readLog(path); err != nil {
		t.Fatal(err)
	}
	if p.Outcome != "held" || p.Shrunk["film"] != "40 → 1" || len(p.Log) != 50 || p.LastAttempt == "" {
		t.Fatalf("%+v", p)
	}
}

func TestCatalogSummariesAndRowsUseTheSameProfileSnapshot(t *testing.T) {
	profile := func(kids bool, title string) *addon {
		a := &addon{cfg: config{KidsMode: kids}}
		a.catalogSet.Store(&catalogSet{defs: []catalogDefinition{
			{ID: "films", ShortName: "Film"}, {ID: "empty"}, {ID: "search", Search: true}, {ID: "episodes", Episodes: "new"},
		}})
		a.snapshot.Store(&catalogSnapshot{GeneratedAt: "today", Catalogs: map[string][]catalogSnapshotItem{
			"films": {{Name: title, Poster: "poster", ReleaseInfo: "2026"}}, "search": {{Name: "hidden"}},
		}})
		return a
	}
	s := Server{profiles: []*addon{profile(false, "Adult"), profile(true, "Kids")}}
	for _, summary := range []bool{false, true} {
		got, err := s.CatalogProfiles(t.Context(), summary)
		if err != nil || len(got) != 2 || len(got[1].Rows) != 2 {
			t.Fatalf("catalogs=%+v err=%v", got, err)
		}
		row := got[1].Rows[0]
		if row.TitleCount != 1 || row.Titles == nil || summary != (len(row.Titles) == 0) || got[1].Rows[1].TitleCount != 0 {
			t.Fatalf("summary=%v row=%+v", summary, row)
		}
		if !summary && row.Titles[0].Name != "Kids" {
			t.Fatal(row)
		}
	}
	row, ok := s.CatalogRow("kids", "films")
	if !ok || row.TitleCount != 1 || row.Titles[0].Name != "Kids" {
		t.Fatal(row)
	}
	for _, id := range []string{"hidden", "episodes", "search"} {
		if _, ok := s.CatalogRow("main", id); ok {
			t.Fatal(id)
		}
	}
	if _, ok := s.CatalogRow("missing", "films"); ok {
		t.Fatal("crossed profile boundary")
	}
}
