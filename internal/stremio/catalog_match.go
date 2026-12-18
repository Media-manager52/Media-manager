package stremio

import (
	"strings"
)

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
