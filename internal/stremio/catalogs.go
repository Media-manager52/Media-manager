package stremio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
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

// servesType reports whether a catalog request's type addresses this row:
// its shelf, or its media type (home rows, and links saved before rows had
// shelves).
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

// searchCatalogSuffix names a library's search-only catalog.
const searchCatalogSuffix = "-search"

func loadCatalogSet(path string) (*catalogSet, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file catalogConfigFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	set := &catalogSet{byID: map[string]catalogDefinition{}, episodesExclude: map[string]bool{}}
	for _, id := range file.EpisodesExclude {
		set.episodesExclude[strings.TrimSpace(id)] = true
	}
	for _, library := range file.Libraries {
		if library.Type != "movie" && library.Type != "series" {
			logf("catalog config: skipping %q: type must be movie or series", library.Name)
			continue
		}
		prefix := library.Prefix == nil || *library.Prefix
		info := catalogLibraryInfo{ID: strings.TrimSpace(library.ID), Name: strings.TrimSpace(library.Name), Type: library.Type, Teen: library.Teen}
		hasSnapshotRows := false
		for _, row := range library.Rows {
			enabled := row.Enabled == nil || *row.Enabled
			if !enabled {
				continue
			}
			id := strings.TrimSpace(row.ID)
			if id == "" {
				id = strings.TrimSpace(library.ID) + "-" + slug(row.Name)
			}
			if _, exists := set.byID[id]; exists {
				logf("catalog config: duplicate catalog id %q", id)
				continue
			}
			name := strings.TrimSpace(row.Name)
			short := strings.TrimPrefix(name, library.Name+" · ")
			rowPrefix := prefix
			if row.Prefix != nil {
				rowPrefix = *row.Prefix
			}
			if rowPrefix && !strings.HasPrefix(name, library.Name+" · ") {
				name = library.Name + " · " + name
			}
			filter := catalogFilter{All: []catalogFilter{library.Match, row.Match}}
			limit := row.Limit
			if limit <= 0 {
				limit = 30
			}
			if limit > catalogPageSize {
				limit = catalogPageSize
			}
			episodes := strings.TrimSpace(row.Episodes)
			if episodes != "" && (library.Type != "series" || (episodes != episodesNew && episodes != episodesUpcoming)) {
				logf("catalog config: skipping %q: episodes must be %q or %q on a series library", id, episodesNew, episodesUpcoming)
				continue
			}
			playback := strings.TrimSpace(row.Playback)
			if playback != "" && playback != playbackFamilyPopular {
				logf("catalog config: skipping %q: unknown playback source %q", id, playback)
				continue
			}
			if episodes == "" && playback == "" {
				hasSnapshotRows = true
			}
			set.defs = append(set.defs, catalogDefinition{ID: id, Type: library.Type, Name: name, Filter: filter, Sort: row.Sort, Limit: limit, ShortName: short, Home: row.Home, HomeMonths: row.HomeMonths, Library: info.ID, Episodes: episodes, Days: row.Days, Playback: playback, Shelf: info.Name})
			set.byID[id] = set.defs[len(set.defs)-1]
			info.Rows = append(info.Rows, id)
		}
		if info.ID == "" || info.Name == "" || len(info.Rows) == 0 {
			continue
		}
		if hasSnapshotRows {
			searchID := info.ID + searchCatalogSuffix
			if _, exists := set.byID[searchID]; exists {
				logf("catalog config: duplicate catalog id %q", searchID)
				continue
			}
			search := catalogDefinition{ID: searchID, Type: library.Type, Name: info.Name, ShortName: info.Name, Filter: library.Match, Limit: catalogPageSize, Library: info.ID, Search: true}
			set.defs = append(set.defs, search)
			set.byID[searchID] = search
		}
		set.libraries = append(set.libraries, info)
	}
	return set, nil
}
func slug(value string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(value) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// Manifest lists the catalogs: every row under its library's shelf (short
// name, never on the home screen), then the home rows a second time under
// their media type with the library in the name, then the search-only
// catalogs. Shelves come first so Nuvio's Discover lists the libraries in
// config order. genres holds a row's genre picker options (catalogExtras).
func (s *catalogSet) Manifest(genres map[string][]string) []map[string]any {
	if s == nil {
		return nil
	}
	shelves := make([]map[string]any, 0, len(s.defs))
	home := []map[string]any{}
	search := []map[string]any{}
	for _, def := range s.defs {
		if def.Playback != "" {
			// Filled from playback history; the addon lists it only when it
			// has enough titles (family_popular.go).
			continue
		}
		if def.Search {
			// Search-only: never a home row, and one search row per library.
			search = append(search, map[string]any{
				"type": def.Type,
				"id":   def.ID,
				"name": def.Name,
				"extra": []map[string]any{
					{"name": "search", "isRequired": true},
					{"name": "skip", "isRequired": false},
				},
			})
			continue
		}
		showHome := def.showInHome(catalogNow())
		shelf := def.Shelf
		if shelf == "" || shelf == def.Type {
			// No shelf of its own: one entry under the media type.
			name := def.ShortName
			if showHome {
				name = def.Name
			}
			home = append(home, map[string]any{
				"type":       def.Type,
				"id":         def.ID,
				"name":       name,
				"showInHome": showHome,
				"extra":      catalogExtras(genres[def.ID]),
			})
			continue
		}
		shelves = append(shelves, map[string]any{
			"type":       shelf,
			"id":         def.ID,
			"name":       def.ShortName,
			"showInHome": false,
			"extra":      catalogExtras(genres[def.ID]),
		})
		if showHome {
			// A front-page row needs its library in the name.
			home = append(home, map[string]any{
				"type":       def.Type,
				"id":         def.ID,
				"name":       def.Name,
				"showInHome": true,
				"extra":      catalogExtras(genres[def.ID]),
			})
		}
	}
	return append(append(shelves, home...), search...)
}

// Libraries returns the configured libraries in config order.
func (s *catalogSet) Libraries() []catalogLibraryInfo {
	if s == nil {
		return nil
	}
	return s.libraries
}

func (s *catalogSet) Lookup(id string) (catalogDefinition, bool) {
	if s == nil {
		return catalogDefinition{}, false
	}
	def, ok := s.byID[id]
	return def, ok
}

func (f catalogFilter) Matches(item mediaItem) bool {
	for _, child := range f.All {
		if !child.Matches(item) {
			return false
		}
	}
	if len(f.Any) > 0 {
		matched := false
		for _, child := range f.Any {
			if child.Matches(item) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if f.Not != nil && f.Not.Matches(item) {
		return false
	}
	metadata := item.Metadata
	if f.Year != nil && item.Year != *f.Year {
		return false
	}
	if f.YearMin != nil && (item.Year == 0 || item.Year < *f.YearMin) {
		return false
	}
	if f.YearMax != nil && (item.Year == 0 || item.Year > *f.YearMax) {
		return false
	}
	if len(f.CountriesAny) > 0 {
		if metadata == nil || !anyString(metadata.Countries, f.CountriesAny, countryEqual) {
			return false
		}
	}
	if len(f.OriginalLanguageAny) > 0 {
		if metadata == nil || !anyString([]string{metadata.OriginalLanguage}, f.OriginalLanguageAny, equalFold) {
			return false
		}
	}
	if len(f.GenresAny) > 0 {
		if metadata == nil || !anyString(metadata.Genres, f.GenresAny, genreEqual) {
			return false
		}
	}
	if len(f.GenresNone) > 0 && metadata != nil && anyString(metadata.Genres, f.GenresNone, genreEqual) {
		return false
	}
	if len(f.KeywordsAny) > 0 {
		if metadata == nil || !anyString(metadata.Keywords, f.KeywordsAny, containsFold) {
			return false
		}
	}
	if len(f.CompaniesAny) > 0 {
		if metadata == nil {
			return false
		}
		names := make([]string, 0, len(metadata.Companies))
		for _, company := range metadata.Companies {
			names = append(names, company.Name)
		}
		if !anyString(names, f.CompaniesAny, containsFold) {
			return false
		}
	}
	if len(f.NetworksAny) > 0 {
		if metadata == nil {
			return false
		}
		names := make([]string, 0, len(metadata.Networks))
		for _, network := range metadata.Networks {
			names = append(names, network.Name)
		}
		if !anyString(names, f.NetworksAny, containsFold) {
			return false
		}
	}
	if len(f.StatusAny) > 0 {
		if metadata == nil || !anyString([]string{metadata.Status}, f.StatusAny, equalFold) {
			return false
		}
	}
	if f.RatingMin != nil || f.VotesMin != nil {
		value, votes, ok := bestRating(metadata)
		if !ok {
			return false
		}
		if f.RatingMin != nil && value < *f.RatingMin {
			return false
		}
		if f.VotesMin != nil && votes < *f.VotesMin {
			return false
		}
	}
	if f.RuntimeMin != nil && (metadata == nil || metadata.RuntimeMinutes < *f.RuntimeMin) {
		return false
	}
	if f.RuntimeMax != nil && (metadata == nil || metadata.RuntimeMinutes == 0 || metadata.RuntimeMinutes > *f.RuntimeMax) {
		return false
	}
	if len(f.TitleContainsAny) > 0 && !anyString([]string{item.Title}, f.TitleContainsAny, containsFold) {
		return false
	}
	if len(f.TitleNotContainsAny) > 0 && anyString([]string{item.Title}, f.TitleNotContainsAny, containsFold) {
		return false
	}
	return true
}
func anyString(values, wanted []string, compare func(string, string) bool) bool {
	for _, value := range values {
		for _, want := range wanted {
			if compare(value, want) {
				return true
			}
		}
	}
	return false
}
func equalFold(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
func containsFold(a, b string) bool {
	return strings.Contains(strings.ToLower(a), strings.ToLower(strings.TrimSpace(b)))
}
func countryEqual(a, b string) bool { return countryKey(a) == countryKey(b) && countryKey(a) != "" }
func genreEqual(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if a == b {
		return true
	}
	groups := [][]string{
		{"crime", "kriminalitet"}, {"comedy", "komedie"}, {"family", "familie"}, {"documentary", "dokumentar"},
		{"mystery", "mysterium"}, {"adventure", "eventyr"}, {"horror", "gyser"}, {"romance", "romantik"},
		{"science fiction", "sci-fi", "sci fi", "science-fiction"}, {"children", "børn", "born"},
	}
	for _, group := range groups {
		hasA, hasB := false, false
		for _, value := range group {
			hasA = hasA || a == value
			hasB = hasB || b == value
		}
		if hasA && hasB {
			return true
		}
	}
	return false
}
func countryKey(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "denmark", "danmark", "dk":
		return "dk"
	case "united states", "united states of america", "usa", "us":
		return "us"
	case "united kingdom", "great britain", "uk", "gb":
		return "gb"
	case "canada", "ca":
		return "ca"
	case "australia", "au":
		return "au"
	case "germany", "deutschland", "de":
		return "de"
	case "france", "fr":
		return "fr"
	case "sweden", "sverige", "se":
		return "se"
	case "norway", "norge", "no":
		return "no"
	case "finland", "fi":
		return "fi"
	case "netherlands", "nl":
		return "nl"
	}
	return strings.ToLower(strings.TrimSpace(value))
}
func bestRating(metadata *mediaMetadata) (float64, int, bool) {
	if metadata == nil || len(metadata.Ratings) == 0 {
		return 0, 0, false
	}
	// Prefer a direct IMDb rating, then TMDB, then Simkl's IMDb evidence.
	// Simkl evidence is useful but is explicitly not a direct IMDb response.
	for _, rating := range metadata.Ratings {
		if strings.EqualFold(rating.Source, "imdb") && rating.Value > 0 && !strings.Contains(strings.ToLower(rating.Provenance), "not a direct") {
			return rating.Value, rating.Votes, true
		}
	}
	for _, rating := range metadata.Ratings {
		if strings.EqualFold(rating.Source, "tmdb") && rating.Value > 0 {
			return rating.Value, rating.Votes, true
		}
	}
	for _, source := range []string{"imdb", "simkl"} {
		for _, rating := range metadata.Ratings {
			if strings.EqualFold(rating.Source, source) && rating.Value > 0 {
				return rating.Value, rating.Votes, true
			}
		}
	}
	for _, rating := range metadata.Ratings {
		if rating.Value > 0 {
			return rating.Value, rating.Votes, true
		}
	}
	return 0, 0, false
}
func metaRuntime(minutes int) string {
	if minutes <= 0 {
		return ""
	}
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	return fmt.Sprintf("%dh %02dmin", minutes/60, minutes%60)
}
func sortCatalog(items []mediaItem, order string) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch order {
		case "rating_desc":
			av, ac, aok := bestRating(a.Metadata)
			bv, bc, bok := bestRating(b.Metadata)
			if aok != bok {
				return aok
			}
			if aok && av != bv {
				return av > bv
			}
			if aok && ac != bc {
				return ac > bc
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		case "votes_desc", "most_voted":
			_, ac, aok := bestRating(a.Metadata)
			_, bc, bok := bestRating(b.Metadata)
			if aok != bok {
				return aok
			}
			if ac != bc {
				return ac > bc
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		case "year_asc", "year_desc":
			if a.Year != b.Year {
				if order == "year_asc" {
					return a.Year < b.Year
				}
				return a.Year > b.Year
			}
			if order == "year_desc" {
				_, ac, aok := bestRating(a.Metadata)
				_, bc, bok := bestRating(b.Metadata)
				if aok != bok {
					return aok
				}
				if ac != bc {
					return ac > bc
				}
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		case "release_desc":
			if a.Metadata != nil && b.Metadata != nil && a.Metadata.ReleaseDate != b.Metadata.ReleaseDate {
				return a.Metadata.ReleaseDate > b.Metadata.ReleaseDate
			}
			if a.Year != b.Year {
				return a.Year > b.Year
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		case "title":
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		default: // created_desc
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.After(b.CreatedAt)
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		}
	})
}
func (a *addon) curatedCatalog(w http.ResponseWriter, r *http.Request, def catalogDefinition, extraRaw string) {
	extra, _ := url.ParseQuery(extraRaw)
	search := strings.ToLower(strings.TrimSpace(extra.Get("search")))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	genre := strings.TrimSpace(extra.Get("genre"))
	library, err := a.mm.Library(r.Context())
	if err != nil {
		logf("catalog %s: %v", def.ID, err)
		writeJSON(w, http.StatusOK, 0, map[string]any{"metas": []any{}})
		return
	}
	items := make([]mediaItem, 0, len(library.items))
	for _, item := range library.items {
		if item.Kind != def.Type || item.identity("imdb") == "" || !def.Filter.Matches(item) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(item.Title), search) {
			continue
		}
		if genre != "" && (item.Metadata == nil || !hasGenre(item.Metadata.Genres, genre)) {
			continue
		}
		items = append(items, item)
	}
	sortCatalog(items, def.Sort)
	limit := def.Limit
	if limit <= 0 {
		limit = 30
	}
	metas := make([]map[string]any, 0, limit)
	for index := max(skip, 0); index < len(items) && len(metas) < limit; index++ {
		metas = append(metas, metaPreview(items[index]))
	}
	writeJSON(w, http.StatusOK, 60, map[string]any{"metas": metas})
}

func catalogCounts(set *catalogSet, library *libraryIndex) (map[string]int, map[string][]string) {
	counts := map[string]int{}
	genres := map[string][]string{}
	if set == nil || library == nil {
		return counts, genres
	}
	for _, def := range set.defs {
		counter := &genreCounter{}
		for _, item := range library.items {
			if item.Kind == def.Type && item.identity("imdb") != "" && def.Filter.Matches(item) {
				counts[def.ID]++
				if item.Metadata != nil {
					counter.add(item.Metadata.Genres)
				}
			}
		}
		if !def.Search && def.Episodes == "" {
			// Episode rows list shows by air date and have no genre filter.
			genres[def.ID] = counter.options()
		}
	}
	return counts, genres
}
