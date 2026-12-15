package stremio

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
)

// catalogSnapshot is a prebuilt, provider-independent catalog dataset. It is
// generated from TMDB/MDBList; the addon never asks Plex or Media Manager which
// titles exist when serving these rows.
type catalogSnapshot struct {
	GeneratedAt string                           `json:"generated_at"`
	Source      string                           `json:"source"`
	Catalogs    map[string][]catalogSnapshotItem `json:"catalogs"`

	byID map[string]catalogSnapshotItem
	// genres holds each row's genre picker options (genres.go).
	genres map[string][]string
}

type catalogSnapshotItem struct {
	TMDBID      int      `json:"tmdb_id,omitempty"`
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	Poster      string   `json:"poster"`
	Background  string   `json:"background,omitempty"`
	ReleaseInfo string   `json:"releaseInfo"`
	IMDbRating  *float64 `json:"imdbRating"`
	Genres      []string `json:"genres"`
	Description string   `json:"description"`
	// Language is the original language (ISO 639-1), when the snapshot has it.
	Language string `json:"language,omitempty"`
	// Age is the youngest age the title is rated for. It is nil when the
	// snapshot predates the age field or the title has no rating; the catalog
	// linter uses it to flag kids rows above their age limit.
	Age *int `json:"age,omitempty"`
}

func loadCatalogSnapshot(path string) (*catalogSnapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseCatalogSnapshot(raw, path)
}

func parseCatalogSnapshot(raw []byte, path string) (*catalogSnapshot, error) {
	var snapshot catalogSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if len(snapshot.Catalogs) == 0 {
		return nil, fmt.Errorf("%s contains no catalogs", path)
	}
	snapshot.byID = make(map[string]catalogSnapshotItem)
	snapshot.genres = make(map[string][]string)
	for id, items := range snapshot.Catalogs {
		counter := &genreCounter{}
		for _, item := range items {
			if item.ID != "" {
				snapshot.byID[item.ID] = item
			}
			counter.add(item.Genres)
		}
		snapshot.genres[id] = counter.options()
	}
	return &snapshot, nil
}

// Genres returns the genre picker options of every row.
func (s *catalogSnapshot) Genres() map[string][]string {
	if s == nil {
		return nil
	}
	return s.genres
}

func (s *catalogSnapshot) Has(id string) bool {
	if s == nil {
		return false
	}
	return len(s.Catalogs[id]) > 0
}

func (s *catalogSnapshot) Lookup(id string) (catalogSnapshotItem, bool) {
	if s == nil {
		return catalogSnapshotItem{}, false
	}
	item, ok := s.byID[id]
	return item, ok
}

// snapshotMeta returns the title/year used to search indexers without another
// Cinemeta lookup. Catalog titles already carry this metadata.
func (a *addon) snapshotMeta(kind, imdb string) (string, int, bool) {
	item, ok := a.currentSnapshot().Lookup(imdb)
	if !ok || item.Name == "" || (item.Type != "" && item.Type != kind) {
		return "", 0, false
	}
	year, _ := strconv.Atoi(item.ReleaseInfo)
	if year < 1880 {
		return "", 0, false
	}
	return item.Name, year, true
}
