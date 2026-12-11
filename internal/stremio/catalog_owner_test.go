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
