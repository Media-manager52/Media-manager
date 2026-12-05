package indexers

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/releases"
)

// OldBoysOrigin and OldBoysMaxPage are the fixed origin and page ceiling for
// the native OldBoys adapter, shared between storage and adapter layers.
const (
	OldBoysOrigin  = "https://oldboys.pw"
	OldBoysMaxPage = 4
)

type SearchMode string

const (
	SearchModeGeneral SearchMode = "search"
	SearchModeMovie   SearchMode = "movie"
	SearchModeTV      SearchMode = "tvsearch"
)

type WireParameter string

const (
	WireQuery    WireParameter = "q"
	WireIMDbID   WireParameter = "imdbid"
	WireTMDbID   WireParameter = "tmdbid"
	WireTVDbID   WireParameter = "tvdbid"
	WireTVMazeID WireParameter = "tvmazeid"
	WireYear     WireParameter = "year"
	WireSeason   WireParameter = "season"
	WireEpisode  WireParameter = "ep"
	WireExtended WireParameter = "extended"
)

type CAPSElementState string

const (
	CAPSElementAbsent                 CAPSElementState = "absent"
	CAPSElementPresentAvailable       CAPSElementState = "present_available"
	CAPSElementPresentUnavailable     CAPSElementState = "present_unavailable"
	CAPSElementPresentUninterpretable CAPSElementState = "present_uninterpretable"
)

type CAPSModeObservation struct {
	Mode                     SearchMode       `json:"mode"`
	ElementState             CAPSElementState `json:"element_state"`
	Repeated                 bool             `json:"repeated,omitempty"`
	AdvertisedParameterNames []string         `json:"advertised_parameter_names,omitempty"`
	RecognizedParameters     []WireParameter  `json:"recognized_parameters,omitempty"`
}

type CapabilityState string

const (
	CapabilityAdvertised CapabilityState = "advertised"
	CapabilityUnknown    CapabilityState = "unknown"
)

type SearchCapability struct {
	Mode      string          `json:"mode"`
	Available bool            `json:"available"`
	Params    []string        `json:"params"`
	State     CapabilityState `json:"state"`
}

type Category struct {
	ID       int        `json:"id"`
	Name     string     `json:"name"`
	Children []Category `json:"children,omitempty"`
}

type CapsSnapshot struct {
	ServerTitle           string                `json:"server_title"`
	ServerVersion         string                `json:"server_version"`
	DefaultLimit          int                   `json:"default_limit"`
	MaximumLimit          int                   `json:"maximum_limit"`
	RegistrationAvailable bool                  `json:"registration_available"`
	RegistrationOpen      bool                  `json:"registration_open"`
	Searches              []SearchCapability    `json:"searches"`
	ModeObservations      []CAPSModeObservation `json:"mode_observations"`
	Categories            []Category            `json:"categories"`
	ObservedAt            time.Time             `json:"observed_at"`
	BodyHash              string                `json:"body_hash"`
}

type SearchDialect struct {
	Mode   string   `json:"mode"`
	Params []string `json:"params"`
}

func (dialect SearchDialect) Supports(name string) bool {
	wanted := strings.ToLower(strings.TrimSpace(name))
	for _, value := range dialect.Params {
		if strings.ToLower(strings.TrimSpace(value)) == wanted {
			return true
		}
	}
	return false
}

type SearchDialects struct {
	Movie  SearchDialect `json:"movie"`
	Series SearchDialect `json:"series"`
}

type ProviderContractRef struct {
	Key     string `json:"key"`
	Version uint16 `json:"version"`
}

const (
	ProviderContractNZBFinderV1    = "nzbfinder"
	ProviderContractPath32GetNZBV1 = "path32.getnzb"
	ProviderContractDrunkenSlugV1  = "drunkenslug"
)

