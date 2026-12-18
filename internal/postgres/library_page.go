package postgres

import (
	"context"
	"sort"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/mediastore"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/media-manager/media-manager/internal/catalog"
)

// LibraryQuery selects one server-side page of the library page. Empty Kind,
// Status and Folder mean no filter; Sort is title, added, year_desc or
// year_asc. Limit is bounded to 1..200 and defaults to 100.
type LibraryQuery struct {
	Query  string
	Kind   catalog.MediaKind
	Status string
	Folder uuid.UUID
	Sort   string
	Limit  int
	Offset int
}

// LibraryKindCounts counts every active title per kind, independent of the
// page's search and filters, for the type selector and the heading.
type LibraryKindCounts struct {
	All    int `json:"all"`
	Movies int `json:"movies"`
	Series int `json:"series"`
}

// LibraryStatusCounts counts the chosen kind's titles per status filter,
// independent of the search and folder filter, for the status selector.
type LibraryStatusCounts struct {
	All        int `json:"all"`
	Missing    int `json:"missing"`
	Attention  int `json:"attention"`
	NotFetched int `json:"not_fetched"`
}

// LibraryFolderCount is the number of titles of the chosen kind with a
// current file in one library folder.
type LibraryFolderCount struct {
	RootID uuid.UUID `json:"root_id"`
	Count  int       `json:"count"`
}

// LibraryEntry is one title together with its status. Status is absent when
// the title could not be inspected, never a made-up empty status.
type LibraryEntry struct {
	catalog.MediaItem
	Status *MediaStatus `json:"status,omitempty"`
}

// LibraryPage is one bounded page of the library page's server-side list.
type LibraryPage struct {
	Items        []LibraryEntry       `json:"items"`
	Total        int                  `json:"total"`
	Limit        int                  `json:"limit"`
	Offset       int                  `json:"offset"`
	KindCounts   LibraryKindCounts    `json:"kind_counts"`
	StatusCounts LibraryStatusCounts  `json:"status_counts"`
	Folders      []LibraryFolderCount `json:"folders"`
	// Unknown is the number of titles of the chosen kind without a status; the
	// website shows them as unknown instead of letting a status filter hide them
	// silently.
	Unknown int `json:"unknown"`
}

type libraryCandidate struct {
	item   catalog.MediaItem
	search catalog.SearchCandidate
}

// LibraryPage filters, sorts and pages the library in PostgreSQL's storage
// layer, returning only the requested page of full titles. The browser no
// longer has to load every title before it can search, filter or show more.
func (store *Store) LibraryPage(ctx context.Context, query LibraryQuery) (LibraryPage, error) {
	if query.Limit < 1 || query.Limit > 200 {
		query.Limit = 100
	}
	if query.Offset < 0 {
		query.Offset = 0
	}
	candidates, err := store.libraryCandidates(ctx)
	if err != nil {
		return LibraryPage{}, err
	}
	snapshot, err := store.mediaStatusSnapshot(ctx)
	if err != nil {
		return LibraryPage{}, err
	}
	page := LibraryPage{Limit: query.Limit, KindCounts: LibraryKindCounts{}, StatusCounts: LibraryStatusCounts{}, Folders: []LibraryFolderCount{}, Items: []LibraryEntry{}}
	folderCounts := map[uuid.UUID]int{}
	for index := range candidates {
		candidate := &candidates[index]
		page.KindCounts.All++
		switch candidate.item.Kind {
		case catalog.KindMovie:
			page.KindCounts.Movies++
		case catalog.KindSeries:
			page.KindCounts.Series++
		}
		if query.Kind != "" && candidate.item.Kind != query.Kind {
			continue
		}
		page.StatusCounts.All++
		status := snapshot.statuses[candidate.item.ID]
		if status == nil {
			page.Unknown++
			continue
		}
		if status.Missing > 0 {
			page.StatusCounts.Missing++
		}
		if status.Attention {
			page.StatusCounts.Attention++
		}
		if !status.InPlex && status.Missing == 0 {
			page.StatusCounts.NotFetched++
		}
		for _, rootID := range status.RootIDs {
			folderCounts[rootID]++
		}
	}
	for rootID, count := range folderCounts {
		page.Folders = append(page.Folders, LibraryFolderCount{RootID: rootID, Count: count})
	}
	sort.Slice(page.Folders, func(i, j int) bool { return page.Folders[i].RootID.String() < page.Folders[j].RootID.String() })

	matches := make([]libraryEntryMatch, 0, len(candidates))
	for _, candidate := range candidates {
		if query.Kind != "" && candidate.item.Kind != query.Kind {
			continue
		}
		if strings.TrimSpace(query.Query) != "" && !catalog.MatchesSearch(candidate.search, query.Query) {
			continue
		}
		status := snapshot.statuses[candidate.item.ID]
		if query.Status != "" && !matchesLibraryStatus(status, query.Status) {
			continue
		}
		if query.Folder != uuid.Nil() && (status == nil || !rootListContains(status.RootIDs, query.Folder)) {
			continue
		}
		matches = append(matches, libraryEntryMatch{item: candidate.item, status: status})
	}
	sortLibraryMatches(matches, query.Sort)
	page.Total = len(matches)
	page.Offset = query.Offset
	if page.Offset > page.Total {
		page.Offset = page.Total
	}
	end := page.Offset + query.Limit
	if end > page.Total {
		end = page.Total
	}
	selected := matches[page.Offset:end]
	items := make([]catalog.MediaItem, len(selected))
	idStrings := make([]string, len(selected))
	for index, entry := range selected {
		items[index] = entry.item
		idStrings[index] = entry.item.ID.String()
	}
	items, err = store.AttachMediaDetails(ctx, items, idStrings)
	if err != nil {
		return LibraryPage{}, err
	}
	for index, entry := range selected {
		page.Items = append(page.Items, LibraryEntry{MediaItem: items[index], Status: entry.status})
	}
	return page, nil
}

