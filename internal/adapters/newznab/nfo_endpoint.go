package newznab

import (
	"net/url"
	"strings"

	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/releases"
)

// exactNewznabAPIEndpoint reports whether configuredBaseURL is exactly the
// HTTPS /api endpoint of hostname (default or 443 port, no query/fragment).
// It prevents a provider-specific exception from matching an integration name
// or a release-supplied URL.
func exactNewznabAPIEndpoint(configuredBaseURL, hostname string) bool {
	base, err := url.ParseRequestURI(strings.TrimSpace(configuredBaseURL))
	if err != nil || base.User != nil {
		return false
	}
	return strings.EqualFold(base.Scheme, "https") && strings.EqualFold(base.Hostname(), hostname) &&
		(base.Port() == "" || base.Port() == "443") && strings.TrimSuffix(base.EscapedPath(), "/") == "/api" &&
		base.RawQuery == "" && base.Fragment == ""
}

// servesUnadvertisedNFO matches omgwtfnzbs's API endpoint. Its t=search items
// carry neither an "info" link nor nfo=1, yet t=getnfo&id=<guid>&raw=1 returns
// the release NFO as HTML (measured 2026-12-07). Match the configured endpoint
// exactly, never the integration name or a release-supplied URL.
func servesUnadvertisedNFO(configuredBaseURL string) bool {
	return exactNewznabAPIEndpoint(configuredBaseURL, "api.omgwtfnzbs.org")
}

// The measured treasure-maps /api contract advertises getnfo but answered
// "No such item" in every control (2026-11-05), and NZBgeek answers getnfo
// with its own feed instead of an NFO (unsupported). Skip these optional
// requests, including the nfo=1 fallback, before spending pacing or query
// budget. Match the configured endpoint, never the integration name or a
// release-supplied URL. Other origins, ports and future endpoint versions keep
// their normal checks.
func supportsAdvertisedNFO(configuredBaseURL string) bool {
	if exactNewznabAPIEndpoint(configuredBaseURL, "treasure-maps.com") || exactNewznabAPIEndpoint(configuredBaseURL, "api.nzbgeek.info") {
		return false
	}
	return true
}

func advertisesNFOFlag(o releases.Observation) bool {
	for _, f := range o.Fields {
		if strings.EqualFold(strings.TrimSpace(f.Name), "nfo") && (strings.TrimSpace(f.Value) == "1" || strings.EqualFold(strings.TrimSpace(f.Value), "yes")) {
			return true
		}
	}
	return false
}

func nfoResponseValidator(unavailable *bool) responseValidator {
	return func(body []byte) (indexers.Outcome, error) {
		if provider, ok := providerErrorDocument(body); ok {
			if provider.Code == "100" || provider.Code == "101" || provider.Code == "102" {
				return indexers.OutcomeAuthFailed, provider
			}
			*unavailable = true
			return indexers.OutcomeNoResults, nil
		}
		if _, ok := nfoText(body); !ok {
			// For example NZBgeek answers an unsupported getnfo with its feed.
			*unavailable = true
			return indexers.OutcomeNoResults, nil
		}
		return indexers.OutcomeSuccess, nil
	}
}

// nfoTitleHints are release-name words that suggest a release may carry the
// language even though the NFO's audio list is unknown.
var nfoTitleHints = map[string][]string{
	"nordic": {"da", "sv", "no", "fi"}, "nordisk": {"da", "sv", "no", "fi"}, "scandinavian": {"da", "sv", "no"},
	"skandinavisk": {"da", "sv", "no"}, "dksubs": {"da"}, "dksub": {"da"}, "dkaudio": {"da"}, "dktale": {"da"},
	"multi": nil, "multisub": nil, "multisubs": nil,
}

// MissingRequired reports whether the NFO states that a release has neither a
// subtitle nor an audio track in language. It is true only when the subtitle
// list is completely known and lacks the language, and either the audio list is
// completely known and lacks it too, or the release name gives no hint of it.
// Any doubt leaves the release to the normal download-and-inspect path.
func (e NFOLanguages) MissingRequired(language, title string) bool {
	for _, list := range [][]string{e.Subtitles, e.Audio, e.AudioMentions} {
		for _, value := range list {
			if value == language {
				return false
			}
		}
	}
	if !e.SubtitlesKnown {
		return false
	}
	if e.AudioKnown {
		return true
	}
	for _, word := range nfoLanguageWord.FindAllString(title, -1) {
		word = strings.ToLower(word)
		if nfoLanguageNames[word] == language {
			return false
		}
		if hinted, ok := nfoTitleHints[word]; ok {
			if hinted == nil {
				return false
			}
			for _, value := range hinted {
				if value == language {
					return false
				}
			}
		}
	}
	return true
}