var (
	profileKeyPattern         = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,99}$`)
	locatorRetrievalIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~-]{0,199}$`)
	nzbFinderPermalinkPattern = regexp.MustCompile(`(?i)^/details/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)
	path32PermalinkPattern    = regexp.MustCompile(`(?i)^/details/([0-9a-f]{32})$`)
	path32DownloadPattern     = regexp.MustCompile(`(?i)^/getnzb/([0-9a-f]{32})\.nzb&i=([0-9]{1,20})$`)
	drunkenSlugPermalink      = regexp.MustCompile(`(?i)^/details/([0-9a-f]{40})$`)
	drunkenSlugDownloadPath   = regexp.MustCompile(`(?i)^/getnzb/([0-9a-f]{40})\.nzb&i=([0-9]{1,20})$`)
	sameOriginPathContracts   = map[string]struct {
		permalink *regexp.Regexp
		download  *regexp.Regexp
	}{
		"abnzb.com":          {permalink: path32PermalinkPattern, download: path32DownloadPattern},
		"api.althub.co.za":   {permalink: path32PermalinkPattern, download: path32DownloadPattern},
		"api.nzb.life":       {permalink: path32PermalinkPattern, download: path32DownloadPattern},
		"drunkenslug.com":    {permalink: drunkenSlugPermalink, download: drunkenSlugDownloadPath},
		"msgnews.live":       {permalink: path32PermalinkPattern, download: path32DownloadPattern},
		"ninjacentral.co.za": {permalink: path32PermalinkPattern, download: path32DownloadPattern},
	}
)

func knownProviderContract(reference ProviderContractRef) bool {
	if reference.Version != 1 {
		return false
	}
	switch reference.Key {
	case ProviderContractNZBFinderV1, ProviderContractPath32GetNZBV1, ProviderContractDrunkenSlugV1:
		return true
	default:
		return false
	}
}

// ValidProviderContractKey lets owner configuration share this exact closed
// registry without duplicating provider knowledge.
func ValidProviderContractKey(key string) bool {
	reference := ProviderContractRef{Key: key, Version: 1}
	return reference.Version > 0 && profileKeyPattern.MatchString(reference.Key) && knownProviderContract(reference)
}

// ProviderContractAcceptsEndpoint verifies the owner-selected contract against
// the small audited origin registry.
func ProviderContractAcceptsEndpoint(reference ProviderContractRef, endpoint string) bool {
	if !knownProviderContract(reference) {
		return false
	}
	parsed, err := url.ParseRequestURI(strings.TrimSpace(endpoint))
	if err != nil || !parsed.IsAbs() || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	scheme, hostname, port, ok := parseOrigin(parsed)
	if !ok || scheme != "https" || port != "443" {
		return false
	}
	switch reference.Key {
	case ProviderContractNZBFinderV1:
		return hostname == "nzbfinder.ws"
	case ProviderContractDrunkenSlugV1:
		return hostname == "drunkenslug.com"
	case ProviderContractPath32GetNZBV1:
		switch hostname {
		case "abnzb.com", "api.althub.co.za", "api.nzb.life", "msgnews.live", "ninjacentral.co.za":
			return true
		default:
			return false
		}
	default:
		return false
	}
}

// DownloadLocatorReference keeps only verified credential-free provider
// locator shapes. The locator is not exposed by API read models and is
// independently revalidated before use.
func DownloadLocatorReference(downloadURL, nativeKey string) string {
	fallback := "native:" + nativeKey
	locator := strings.TrimSpace(releases.SanitizeProviderValue(downloadURL))
	if locator == "" || len(locator) > 8192 {
		return fallback
	}
	parsedLocator, err := url.ParseRequestURI(locator)
	if err != nil || !parsedLocator.IsAbs() || !strings.EqualFold(parsedLocator.Scheme, "https") || parsedLocator.User != nil || parsedLocator.Fragment != "" || parsedLocator.RawPath != "" || parsedLocator.Port() != "" && parsedLocator.Port() != "443" {
		return fallback
	}
	if strings.EqualFold(parsedLocator.Hostname(), "nzbfinder.ws") {
		retrievalID, ok := locatorNativeID(nativeKey, parsedLocator, nzbFinderPermalinkPattern)
		locatorID, locatorOK := nzbFinderLocatorID(parsedLocator)
		if !ok || !locatorOK || !strings.EqualFold(retrievalID, locatorID) {
			return fallback
		}
		return "advertised:" + locator
	}
	contract, known := sameOriginPathContracts[strings.ToLower(parsedLocator.Hostname())]
	if !known || parsedLocator.RawQuery != "" {
		return fallback
	}
	retrievalID, ok := locatorNativeID(nativeKey, parsedLocator, contract.permalink)
	locatorMatch := contract.download.FindStringSubmatch(parsedLocator.Path)
	if !ok || len(locatorMatch) != 3 || !strings.EqualFold(locatorMatch[1], retrievalID) {
		return fallback
	}
	return "advertised:" + locator
}

func locatorNativeID(nativeKey string, locator *url.URL, permalink *regexp.Regexp) (string, bool) {
	value := strings.TrimSpace(nativeKey)
	if locatorRetrievalIDPattern.MatchString(value) {
		return value, permalink.MatchString("/details/" + value)
	}
	parsed, err := url.ParseRequestURI(value)
	if err != nil || !parsed.IsAbs() || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" || parsed.RawPath != "" {
		return "", false
	}
	lScheme, lHost, lPort, lOK := parseOrigin(locator)
	nScheme, nHost, nPort, nOK := parseOrigin(parsed)
	match := permalink.FindStringSubmatch(parsed.Path)
	if !lOK || !nOK || lScheme != nScheme || lHost != nHost || lPort != nPort || len(match) != 2 {
		return "", false
	}
	return match[1], true
}

func nzbFinderLocatorID(locator *url.URL) (string, bool) {
	if locator.Path != "/api/v1/getnzb" || locator.RawQuery == "" {
		return "", false
	}
	query, err := url.ParseQuery(locator.RawQuery)
	if err != nil || len(query) != 1 || len(query["id"]) != 1 {
		return "", false
	}
	value := strings.TrimSpace(query.Get("id"))
	if len(value) <= len(".nzb") || !strings.EqualFold(value[len(value)-len(".nzb"):], ".nzb") {
		return "", false
	}
	value = value[:len(value)-len(".nzb")]
	return value, nzbFinderPermalinkPattern.MatchString("/details/" + value)
}

func parseOrigin(target *url.URL) (scheme, hostname, port string, ok bool) {
	if target == nil || target.User != nil || target.Fragment != "" || strings.TrimSpace(target.Host) == "" {
		return "", "", "", false
	}
	scheme = strings.ToLower(strings.TrimSpace(target.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", "", "", false
	}
	hostname = strings.TrimRight(strings.ToLower(strings.TrimSpace(target.Hostname())), ".")
	if hostname == "" {
		return "", "", "", false
	}
	for _, character := range hostname {
		if character <= 0x20 || character >= 0x7f {
			return "", "", "", false
		}
	}
	port = target.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	portNumber, err := strconv.ParseUint(port, 10, 16)
	if err != nil || portNumber == 0 {
		return "", "", "", false
	}
	return scheme, hostname, strconv.FormatUint(portNumber, 10), true
}
