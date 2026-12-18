package mediastore

import (
	"context"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
)

// MediaTitleGuess is one title parsed from a filename or folder, with its year
// when the name has one.
type MediaTitleGuess struct {
	Title string `json:"title"`
	Year  int    `json:"year,omitempty"`
}

// MediaTitleCandidate is the small identity returned for a guess: just enough
// for the owner to recognise and confirm the library title.
type MediaTitleCandidate struct {
	ID    uuid.UUID         `json:"id"`
	Kind  catalog.MediaKind `json:"kind"`
	Title string            `json:"title"`
	Year  *uint16           `json:"year,omitempty"`
}

// MediaTitleMatch echoes one guess and the exact active library title it
// matched, when there is one. With a guess year the same year must match;
// without a year the name must belong to exactly one active title.
type MediaTitleMatch struct {
	Title string               `json:"title"`
	Year  int                  `json:"year,omitempty"`
	Media *MediaTitleCandidate `json:"media,omitempty"`
}

// MatchMediaTitles matches a bounded batch of title guesses against the active
// library of one kind in a single pass. It reads only ids, titles and years of
// the requested kind—never metadata, identities or file details—and returns
// only the matched candidates, so the adoption review does not run a library
// search for every visible row.
func (store *MediaLibrary) MatchMediaTitles(ctx context.Context, kind catalog.MediaKind, guesses []MediaTitleGuess) ([]MediaTitleMatch, error) {
	if kind != catalog.KindMovie && kind != catalog.KindSeries {
		return nil, catalog.ErrInvalidMediaKind
	}
	results := make([]MediaTitleMatch, 0, len(guesses))
	if len(guesses) == 0 {
		return results, nil
	}
	rows, err := store.Pool.Query(ctx, `SELECT id::text,kind,title,year FROM media_items
		WHERE deleted_at IS NULL AND kind=$1
		ORDER BY title,year NULLS LAST,id`, string(kind))
	if err != nil {
		return nil, err
	}
	byTitle := map[string][]MediaTitleCandidate{}
	for rows.Next() {
		var idText, title string
		var year *int16
		candidate := MediaTitleCandidate{}
		if err := rows.Scan(&idText, &candidate.Kind, &title, &year); err != nil {
			rows.Close()
			return nil, err
		}
		id, err := uuid.Parse(idText)
		if err != nil {
			continue
		}
		candidate.ID = id
		candidate.Title = title
		if year != nil {
			converted := uint16(*year)
			candidate.Year = &converted
		}
		key := catalog.FoldTitle(title)
		if key != "" {
			byTitle[key] = append(byTitle[key], candidate)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	eligible := map[titleGuessKey]*MediaTitleCandidate{}
	for _, guess := range guesses {
		key := titleGuessKey{title: catalog.FoldTitle(guess.Title), year: guess.Year}
		candidate, seen := eligible[key]
		if !seen {
			candidate = matchMediaTitle(byTitle[key.title], key.year)
			eligible[key] = candidate
		}
		result := MediaTitleMatch{Title: guess.Title, Year: guess.Year}
		if candidate != nil {
			copy := *candidate
			result.Media = &copy
		}
		results = append(results, result)
	}
	return results, nil
}

type titleGuessKey struct {
	title string
	year  int
}

// matchMediaTitle applies the exact-match rule shared with the review screen:
// a year selects that title; without a year the name must be unambiguous.
func matchMediaTitle(candidates []MediaTitleCandidate, year int) *MediaTitleCandidate {
	if len(candidates) == 0 {
		return nil
	}
	if year > 0 {
		for index := range candidates {
			if candidates[index].Year != nil && int(*candidates[index].Year) == year {
				return &candidates[index]
			}
		}
		return nil
	}
	if len(candidates) == 1 {
		return &candidates[0]
	}
	return nil
}
