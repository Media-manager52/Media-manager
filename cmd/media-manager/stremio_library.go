package main

import (
	"context"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/stremio"
)

type pgLibraryBackend struct {
	store *postgres.Store
}

func newPGLibraryBackend(store *postgres.Store) stremio.LibraryBackend {
	if store == nil {
		return nil
	}
	return &pgLibraryBackend{store: store}
}

func libraryItemFromCatalog(item catalog.MediaItem) stremio.LibraryItem {
	ids := make([]stremio.LibraryIdentity, len(item.Identities))
	for i, id := range item.Identities {
		ids[i] = stremio.LibraryIdentity{
			Namespace: id.Namespace,
			Value:     id.Value,
			State:     string(id.State),
			Source:    id.Source,
		}
	}
	year := 0
	if item.Year != nil {
		year = int(*item.Year)
	}
	var meta *stremio.LibraryMetadata
	if item.Metadata != nil {
		m := item.Metadata
		runtime := 0
		if m.RuntimeMinutes != nil {
			runtime = int(*m.RuntimeMinutes)
		}
		nets := make([]stremio.LibraryCompany, len(m.Networks))
		for i, n := range m.Networks {
			nets[i] = stremio.LibraryCompany{Name: n.Name}
		}
		comps := make([]stremio.LibraryCompany, len(m.Companies))
		for i, c := range m.Companies {
			comps[i] = stremio.LibraryCompany{Name: c.Name}
		}
		ratings := make([]stremio.LibraryRating, len(m.Ratings))
		for i, r := range m.Ratings {
			ratings[i] = stremio.LibraryRating{
				Source:     r.Source,
				Value:      r.Value,
				Votes:      int(r.Votes),
				Provenance: r.Provenance,
			}
		}
		meta = &stremio.LibraryMetadata{
			Overview:         m.Overview,
			PosterURL:        m.PosterURL,
			Genres:           m.Genres,
			Keywords:         m.Keywords,
			Countries:        m.Countries,
			Networks:         nets,
			Companies:        comps,
			OriginalLanguage: m.OriginalLanguage,
			ReleaseDate:      m.ReleaseDate,
			RuntimeMinutes:   runtime,
			Certification:    m.Certification,
			Status:           m.Status,
			Ratings:          ratings,
		}
	}
	return stremio.LibraryItem{
		ID:            item.ID.String(),
		Kind:          string(item.Kind),
		Title:         item.Title,
		Year:          year,
		Identities:    ids,
		Metadata:      meta,
		PlayableFiles: item.PlayableFiles,
		CreatedAt:     item.CreatedAt,
	}
}

func (b *pgLibraryBackend) LoadLibrary(ctx context.Context) ([]stremio.LibraryItem, error) {
	items, err := b.store.ListAllMediaForStreaming(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]stremio.LibraryItem, 0, len(items))
	for _, item := range items {
		out = append(out, libraryItemFromCatalog(item))
	}
	return out, nil
}

func (b *pgLibraryBackend) LookupByIMDb(ctx context.Context, kind, imdb string) (stremio.LibraryItem, bool, error) {
	item, found, err := b.store.LookupMediaByIMDb(ctx, catalog.MediaKind(kind), imdb)
	if err != nil || !found {
		return stremio.LibraryItem{}, false, err
	}
	return libraryItemFromCatalog(item), true, nil
}
