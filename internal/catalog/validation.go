package catalog

import (
	"net/url"
	"sort"
	"strings"
	"time"
)

func boundedText(value string, limit int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}

func canonicalStrings(values []string, maximum, limit int) []string {
	seen := map[string]string{}
	for _, value := range values {
		value = boundedText(value, limit)
		if value != "" {
			seen[strings.ToLower(value)] = value
		}
	}
	result := make([]string, 0, min(maximum, len(seen)))
	for _, value := range seen {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return strings.ToLower(result[i]) < strings.ToLower(result[j]) })
	if len(result) > maximum {
		result = result[:maximum]
	}
	return result
}

func canonicalProviders(values []string, maximum int) []string {
	providers := make([]string, 0, len(values))
	for _, value := range values {
		if provider := normalizedProvider(value); provider != "" {
			providers = append(providers, provider)
		}
	}
	return canonicalStrings(providers, maximum, 32)
}

func normalizedProvider(value string) string {
	value = strings.ToLower(boundedText(value, 32))
	if !metadataProviderName.MatchString(value) {
		return ""
	}
	return value
}

func validDate(value string) bool {
	_, err := time.Parse("2006-01-02", value)
	return err == nil
}

func validArtworkURL(value string) bool {
	if strings.TrimSpace(value) == "" {
		return true
	}
	if len(value) > 2_048 {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" && parsed.Port() != "443" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "image.tmdb.org" || host == "artworks.thetvdb.com" || strings.HasSuffix(host, ".thetvdb.com")
}

func validSourceURL(provider, value string) bool {
	if strings.TrimSpace(value) == "" {
		return true
	}
	if len(value) > 2_048 {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" && parsed.Port() != "443" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	return metadataSourceHosts[provider][strings.ToLower(parsed.Hostname())]
}
