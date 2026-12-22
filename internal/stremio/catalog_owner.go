package stremio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var ErrCatalogBusy = errors.New("another catalog refresh is running")
var ErrCatalogDisabled = errors.New("catalog refresh disabled")
var ErrCatalogMissing = errors.New("unknown catalog profile")

type CatalogTitle struct {
	Name   string `json:"name"`
	Poster string `json:"poster"`
	Year   string `json:"year"`
}
type CatalogRowView struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Library    string         `json:"library"`
	TitleCount int            `json:"title_count"`
	Titles     []CatalogTitle `json:"titles"`
	// Failing is true while the row's last build failed and was left out.
	Failing bool `json:"failing,omitempty"`
}
type CatalogProfile struct {
	Profile     string     `json:"profile"`
	SnapshotAt  string     `json:"snapshot_at"`
	LastAttempt string     `json:"last_attempt"`
	Outcome     string     `json:"outcome"`
	NextNight   *time.Time `json:"next_night,omitempty"`
	Running     bool       `json:"running"`
	// MissingTMDB means no TMDB key is known, so the rows stay empty.
	MissingTMDB bool              `json:"missing_tmdb"`
	MDBList     bool              `json:"mdblist"`
	Rows        []CatalogRowView  `json:"rows"`
	Log         []string          `json:"log"`
	Shrunk      map[string]string `json:"shrunk"`
}

func (s *Server) StartCatalog(profile string, audit func() error) error {
	for _, a := range s.profiles {
		if a.profileID() != profile {
			continue
		}
		script := catalogScript()
		if script == "" || a.cfg.CatalogConfig == "" || a.cfg.CatalogSnapshot == "" {
			return ErrCatalogDisabled
		}
		unlock, err := a.lockRefresh(s.ctx, 0)
		if err != nil {
			return err
		}
		if err = audit(); err != nil {
			unlock()
			return err
		}
		go func() {
			// Settings saved while this build runs are built after it.
			defer a.wakeCatalog()
			defer unlock()
			a.buildCatalog(s.ctx, script, s.secrets)
		}()
		return nil
	}
	return ErrCatalogMissing
}

func (s *Server) CatalogProfiles(ctx context.Context, summary bool) ([]CatalogProfile, error) {
	var profiles []CatalogProfile
	key := catalogMDBListKey(ctx, s.secrets) != ""
	for _, a := range s.profiles {
		p := CatalogProfile{Profile: a.profileID(), MissingTMDB: a.catalogMissesTMDB(ctx, s.secrets), MDBList: key, Rows: []CatalogRowView{}, Log: []string{}, Outcome: "unknown", Shrunk: map[string]string{}}
		if a.cfg.CatalogSnapshot != "" {
			dir := filepath.Dir(a.cfg.CatalogSnapshot)
			lock, err := os.Open(filepath.Join(dir, ".lock"))
			if err == nil {
				err = syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
				lock.Close()
				p.Running = errors.Is(err, syscall.EWOULDBLOCK)
				if err != nil && !p.Running {
					return nil, err
				}
			} else if !os.IsNotExist(err) {
				return nil, err
			}
			if err := p.readLog(filepath.Join(dir, "refresh.log")); err != nil {
				return nil, err
			}
			if catalogScript() != "" && a.cfg.CatalogConfig != "" {
				next := nextPremeasure(time.Now(), catalogRefreshAt(a.cfg.KidsMode))
				p.NextNight = &next
			}
		}
		snap := a.currentSnapshot()
		if snap != nil {
			p.SnapshotAt = snap.GeneratedAt
		}
		if a.cat() != nil {
			for _, d := range a.cat().defs {
				if d.Search || d.Episodes != "" {
					continue
				}
				if d.Playback != "" {
					p.Rows = append(p.Rows, a.withHealth(a.familyPopularRowView(d, summary)))
					continue
				}
				p.Rows = append(p.Rows, a.withHealth(catalogRowView(d, snap, summary)))
			}
		}
		profiles = append(profiles, p)
	}
	return profiles, nil
}

// CatalogRow reads the same immutable snapshot as the overview. Only
// curated rows visible in that profile may be expanded.
func (s *Server) CatalogRow(profile, id string) (CatalogRowView, bool) {
	for _, a := range s.profiles {
		if a.profileID() != profile || a.cat() == nil {
			continue
		}
		for _, d := range a.cat().defs {
			if d.ID == id && !d.Search && d.Episodes == "" {
				if d.Playback != "" {
					return a.withHealth(a.familyPopularRowView(d, false)), true
				}
				return a.withHealth(catalogRowView(d, a.currentSnapshot(), false)), true
			}
		}
	}
	return CatalogRowView{}, false
}

func catalogRowView(d catalogDefinition, snap *catalogSnapshot, summary bool) CatalogRowView {
	row := CatalogRowView{ID: d.ID, Name: d.ShortName, Library: d.Shelf, Titles: []CatalogTitle{}}
	if snap == nil {
		return row
	}
	items := snap.Catalogs[d.ID]
	row.TitleCount = len(items)
	if !summary {
		row.Titles = make([]CatalogTitle, 0, len(items))
		for _, item := range items {
			row.Titles = append(row.Titles, CatalogTitle{item.Name, item.Poster, item.ReleaseInfo})
		}
	}
	return row
}

func (p *CatalogProfile) readLog(path string) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	start := max(0, info.Size()-256*1024)
	raw, err := io.ReadAll(io.NewSectionReader(f, start, info.Size()-start))
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if start > 0 {
		lines = lines[1:]
	}
	if len(raw) == 0 {
		return nil
	}
	p.Log = lines[max(0, len(lines)-50):]
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 4 && fields[0] == "==" && fields[2] == "refresh" && fields[3] == p.Profile {
			p.LastAttempt = fields[1]
			p.Outcome = "unknown"
			p.Shrunk = map[string]string{}
		}
		if p.LastAttempt == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "installed "), strings.HasPrefix(line, "installerede "):
			p.Outcome = "installed"
		case line == "unchanged", line == "uændret":
			p.Outcome = "unchanged"
		case strings.HasPrefix(line, "new snapshot lost too much"), strings.HasPrefix(line, "den nye udgave mistede for meget"):
			p.Outcome = "held"
		case strings.HasPrefix(line, "catalog build failed:"), strings.HasPrefix(line, "katalogbyggeriet fejlede:"), strings.HasPrefix(line, "kataloggeneratoren fejlede:"), strings.Contains(line, "keeping the current"), strings.Contains(line, "beholder den nuværende"):
			p.Outcome = "failed"
		case strings.HasPrefix(line, "no TMDB access token"), strings.HasPrefix(line, "der er endnu ingen TMDB-adgangsnøgle"):
			// Once there is a key, the first build with it is still to come.
			if p.MissingTMDB {
				p.Outcome = "failed"
			}
		case strings.HasPrefix(line, "WARNING: row "), strings.HasPrefix(line, "ADVARSEL: rækken "):
			for _, format := range []string{"WARNING: row %s shrank %d -> %d", "ADVARSEL: rækken %s skrumpede %d -> %d"} {
				var id string
				var before, after int
				if _, err := fmt.Sscanf(line, format, &id, &before, &after); err == nil {
					p.Shrunk[id] = fmt.Sprintf("%d → %d", before, after)
					break
				}
			}
		}
	}
	return nil
}
