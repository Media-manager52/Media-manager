package acquisition

import (
	"context"
	"log/slog"
	"regexp"
	"strconv"
	"strings"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/releases"
)

func (s *BrowseService) browseNumbering(ctx context.Context, media catalog.MediaItem, in BrowseInput) packs.EpisodeNumbering {
	if in.Kind != catalog.KindSeries || !oldBoysVerifiedCatalogue(media) {
		return packs.EpisodeNumbering{}
	}
	numbering, err := s.Search.Store.BrowseEpisodeNumbering(ctx, media.ID, in.Season)
	if err != nil {
		slog.Warn("OldBoys calendar lookup unavailable", "season", in.Season)
		return packs.EpisodeNumbering{}
	}
	return numbering
}

func oldBoysBrowseMatches(o releases.Observation, media catalog.MediaItem, in BrowseInput) bool {
	return oldBoysMatch(o, media, in, packs.EpisodeNumbering{})
}

func oldBoysMatch(o releases.Observation, media catalog.MediaItem, in BrowseInput, n packs.EpisodeNumbering) bool {
	if o.ParseVersion != "oldboys-v1" {
		return false
	}
	if in.Kind == catalog.KindMovie {
		return mediaTitleMatches(o.Title, media) && browseMatches(o, media, in)
	}
	return oldBoysSeriesVerdict(o, media, in, n) == "match"
}

// A prefix alone also matches spin-offs. Require a saved name immediately
// followed by its scope, optionally preceded by the series premiere year.
// Parse the episode and season together so S01.E02 cannot become a pack.
var nativeScope = regexp.MustCompile(`(?i)(?:^|[ ._-])S([0-9]{1,3})(?:[ ._-]?E([0-9]{1,3}))?(?:$|[ ._-])`)
var nativeLooseEpisode = regexp.MustCompile(`(?i)(?:^|[ ._-])E[0-9]+`)
var nativeBroadcast = regexp.MustCompile(`(?i)(?:^|[ ._-])(?:S[0-9]{4}E[0-9]{1,3}|[0-9]{4}[._-][0-9]{2}[._-][0-9]{2})(?:$|[ ._-])`)

func oldBoysSeriesVerdict(o releases.Observation, media catalog.MediaItem, in BrowseInput, n packs.EpisodeNumbering) string {
	if o.ParseVersion != "oldboys-v1" || releases.FullDiscRelease(o.Title) {
		return "format"
	}
	if !mediaTitleMatches(o.Title, media) {
		return "title"
	}
	if conflictingIMDb(o, in) {
		return "identity"
	}
	for _, f := range o.Facts {
		for _, id := range media.Identities {
			if id.State != catalog.IdentityVerified || f.Name != id.Namespace+"_id" {
				continue
			}
			if f.State == releases.FactConflicting {
				return "identity"
			}
			for _, value := range f.Values {
				if !providerIdentityEqual(f.Name, value, id.Value) {
					return "identity"
				}
			}
		}
	}
	if span, spanned := releases.ParseEpisodeSpan(o.Title); spanned && !nativeBroadcast.MatchString(o.Title) {
		switch {
		case !nativeScopePrefix(span.Prefix(o.Title), media):
			return "title"
		case span.Season != int(in.Season):
			return "season"
		case !span.Playable(int(in.Episode)):
			return "episode"
		}
		return "match"
	}
	if releases.SeasonExtras(o.Title) {
		return "scope"
	}
	if m := nativeScope.FindStringSubmatchIndex(o.Title); m != nil {
		// Include the trailing separator in the check for another scope.
		rest := o.Title[m[1]-1:]
		if nativeScope.MatchString(rest) || nativeBroadcast.MatchString(o.Title) || (m[4] < 0 && nativeLooseEpisode.MatchString(rest)) {
			return "scope"
		}
		if !nativeScopePrefix(o.Title[:m[0]], media) {
			return "title"
		}
		season, _ := strconv.Atoi(o.Title[m[2]:m[3]])
		if season != int(in.Season) {
			return "season"
		}
		if m[4] >= 0 {
			episode, _ := strconv.Atoi(o.Title[m[4]:m[5]])
			if episode != int(in.Episode) {
				return "episode"
			}
		}
		return "match"
	}
	// A dated upload must identify one episode. An annual pack cannot be
	// selected safely using AltMount's ordinary season/episode selector.
	if m := nativeBroadcast.FindStringIndex(o.Title); m != nil {
		if !nativeScopePrefix(o.Title[:m[0]], media) {
			return "title"
		}
		ep, ok := n.BroadcastEpisode(o.Title)
		if ok && ep > 0 && n.Season == in.Season && ep == in.Episode && oldBoysVerifiedCatalogue(media) {
			return "match"
		}
		return "calendar"
	}
	return "scope"
}

func nativeScopePrefix(prefix string, media catalog.MediaItem) bool {
	key := strings.ToLower(releases.SearchQueryTitle(prefix))
	for _, name := range media.SavedTitles() {
		for _, spelling := range releases.TitleSpellings(name) {
			title := strings.ToLower(releases.SearchQueryTitle(spelling))
			if title != "" && (key == title || (media.Year != nil && key == title+" "+strconv.Itoa(int(*media.Year)))) {
				return true
			}
		}
	}
	return false
}
