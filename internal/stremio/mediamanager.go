package stremio

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// LibraryBackend reads active library items directly from PostgreSQL when
// wired by cmd/media-manager, avoiding paginated in-process HTTP loops.
// When nil, mediaManager falls back to paging GET /api/v1/media over HTTP.
type LibraryBackend interface {
	LoadLibrary(ctx context.Context) ([]LibraryItem, error)
	LookupByIMDb(ctx context.Context, kind, imdb string) (LibraryItem, bool, error)
}

type LibraryIdentity struct {
	Namespace string
	Value     string
	State     string
	Source    string
}

type LibraryCompany struct {
	Name string
}

type LibraryRating struct {
	Source     string
	Value      float64
	Votes      int
	Provenance string
}

type LibraryMetadata struct {
	Overview         string
	PosterURL        string
	Genres           []string
	Keywords         []string
	Countries        []string
	Networks         []LibraryCompany
	Companies        []LibraryCompany
	OriginalLanguage string
	ReleaseDate      string
	RuntimeMinutes   int
	Certification    string
	Status           string
	Ratings          []LibraryRating
}

type LibraryItem struct {
	ID            string
	Kind          string
	Title         string
	Year          int
	Identities    []LibraryIdentity
	Metadata      *LibraryMetadata
	PlayableFiles int
	CreatedAt     time.Time
}

func mediaItemFromLibrary(item LibraryItem) mediaItem {
	ids := make([]identity, len(item.Identities))
	for i, id := range item.Identities {
		ids[i] = identity(id)
	}
	var meta *mediaMetadata
	if item.Metadata != nil {
		m := item.Metadata
		nets := make([]metadataCompany, len(m.Networks))
		for i, n := range m.Networks {
			nets[i] = metadataCompany(n)
		}
		comps := make([]metadataCompany, len(m.Companies))
		for i, c := range m.Companies {
			comps[i] = metadataCompany(c)
		}
		ratings := make([]metadataRating, len(m.Ratings))
		for i, r := range m.Ratings {
			ratings[i] = metadataRating(r)
		}
		meta = &mediaMetadata{
			Overview:         m.Overview,
			PosterURL:        m.PosterURL,
			Genres:           m.Genres,
			Keywords:         m.Keywords,
			Countries:        m.Countries,
			Networks:         nets,
			Companies:        comps,
			OriginalLanguage: m.OriginalLanguage,
			ReleaseDate:      m.ReleaseDate,
			RuntimeMinutes:   m.RuntimeMinutes,
			Certification:    m.Certification,
			Status:           m.Status,
			Ratings:          ratings,
		}
	}
	return mediaItem{
		ID:            item.ID,
		Kind:          item.Kind,
		Title:         item.Title,
		Year:          item.Year,
		Identities:    ids,
		Metadata:      meta,
		PlayableFiles: item.PlayableFiles,
		CreatedAt:     item.CreatedAt,
	}
}

// mediaManager is a narrow client for the owner API. It only uses the read
// models plus the two create endpoints the owner UI uses to add media.
type mediaManager struct {
	base           string
	token          string
	client         *http.Client
	libraryBackend LibraryBackend

	mu         sync.Mutex
	library    *libraryIndex
	libraryAt  time.Time
	refreshing bool
	// loading lets one first read run while others wait for it.
	loading sync.Mutex
	ttl     time.Duration
}

type apiError struct {
	Status  int
	Code    string
	Message string
}

func (err *apiError) Error() string {
	if err.Message != "" {
		return fmt.Sprintf("Media Manager returned HTTP %d: %s", err.Status, err.Message)
	}
	return fmt.Sprintf("Media Manager returned HTTP %d", err.Status)
}
