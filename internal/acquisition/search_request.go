package acquisition

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/workflows"
)

func buildRequest(search postgres.SearchContext, config indexerConfig) newznab.SearchRequest {
	dialect := config.SearchDialects.Movie
	if search.Media.Kind == catalog.KindSeries {
		dialect = config.SearchDialects.Series
	}
	if dialect.Mode == "" {
		dialect = legacyDialect(config)
	}
	mode := dialect.Mode
	params := []newznab.Param{}
	// Indexers match release names, which use scene spelling: send
	// "Forraeder Under kutten", not "Forræder: Under kutten".
	title := searchTitle(search)
	scope, scopeOK := workflows.ParseVariant(search.Variant)
	if search.Media.Kind == catalog.KindSeries && scopeOK && (scope.Kind == workflows.VariantSeason || scope.Kind == workflows.VariantEpisode) {
		season := int(scope.Season)
		if mode == "tvsearch" {
			params = appendSupported(params, dialect, "q", title)
			params = appendIdentity(params, dialect, search.Media, "tvdb", "tvdbid")
			params = appendIdentity(params, dialect, search.Media, "tmdb", "tmdbid")
			params = appendIdentity(params, dialect, search.Media, "imdb", "imdbid")
			params = appendSupported(params, dialect, "season", strconv.Itoa(season))
			if scope.Kind == workflows.VariantEpisode {
				params = appendSupported(params, dialect, "ep", strconv.Itoa(int(scope.Episode)))
			}
			if search.Media.Year != nil {
				params = appendSupported(params, dialect, "year", strconv.Itoa(int(*search.Media.Year)))
			}
		} else {
			token := fmt.Sprintf("%s S%02d", title, season)
			if scope.Kind == workflows.VariantEpisode {
				token = fmt.Sprintf("%s S%02dE%02d", title, season, scope.Episode)
			}
			params = append(params, newznab.Param{Name: "q", Value: token})
		}
	} else {
		query := title
		if mode == "search" && search.Media.Year != nil {
			query = fmt.Sprintf("%s %d", query, *search.Media.Year)
		}
		params = appendSupported(params, dialect, "q", query)
		params = appendIdentity(params, dialect, search.Media, "imdb", "imdbid")
		params = appendIdentity(params, dialect, search.Media, "tmdb", "tmdbid")
		if search.Media.Year != nil {
			params = appendSupported(params, dialect, "year", strconv.Itoa(int(*search.Media.Year)))
		}
	}
	return newznab.SearchRequest{Mode: mode, Params: params, Categories: config.Categories, Limit: searchPageLimit(config), Extended: config.Extended}
}

func legacyDialect(config indexerConfig) newznab.SearchDialect {
	mode := strings.ToLower(strings.TrimSpace(config.Mode))
	switch mode {
	case "movie-search":
		mode = "movie"
	case "tv-search":
		mode = "tvsearch"
	case "movie", "tvsearch", "search":
	default:
		mode = "search"
	}
	params := []string{"q"}
	if mode == "movie" {
		params = append(params, "year")
	}
	if mode == "tvsearch" {
		params = append(params, "season")
	}
	return newznab.SearchDialect{Mode: mode, Params: params}
}

func appendSupported(params []newznab.Param, dialect newznab.SearchDialect, name, value string) []newznab.Param {
	if value != "" && dialect.Supports(name) {
		return append(params, newznab.Param{Name: name, Value: value})
	}
	return params
}

func appendIdentity(params []newznab.Param, dialect newznab.SearchDialect, media catalog.MediaItem, namespace, parameter string) []newznab.Param {
	if !dialect.Supports(parameter) {
		return params
	}
	for _, identity := range media.Identities {
		if identity.State != catalog.IdentityVerified || !strings.EqualFold(identity.Namespace, namespace) {
			continue
		}
		value := strings.TrimSpace(identity.Value)
		if namespace == "imdb" {
			value = strings.TrimPrefix(strings.ToLower(value), "tt")
		}
		return appendSupported(params, dialect, parameter, value)
	}
	return params
}

func parseRules(policy json.RawMessage) ([]releases.Rule, error) {
	var wrapper struct {
		Rules []releases.Rule `json:"rules"`
	}
	if err := json.Unmarshal(policy, &wrapper); err == nil && wrapper.Rules != nil {
		return wrapper.Rules, nil
	}
	var rules []releases.Rule
	if err := json.Unmarshal(policy, &rules); err != nil {
		return nil, err
	}
	return rules, nil
}

// workflowScopeRules returns the durable scope rules that are prepended to a
// workflow's quality policy. A complete-season workflow still requires a season
// pack. An episode workflow requires the exact released episode and a single
// episode release, so a currently airing season never downloads unrelated
// future episodes and never waits for a pack that cannot exist yet.
func workflowScopeRules(variant string) ([]releases.Rule, error) {
	scope, ok := workflows.ParseVariant(variant)
	if !ok {
		if strings.HasPrefix(variant, "season:") {
			return nil, errors.New("season workflow has an invalid variant")
		}
		return nil, nil
	}
	switch scope.Kind {
	case workflows.VariantSeason:
		return []releases.Rule{
			{Name: "Requested season", Fact: "season_number", AllowedValues: []string{strconv.Itoa(int(scope.Season))}, Kind: releases.RuleRequired, Unknown: releases.UnknownHold},
			{Name: "Complete season pack", Fact: "release_scope", AllowedValues: []string{"season_pack"}, Kind: releases.RuleRequired, Unknown: releases.UnknownHold},
			{Name: "Prefer complete season pack", Fact: "release_scope", AllowedValues: []string{"season_pack"}, Kind: releases.RulePreferred, Weight: 10000, Unknown: releases.UnknownAllow},
		}, nil
	case workflows.VariantEpisode:
		return []releases.Rule{
			{Name: "Requested season", Fact: "season_number", AllowedValues: []string{strconv.Itoa(int(scope.Season))}, Kind: releases.RuleRequired, Unknown: releases.UnknownHold},
			{Name: "Requested episode", Fact: "episode_number", AllowedValues: []string{strconv.Itoa(int(scope.Episode))}, Kind: releases.RuleRequired, Unknown: releases.UnknownHold},
			{Name: "Single episode release", Fact: "release_scope", AllowedValues: []string{"episode"}, Kind: releases.RuleRequired, Unknown: releases.UnknownHold},
		}, nil
	default:
		return nil, nil
	}
}