type libraryEntryMatch struct {
	item   catalog.MediaItem
	status *MediaStatus
}

func (store *Store) libraryCandidates(ctx context.Context) ([]libraryCandidate, error) {
	rows, err := store.Pool.Query(ctx, `SELECT m.id::text,m.kind,m.title,m.year,m.revision,m.created_at,m.updated_at,
		COALESCE(md.data->>'original_title',''),COALESCE(md.data->'aliases','[]'::jsonb)
		FROM media_items m LEFT JOIN media_metadata md ON md.media_id=m.id
		WHERE m.deleted_at IS NULL
		ORDER BY m.title,m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := []libraryCandidate{}
	for rows.Next() {
		var idText, kind, title, original string
		var year *int16
		var revision int64
		var createdAt, updatedAt time.Time
		var aliasesJSON []byte
		if err := rows.Scan(&idText, &kind, &title, &year, &revision, &createdAt, &updatedAt, &original, &aliasesJSON); err != nil {
			return nil, err
		}
		id, err := uuid.Parse(idText)
		if err != nil {
			continue
		}
		item := catalog.MediaItem{ID: id, Kind: catalog.MediaKind(kind), Title: title, Revision: uint64(revision), CreatedAt: createdAt, UpdatedAt: updatedAt}
		search := catalog.SearchCandidate{ID: id, Title: title}
		if year != nil {
			converted := uint16(*year)
			item.Year = &converted
			search.Year = &converted
		}
		if original != "" {
			search.Names = append(search.Names, original)
		}
		search.Names = append(search.Names, mediastore.MetadataAliasNames(aliasesJSON)...)
		candidates = append(candidates, libraryCandidate{item: item, search: search})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return candidates, nil
}

func matchesLibraryStatus(status *MediaStatus, filter string) bool {
	if status == nil {
		return false
	}
	switch filter {
	case "missing":
		return status.Missing > 0
	case "attention":
		return status.Attention
	case "not_fetched":
		return !status.InPlex && status.Missing == 0
	default:
		return true
	}
}

func rootListContains(roots []uuid.UUID, wanted uuid.UUID) bool {
	for _, root := range roots {
		if root == wanted {
			return true
		}
	}
	return false
}

func sortLibraryMatches(matches []libraryEntryMatch, order string) {
	danish := collate.New(language.Danish, collate.Loose, collate.Numeric)
	byTitle := func(a, b catalog.MediaItem) bool {
		if compared := danish.CompareString(a.Title, b.Title); compared != 0 {
			return compared < 0
		}
		return a.ID.String() < b.ID.String()
	}
	sort.SliceStable(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		switch order {
		case "added":
			at, bt := addedTime(a.status), addedTime(b.status)
			if !at.Equal(bt) {
				if at.IsZero() {
					return false
				}
				if bt.IsZero() {
					return true
				}
				return at.After(bt)
			}
		case "year_desc":
			if ya, yb := yearValue(a.item.Year, 0), yearValue(b.item.Year, 0); ya != yb {
				return ya > yb
			}
		case "year_asc":
			if ya, yb := yearValue(a.item.Year, 9999), yearValue(b.item.Year, 9999); ya != yb {
				return ya < yb
			}
		}
		return byTitle(a.item, b.item)
	})
}

func addedTime(status *MediaStatus) time.Time {
	if status == nil || status.AddedAt == nil {
		return time.Time{}
	}
	return status.AddedAt.UTC()
}

func yearValue(year *uint16, missing int) int {
	if year == nil {
		return missing
	}
	return int(*year)
}
