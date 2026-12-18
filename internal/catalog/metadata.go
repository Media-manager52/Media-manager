package catalog

import (
	"strconv"
	"strings"
	"time"
)

var metadataSourceHosts = map[string]map[string]bool{
	"tmdb":  {"www.themoviedb.org": true, "themoviedb.org": true},
	"tvdb":  {"thetvdb.com": true, "www.thetvdb.com": true},
	"simkl": {"simkl.com": true, "www.simkl.com": true},
	"imdb":  {"imdb.com": true, "www.imdb.com": true},
}

func NormalizeMetadata(input *MediaMetadata, now time.Time) (*MediaMetadata, error) {
	if input == nil {
		return nil, nil
	}
	result := *input
	result.OriginalTitle = boundedText(result.OriginalTitle, 500)
	result.Overview = boundedText(result.Overview, 20_000)
	result.Tagline = boundedText(result.Tagline, 1_000)
	result.OriginalLanguage = boundedText(result.OriginalLanguage, 32)
	result.Format = boundedText(result.Format, 100)
	result.Status = boundedText(result.Status, 100)
	result.Certification = boundedText(result.Certification, 32)
	if result.ReleaseDate != "" && !validDate(result.ReleaseDate) || result.EndDate != "" && !validDate(result.EndDate) {
		return nil, ErrInvalidMetadata
	}
	if result.RuntimeMinutes != nil && *result.RuntimeMinutes == 0 {
		// Providers commonly return 0 for an unknown runtime. Keep the fact
		// unknown instead of failing an otherwise valid record.
		result.RuntimeMinutes = nil
	}
	if result.RuntimeMinutes != nil && *result.RuntimeMinutes > 1_440 {
		return nil, ErrInvalidMetadata
	}
	if result.SeasonCount != nil && (*result.SeasonCount == 0 || *result.SeasonCount > 10_000) || result.EpisodeCount != nil && (*result.EpisodeCount == 0 || *result.EpisodeCount > 1_000_000) {
		return nil, ErrInvalidMetadata
	}
	if !validArtworkURL(result.PosterURL) || !validArtworkURL(result.BackdropURL) {
		return nil, ErrInvalidMetadata
	}
	result.Genres = canonicalStrings(result.Genres, 100, 100)
	result.Keywords = canonicalStrings(result.Keywords, 200, 100)
	result.Countries = canonicalStrings(result.Countries, 50, 32)
	if len(input.Genres) > 100 || len(input.Keywords) > 200 || len(input.Countries) > 50 || len(input.Networks) > 50 || len(input.Companies) > 100 || len(input.Credits) > 100 || len(input.Aliases) > 100 || len(input.Sources) > 20 || len(input.Ratings) > 10 || len(input.Events) > 200 {
		return nil, ErrInvalidMetadata
	}
	result.Networks = make([]MetadataNetwork, 0, len(input.Networks))
	seenNetworks := map[string]struct{}{}
	for _, network := range input.Networks {
		network.Name, network.Country, network.Kind, network.Source = boundedText(network.Name, 200), boundedText(network.Country, 32), boundedText(network.Kind, 100), normalizedProvider(network.Source)
		if network.Name == "" || network.Source == "" {
			continue
		}
		key := strings.ToLower(network.Name + "\x00" + network.Country + "\x00" + network.Source)
		if _, duplicate := seenNetworks[key]; duplicate {
			continue
		}
		seenNetworks[key] = struct{}{}
		result.Networks = append(result.Networks, network)
	}
	result.Companies = make([]MetadataCompany, 0, len(input.Companies))
	seenCompanies := map[string]struct{}{}
	for _, company := range input.Companies {
		company.Name, company.Country, company.Kind, company.Source = boundedText(company.Name, 200), boundedText(company.Country, 32), boundedText(company.Kind, 100), normalizedProvider(company.Source)
		if company.Name == "" || company.Source == "" {
			continue
		}
		key := strings.ToLower(company.Name + "\x00" + company.Country + "\x00" + company.Kind + "\x00" + company.Source)
		if _, duplicate := seenCompanies[key]; duplicate {
			continue
		}
		seenCompanies[key] = struct{}{}
		result.Companies = append(result.Companies, company)
	}
	result.Credits = make([]MetadataCredit, 0, len(input.Credits))
	seenCredits := map[string]struct{}{}
	for _, credit := range input.Credits {
		credit.Name, credit.Role, credit.Character, credit.Source = boundedText(credit.Name, 200), boundedText(credit.Role, 100), boundedText(credit.Character, 500), normalizedProvider(credit.Source)
		if credit.Name == "" || credit.Role == "" || credit.Source == "" || !validArtworkURL(credit.ProfileURL) {
			continue
		}
		key := strings.ToLower(credit.Name + "\x00" + credit.Role + "\x00" + credit.Character + "\x00" + credit.Source)
		if _, duplicate := seenCredits[key]; duplicate {
			continue
		}
		seenCredits[key] = struct{}{}
		result.Credits = append(result.Credits, credit)
	}
	result.Aliases = make([]MetadataAlias, 0, len(input.Aliases))
	seenAliases := map[string]struct{}{}
	for _, alias := range input.Aliases {
		alias.Name, alias.Language, alias.Source = boundedText(alias.Name, 500), boundedText(alias.Language, 32), normalizedProvider(alias.Source)
		if alias.Name == "" || alias.Source == "" {
			continue
		}
		key := strings.ToLower(alias.Name + "\x00" + alias.Language + "\x00" + alias.Source)
		if _, duplicate := seenAliases[key]; duplicate {
			continue
		}
		seenAliases[key] = struct{}{}
		result.Aliases = append(result.Aliases, alias)
	}
	result.Sources = make([]MetadataSource, 0, len(input.Sources))
	seenSources := map[string]struct{}{}
	for _, source := range input.Sources {
		source.Provider, source.ProviderID, source.Role = normalizedProvider(source.Provider), boundedText(source.ProviderID, 100), boundedText(source.Role, 100)
		if source.Provider == "" || source.Role == "" {
			continue
		}
		if !validSourceURL(source.Provider, source.URL) {
			return nil, ErrInvalidMetadata
		}
		key := source.Provider + "\x00" + source.ProviderID + "\x00" + source.Role
		if _, duplicate := seenSources[key]; duplicate {
			continue
		}
		seenSources[key] = struct{}{}
		result.Sources = append(result.Sources, source)
	}
	result.Ratings = make([]MetadataRating, 0, len(input.Ratings))
	seenRatings := map[string]struct{}{}
	for _, rating := range input.Ratings {
		rating.Source = normalizedProvider(rating.Source)
		rating.Provenance = boundedText(rating.Provenance, 200)
		if rating.Source == "" || rating.Value < 0 || rating.Value > 10 || rating.Votes < 0 {
			continue
		}
		if _, duplicate := seenRatings[rating.Source]; duplicate {
			continue
		}
		seenRatings[rating.Source] = struct{}{}
		result.Ratings = append(result.Ratings, rating)
	}
	result.Events = make([]MetadataEvent, 0, len(input.Events))
	seenEvents := map[string]struct{}{}
	for _, event := range input.Events {
		event.Type, event.Country, event.Network = boundedText(event.Type, 100), boundedText(event.Country, 32), boundedText(event.Network, 200)
		if event.Type == "" || !validDate(event.Date) || event.Confidence < 0 || event.Confidence > 1 {
			continue
		}
		event.Sources = canonicalProviders(event.Sources, 10)
		key := event.Type + "\x00" + event.Date
		if event.SeasonNumber != nil {
			key += "\x00" + strconv.Itoa(int(*event.SeasonNumber))
		}
		if event.EpisodeNumber != nil {
			key += "\x00" + strconv.Itoa(int(*event.EpisodeNumber))
		}
		if _, duplicate := seenEvents[key]; duplicate {
			continue
		}
		seenEvents[key] = struct{}{}
		result.Events = append(result.Events, event)
	}
	result.ObservedAt = input.ObservedAt.UTC()
	if result.ObservedAt.IsZero() {
		result.ObservedAt = now.UTC()
	}
	return &result, nil
}
