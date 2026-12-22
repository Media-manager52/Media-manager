package stremio

import (
	"slices"
	"time"
)

var catalogNow = time.Now

// The curated catalog engine is deliberately data-driven. config/catalogs.json
// mirrors the Plex gateway rows, but every filter is evaluated against the
// metadata Media Manager already stores for the library.
type catalogConfigFile struct {
	Libraries []catalogLibrary `json:"libraries"`
	// Match is the profile-wide filter the generator applies to every
	// library. The addon does not evaluate it itself; the catalog linter
	// reads its max_age to know the profile's age limit.
	Match catalogFilter `json:"match"`
	// EpisodesExclude lists IMDb ids kept out of the Nye afsnit and
	// Kommende afsnit rows (web shows and wrestling with an episode most
	// days); they stay in their other rows.
	EpisodesExclude []string `json:"episodes_exclude"`
}
type catalogLibrary struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Type   string        `json:"type"`
	Match  catalogFilter `json:"match"`
	Prefix *bool         `json:"prefix"`
	Rows   []catalogRow  `json:"rows"`
	// Teen marks the kids profile's teen section ("Unge"), which a profile
	// can leave out by installing the addon's "uden-unge" URL (teen.go).
	Teen bool `json:"teen"`
}
type catalogRow struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Enabled    *bool         `json:"enabled"`
	Prefix     *bool         `json:"prefix"`
	Match      catalogFilter `json:"match"`
	Sort       string        `json:"sort"`
	Limit      int           `json:"limit"`
	Home       bool          `json:"home"`
	HomeMonths []int         `json:"home_months,omitempty"`
	Note       string        `json:"note"`
	// Episodes makes a series row an episode row: "new" lists shows with an
	// episode aired in the last Days, "upcoming" the next announced episode
	// in the coming Days (see episodes.go).
	Episodes string `json:"episodes"`
	Days     int    `json:"days"`
	// Playback marks a row the addon fills from playback history instead of
	// the snapshot (see family_popular.go).
	Playback string `json:"playback"`
}
type catalogFilter struct {
	All                 []catalogFilter `json:"all,omitempty"`
	Any                 []catalogFilter `json:"any,omitempty"`
	Not                 *catalogFilter  `json:"not,omitempty"`
	CountriesAny        []string        `json:"countries_any,omitempty"`
	GenresAny           []string        `json:"genres_any,omitempty"`
	GenresNone          []string        `json:"genres_none,omitempty"`
	KeywordsAny         []string        `json:"keywords_any,omitempty"`
	CompaniesAny        []string        `json:"companies_any,omitempty"`
	NetworksAny         []string        `json:"networks_any,omitempty"`
	StatusAny           []string        `json:"status_any,omitempty"`
	OriginalLanguageAny []string        `json:"original_language_any,omitempty"`
	YearMin             *int            `json:"year_min,omitempty"`
	YearMax             *int            `json:"year_max,omitempty"`
	RatingMin           *float64        `json:"rating_min,omitempty"`
	VotesMin            *int            `json:"votes_min,omitempty"`
	RuntimeMin          *int            `json:"runtime_min,omitempty"`
	RuntimeMax          *int            `json:"runtime_max,omitempty"`
	TitleContainsAny    []string        `json:"title_contains_any,omitempty"`
	TitleNotContainsAny []string        `json:"title_not_contains_any,omitempty"`
	Year                *int            `json:"year,omitempty"`
	// MaxAge and MinAge are enforced by the Python snapshot generator, not
	// by Matches (which filters Media Manager library items). The catalog
	// linter reads MaxAge to check kids rows against their age limit.
	MaxAge *int `json:"max_age,omitempty"`
	MinAge *int `json:"min_age,omitempty"`
}
type catalogDefinition struct {
	ID     string
	Type   string
	Name   string
	Filter catalogFilter
	Sort   string
	Limit  int
	// ShortName is the row name without the library prefix; it is what a
	// row is called inside its library, where the prefix is redundant.
	ShortName string
	// Home rows are the few a library puts on the front page (⌂ in the Plex
	// plan); every other row lives only inside its library collection.
	// HomeMonths optionally restricts front-page placement to specific months
	// (1-12, e.g. [11, 12] for Christmas rows) while keeping the row inside
	// its library collection year-round.
	Home       bool
	HomeMonths []int
	// Library is the id of the library the row belongs to.
	Library string
	// Search marks the one search-only catalog per library, so a search
	// returns one row per library instead of one per curated row.
	Search bool
	// Episodes ("new" or "upcoming") and Days describe an episode row.
	Episodes string
	Days     int
	// Playback is the dynamic source of a row filled from playback history.
	Playback string
	// Shelf is the type the row is listed under in the manifest: its
	// library's name. Nuvio's Discover screen offers one Type per catalog
	// type, so each library becomes a Type with only its own rows, instead
	// of every library's rows under "Film" or "Serie". The titles keep their
	// real type (Type). Search catalogs have no shelf.
	Shelf string
}

func (d catalogDefinition) showInHome(now time.Time) bool {
	if !d.Home {
		return false
	}
	if len(d.HomeMonths) == 0 {
		return true
	}
	return slices.Contains(d.HomeMonths, int(now.Month()))
}

// manifestType is the type the row is listed under: its shelf, or its media
// type when it has no shelf of its own.
func (d catalogDefinition) manifestType() string {
	if d.Shelf == "" {
		return d.Type
	}
	return d.Shelf
}

// manifestName is the name the row is listed under. Without a shelf of its
// own nothing else says which library a front-page row comes from.
func (d catalogDefinition) manifestName() string {
	if d.manifestType() == d.Type && d.showInHome(catalogNow()) {
		return d.Name
	}
	return d.ShortName
}

// servesType reports whether a catalog request's type addresses this row:
// its shelf, or its media type (links saved while home rows were also listed
// under it, or before rows had shelves).
func (d catalogDefinition) servesType(kind string) bool {
	return kind == d.Type || (d.Shelf != "" && kind == d.Shelf)
}

// catalogLibraryInfo is a library as Nuvio collections present it: one tile
// whose tabs are the library's rows in config order.
type catalogLibraryInfo struct {
	ID   string
	Name string
	Type string
	Rows []string
	Teen bool
}

// cat is the current curated catalog settings, or nil without them.
func (a *addon) cat() *catalogSet { return a.catalogSet.Load() }

type catalogSet struct {
	defs            []catalogDefinition
	byID            map[string]catalogDefinition
	libraries       []catalogLibraryInfo
	episodesExclude map[string]bool
}
