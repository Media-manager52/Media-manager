package newznab

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/releases"
)

type CapabilityState = indexers.CapabilityState

const (
	CapabilityAdvertised = indexers.CapabilityAdvertised
	CapabilityUnknown    = indexers.CapabilityUnknown
)

type SearchCapability = indexers.SearchCapability
type Category = indexers.Category
type CapsSnapshot = indexers.CapsSnapshot

type capsSearchXML struct {
	Available       string `xml:"available,attr"`
	SupportedParams string `xml:"supportedParams,attr"`
	availableSet    bool
	paramsSet       bool
}

const maxCAPSSearchModeOccurrences = 16

type capsModeElements struct {
	occurrences int
	elements    []capsSearchXML
	legacy      capsSearchXML
}

func (elements *capsModeElements) add(value capsSearchXML) {
	if elements.occurrences <= maxCAPSSearchModeOccurrences {
		elements.occurrences++
	}
	if len(elements.elements) < maxCAPSSearchModeOccurrences {
		elements.elements = append(elements.elements, value)
	}
	if value.availableSet {
		elements.legacy.Available = value.Available
		elements.legacy.availableSet = true
	}
	if value.paramsSet {
		elements.legacy.SupportedParams = value.SupportedParams
		elements.legacy.paramsSet = true
	}
}

type capsSearchingXML struct {
	Search capsModeElements
	TV     capsModeElements
	Movie  capsModeElements
	Audio  capsModeElements
	Book   capsModeElements
}

func (value *capsSearchXML) UnmarshalXML(decoder *xml.Decoder, start xml.StartElement) error {
	*value = capsSearchXML{}
	for _, attribute := range start.Attr {
		switch attribute.Name.Local {
		case "available":
			value.Available = attribute.Value
			value.availableSet = true
		case "supportedParams":
			value.SupportedParams = attribute.Value
			value.paramsSet = true
		}
	}
	return decoder.Skip()
}

func (searching *capsSearchingXML) UnmarshalXML(decoder *xml.Decoder, start xml.StartElement) error {
	for {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		switch typed := token.(type) {
		case xml.StartElement:
			var destination *capsModeElements
			switch typed.Name.Local {
			case "search":
				destination = &searching.Search
			case "tv-search":
				destination = &searching.TV
			case "movie-search":
				destination = &searching.Movie
			case "audio-search":
				destination = &searching.Audio
			case "book-search":
				destination = &searching.Book
			}
			if destination == nil {
				if err := decoder.Skip(); err != nil {
					return err
				}
				continue
			}
			var element capsSearchXML
			if err := decoder.DecodeElement(&element, &typed); err != nil {
				return err
			}
			destination.add(element)
		case xml.EndElement:
			if typed.Name == start.Name {
				return nil
			}
		}
	}
}

type capCategoryXML struct {
	ID       string           `xml:"id,attr"`
	Name     string           `xml:"name,attr"`
	Children []capCategoryXML `xml:"subcat"`
}

type ProviderError struct {
	Code        string
	Description string
	Unsupported bool
}

func (err ProviderError) Error() string {
	return "Newznab provider error (" + err.SafeCode() + ")"
}

func (err ProviderError) SafeCode() string {
	code := strings.TrimSpace(err.Code)
	if !validProviderCode(code) {
		return "newznab_provider_error"
	}
	return "newznab_provider_" + code
}

func validProviderCode(code string) bool {
	if len(code) < 1 || len(code) > 4 {
		return false
	}
	for _, character := range code {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func finalizeProviderError(provider ProviderError) ProviderError {
	code := strings.TrimSpace(provider.Code)
	description := provider.Description
	provider.Unsupported = code == "203" || strings.Contains(strings.ToLower(description), "no such function") || strings.Contains(strings.ToLower(description), "not supported")
	if validProviderCode(code) {
		provider.Code = code
	} else {
		provider.Code = ""
	}
	provider.Description = ""
	return provider
}

var ErrMalformedXML = errors.New("malformed Newznab XML")

func ParseSearch(body []byte, indexerID, operation string, observedAt time.Time) ([]releases.Observation, error) {
	observations, _, _, _, err := parseSearchPage(body, indexerID, operation, observedAt)
	return observations, err
}

// ParseSearchPage parses one search answer and also returns the provider's
// stated result count for the whole search (the total attribute of
// newznab:response). The total is 0 when the provider states none or states
// something that is not a non-negative number.
func ParseSearchPage(body []byte, indexerID, operation string, observedAt time.Time) ([]releases.Observation, int, error) {
	observations, total, _, _, err := parseSearchPage(body, indexerID, operation, observedAt)
	return observations, total, err
}

// ParseSearchPageResponse also returns the response offset stated by the
// provider and whether it was present. Callers use it to advance paging from
// the page the provider actually returned instead of assuming a full limit.
func ParseSearchPageResponse(body []byte, indexerID, operation string, observedAt time.Time) ([]releases.Observation, int, int, bool, error) {
	return parseSearchPage(body, indexerID, operation, observedAt)
}

func parseSearchPage(body []byte, indexerID, operation string, observedAt time.Time) ([]releases.Observation, int, int, bool, error) {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	decoder.Strict = true
	var observations []releases.Observation
	total := 0
	offset := 0
	offsetStated := false
	var current *itemBuilder
	tokens := 0
	hash := sha256.Sum256(body)
	bodyHash := hex.EncodeToString(hash[:])
	sawEnvelope := false
	rootObserved := false
	for {
		token, err := decoder.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, 0, 0, false, fmt.Errorf("%w: %v", ErrMalformedXML, err)
		}
		tokens++
		if tokens > 250000 {
			return nil, 0, 0, false, ErrResponseTooLarge
		}
		switch typed := token.(type) {
		case xml.StartElement:
			if !rootObserved {
				rootObserved = true
				root := strings.ToLower(typed.Name.Local)
				if root != "rss" && root != "error" {
					return nil, 0, 0, false, ErrMalformedXML
				}
			}
			if strings.EqualFold(typed.Name.Local, "rss") {
				sawEnvelope = true
			}
			switch strings.ToLower(typed.Name.Local) {
			case "error":
				provider := ProviderError{}
				for _, attribute := range typed.Attr {
					if attribute.Name.Local == "code" {
						provider.Code = attribute.Value
					}
					if attribute.Name.Local == "description" {
						provider.Description = attribute.Value
					}
				}
				return nil, 0, 0, false, finalizeProviderError(provider)
			case "response":
				if current == nil {
					for _, attribute := range typed.Attr {
						switch attribute.Name.Local {
						case "total":
							if stated, convErr := strconv.Atoi(strings.TrimSpace(attribute.Value)); convErr == nil && stated > 0 {
								total = stated
							}
						case "offset":
							if stated, convErr := strconv.Atoi(strings.TrimSpace(attribute.Value)); convErr == nil && stated >= 0 {
								offset, offsetStated = stated, true
							}
						}
					}
				}
			case "item":
				current = &itemBuilder{}
			case "attr":
				if current != nil {
					field := releases.RawField{Namespace: typed.Name.Space, Ordinal: len(current.fields)}
					for _, attribute := range typed.Attr {
						if attribute.Name.Local == "name" {
							field.Name = attribute.Value
						}
						if attribute.Name.Local == "value" {
							field.Value = attribute.Value
						}
					}
					current.fields = append(current.fields, field)
				}
			default:
				if current != nil {
					current.element = strings.ToLower(typed.Name.Local)
				}
			}
		case xml.CharData:
			if !rootObserved && strings.TrimSpace(string(typed)) != "" {
				return nil, 0, 0, false, ErrMalformedXML
			}
			if current != nil && current.element != "" {
				current.text(current.element, string(typed))
			}
		case xml.EndElement:
			if current != nil && strings.EqualFold(typed.Name.Local, "item") {
				observations = append(observations, current.finish(indexerID, operation, observedAt, bodyHash))
				current = nil
			} else if current != nil {
				current.element = ""
			}
		}
	}
	if !sawEnvelope {
		return nil, 0, 0, false, ErrMalformedXML
	}
	return observations, total, offset, offsetStated, nil
}

type itemBuilder struct {
	element   string
	title     string
	guid      string
	link      string
	category  []string
	published string
	fields    []releases.RawField
}

func (builder *itemBuilder) text(element, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	switch element {
	case "title":
		builder.title += value
	case "guid":
		builder.guid += value
	case "link":
		builder.link += value
	case "category":
		builder.category = append(builder.category, value)
	case "pubdate":
		builder.published += value
	}
}

func (builder *itemBuilder) finish(indexerID, operation string, observedAt time.Time, bodyHash string) releases.Observation {
	sanitizedFields := SanitizeRawFields(builder.fields)
	nativeGUID, conflictingAttributeGUID := nativeAttributeGUID(sanitizedFields)
	if nativeGUID == "" {
		nativeGUID = SanitizeProviderValue(strings.TrimSpace(builder.guid))
	}
	observation := releases.Observation{ID: uuid.NewV7(), Operation: operation, NativeGUID: nativeGUID, Title: SanitizeProviderValue(strings.TrimSpace(builder.title)), DownloadURL: SanitizeProviderValue(strings.TrimSpace(builder.link)), Fields: sanitizedFields, BodyHash: bodyHash, ObservedAt: observedAt.UTC(), ParseVersion: "newznab-v1"}
	if parsed, err := uuid.Parse(indexerID); err == nil {
		observation.IndexerID = parsed
	}
	if conflictingAttributeGUID {
		observation.Problems = append(observation.Problems, "conflicting Newznab guid attributes; RSS guid retained")
	}
	for _, category := range builder.category {
		observation.Fields = append(observation.Fields, releases.RawField{Name: "category", Value: category, Ordinal: len(observation.Fields)})
	}
	if observation.NativeGUID == "" {
		weak := sha256.Sum256([]byte(observation.Title + "\x00" + observation.DownloadURL + "\x00" + builder.published))
		observation.NativeGUID = "weak:" + hex.EncodeToString(weak[:])
		observation.Problems = append(observation.Problems, "native GUID missing; weak same-indexer fingerprint used")
	}
	if observation.Title == "" {
		observation.Problems = append(observation.Problems, "title missing")
	}
	observation.Facts = normalizeFacts(observation.Fields, observedAt)
	return observation
}

func nativeAttributeGUID(fields []releases.RawField) (string, bool) {
	value := ""
	for _, field := range fields {
		if !strings.EqualFold(strings.TrimSpace(field.Name), "guid") {
			continue
		}
		candidate := strings.TrimSpace(field.Value)
		if candidate == "" || !retrievalIDPattern.MatchString(candidate) {
			continue
		}
		if value != "" && value != candidate {
			return "", true
		}
		value = candidate
	}
	return value, false
}

func normalizeFacts(fields []releases.RawField, observedAt time.Time) []releases.Fact {
	aliases := map[string]string{"tvdbid": "tvdb_id", "tmdbid": "tmdb_id", "tmdb": "tmdb_id", "imdb": "imdb_id", "imdbid": "imdb_id", "tvmazeid": "tvmaze_id", "rageid": "rage_id", "season": "season_number", "episode": "episode", "language": "language", "resolution": "resolution", "size": "size", "group": "group", "subtitle": "subtitle_languages", "subtitles": "subtitle_languages", "subs": "subtitle_languages", "subtitlelanguage": "subtitle_languages", "subtitlelanguages": "subtitle_languages", "subtitle_language": "subtitle_languages", "usenetdate": "usenet_date", "tvairdate": "tv_air_date", "tvtitle": "tv_title", "files": "files", "grabs": "grabs", "comments": "comments"}
	for alias, name := range mediaAliases {
		aliases[alias] = name
	}
	values := make(map[string][]string)
	indices := make(map[string][]int)
	for index, field := range fields {
		attribute := strings.ToLower(strings.TrimSpace(field.Name))
		name, exists := aliases[attribute]
		if !exists || strings.TrimSpace(field.Value) == "" {
			continue
		}
		// Free Newznab fields that carry their own evidence. Normalize only
		// values we can use safely; invalid values stay unrecorded while the
		// raw field remains preserved.
		switch attribute {
		case "usenetdate":
			parsed, parseErr := parseUsenetDate(field.Value)
			if parseErr != nil {
				continue
			}
			values["usenet_date"] = append(values["usenet_date"], parsed.UTC().Format(time.RFC3339))
			indices["usenet_date"] = append(indices["usenet_date"], index)
			continue
		case "tvairdate":
			parsed, parseErr := parseUsenetDate(field.Value)
			if parseErr != nil {
				continue
			}
			values["tv_air_date"] = append(values["tv_air_date"], parsed.UTC().Format("2006-01-02"))
			indices["tv_air_date"] = append(indices["tv_air_date"], index)
			continue
		case "tvtitle":
			value := strings.TrimSpace(field.Value)
			if value == "" || len(value) > 500 {
				continue
			}
			values["tv_title"] = append(values["tv_title"], value)
			indices["tv_title"] = append(indices["tv_title"], index)
			continue
		case "files", "grabs", "comments":
			number, convErr := strconv.Atoi(strings.TrimSpace(field.Value))
			if convErr != nil || number < 0 {
				continue
			}
			values[name] = append(values[name], strconv.Itoa(number))
			indices[name] = append(indices[name], index)
			continue
		}
		addLanguages := func(target string) {
			for _, canonical := range providerLanguages(field.Value) {
				values[target] = append(values[target], canonical)
				indices[target] = append(indices[target], index)
			}
		}
		if name == "subtitle_languages" || name == "audio_languages" {
			addLanguages(name)
			continue
		}
		// Newznab's language attribute is the audio language list; indexers
		// fill it from the release's MediaInfo (subtitles go in subs). Keep
		// the raw fact and also expose it as audio evidence.
		if attribute == "language" {
			addLanguages("audio_languages")
		}
		// Some indexers put the audio language list in the audio attribute,
		// others the codec with a channel count ("E-AC-3 6").
		if attribute == "audio" {
			if languagesOnly(field.Value) {
				addLanguages("audio_languages")
				continue
			}
			if codec, channels, ok := splitAudioCodecChannels(field.Value); ok {
				values["audio_codec"] = append(values["audio_codec"], canonicalMediaValue("audio_codec", codec))
				indices["audio_codec"] = append(indices["audio_codec"], index)
				values["audio_channels"] = append(values["audio_channels"], channels)
				indices["audio_channels"] = append(indices["audio_channels"], index)
				continue
			}
		}
		value := field.Value
		if _, media := mediaAliases[strings.ToLower(strings.TrimSpace(field.Name))]; media {
			value = canonicalMediaValue(name, value)
		}
		if name == "season_number" {
			if canonical, reliable := canonicalSeasonNumber(value); reliable {
				value = canonical
			}
		} else if name == "resolution" {
			if canonical, reliable := releases.CanonicalResolution(value); reliable {
				value = canonical
			}
		}
		values[name] = append(values[name], value)
		indices[name] = append(indices[name], index)
	}
	if languages := values["audio_languages"]; len(languages) > 0 {
		seen := map[string]bool{}
		keptValues, keptIndices := []string{}, []int{}
		for i, language := range languages {
			if seen[language] {
				continue
			}
			seen[language] = true
			keptValues = append(keptValues, language)
			keptIndices = append(keptIndices, indices["audio_languages"][i])
		}
		values["audio_languages"], indices["audio_languages"] = keptValues, keptIndices
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sortStrings(names)
	facts := make([]releases.Fact, 0, len(names))
	for _, name := range names {
		state := releases.FactObserved
		if distinct(values[name]) > 1 && (strings.HasSuffix(name, "_id") || name == "tv_air_date" || name == "usenet_date") {
			state = releases.FactConflicting
		}
		facts = append(facts, releases.Fact{Name: name, Values: values[name], State: state, EvidenceAt: indices[name], ObservedAt: observedAt.UTC()})
	}
	return facts
}

func parseUsenetDate(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if parsed, err := mail.ParseDate(value); err == nil {
		return parsed.UTC(), nil
	}
	if parsed, err := time.Parse("2006-01-02", value); err == nil {
		return parsed.UTC(), nil
	}
	return time.Time{}, errors.New("unsupported date format")
}

func canonicalSeasonNumber(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) > 1 && (value[0] == 's' || value[0] == 'S') {
		value = value[1:]
	}
	if value == "" || len(value) > 3 {
		return "", false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return "", false
		}
	}
	season, err := strconv.ParseUint(value, 10, 16)
	if err != nil || season > 999 {
		return "", false
	}
	return strconv.FormatUint(season, 10), true
}

func ParseCaps(body []byte, observedAt time.Time) (CapsSnapshot, error) {
	var document struct {
		XMLName xml.Name `xml:"caps"`
		Server  struct {
			Title   string `xml:"title,attr"`
			Version string `xml:"version,attr"`
		} `xml:"server"`
		Limits struct {
			Default int `xml:"default,attr"`
			Max     int `xml:"max,attr"`
		} `xml:"limits"`
		Registration struct {
			Available string `xml:"available,attr"`
			Open      string `xml:"open,attr"`
		} `xml:"registration"`
		Searching  capsSearchingXML `xml:"searching"`
		Categories []capCategoryXML `xml:"categories>category"`
	}
	decoder := xml.NewDecoder(bytes.NewReader(body))
	decoder.Strict = true
	if err := decoder.Decode(&document); err != nil {
		return CapsSnapshot{}, fmt.Errorf("%w: %v", ErrMalformedXML, err)
	}
	hash := sha256.Sum256(body)
	result := CapsSnapshot{ServerTitle: document.Server.Title, ServerVersion: document.Server.Version, DefaultLimit: document.Limits.Default, MaximumLimit: document.Limits.Max, RegistrationAvailable: yes(document.Registration.Available), RegistrationOpen: yes(document.Registration.Open), ObservedAt: observedAt.UTC(), BodyHash: hex.EncodeToString(hash[:])}
	for _, entry := range []struct {
		name  string
		value capsModeElements
	}{{"search", document.Searching.Search}, {"tv-search", document.Searching.TV}, {"movie-search", document.Searching.Movie}, {"audio-search", document.Searching.Audio}, {"book-search", document.Searching.Book}} {
		legacy := entry.value.legacy
		params := splitParams(legacy.SupportedParams)
		result.Searches = append(result.Searches, SearchCapability{Mode: entry.name, Available: yes(legacy.Available), Params: params, State: CapabilityAdvertised})
	}
	result.ModeObservations = []CAPSModeObservation{
		capsModeObservation(SearchModeGeneral, document.Searching.Search),
		capsModeObservation(SearchModeMovie, document.Searching.Movie),
		capsModeObservation(SearchModeTV, document.Searching.TV),
	}
	for _, category := range document.Categories {
		result.Categories = append(result.Categories, convertCategory(category))
	}
	return result, nil
}

func capsModeObservation(mode SearchMode, elements capsModeElements) CAPSModeObservation {
	observation := CAPSModeObservation{Mode: mode, ElementState: CAPSElementAbsent}
	if elements.occurrences == 0 {
		return observation
	}
	if elements.occurrences == 1 {
		observation.ElementState = capsElementState(elements.elements[0].Available)
	} else {
		observation.ElementState = CAPSElementPresentUninterpretable
		observation.Repeated = true
	}
	parameterValues := make([]string, 0, len(elements.elements))
	for _, element := range elements.elements {
		if element.paramsSet {
			parameterValues = append(parameterValues, element.SupportedParams)
		}
	}
	advertised := boundedCAPSParameterNames(strings.Join(parameterValues, ","))
	observation.AdvertisedParameterNames = advertised
	observation.RecognizedParameters = recognizedCAPSParameters(advertised)
	return observation
}

func capsElementState(value string) CAPSElementState {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "yes", "true", "1":
		return CAPSElementPresentAvailable
	case "no", "false", "0":
		return CAPSElementPresentUnavailable
	default:
		return CAPSElementPresentUninterpretable
	}
}

func boundedCAPSParameterNames(value string) []string {
	parts := strings.SplitN(value, ",", maxCAPSParameterNames+1)
	result := make([]string, 0, min(len(parts), maxCAPSParameterNames))
	for index, part := range parts {
		if index == maxCAPSParameterNames {
			break
		}
		name := strings.TrimSpace(SanitizeProviderValue(part))
		if name == "" {
			continue
		}
		if !advertisedParameterNamePattern.MatchString(name) {
			continue
		}
		result = append(result, name)
	}
	return result
}

func recognizedCAPSParameters(advertised []string) []WireParameter {
	known := map[string]WireParameter{
		"q":        WireQuery,
		"imdbid":   WireIMDbID,
		"tmdbid":   WireTMDbID,
		"tvdbid":   WireTVDbID,
		"tvmazeid": WireTVMazeID,
		"year":     WireYear,
		"season":   WireSeason,
		"ep":       WireEpisode,
		"extended": WireExtended,
	}
	seen := make(map[WireParameter]struct{}, len(known))
	result := make([]WireParameter, 0, len(known))
	for _, name := range advertised {
		parameter, recognized := known[strings.ToLower(name)]
		if !recognized {
			continue
		}
		if _, duplicate := seen[parameter]; duplicate {
			continue
		}
		seen[parameter] = struct{}{}
		result = append(result, parameter)
	}
	return result
}

func convertCategory(input capCategoryXML) Category {
	id, _ := strconv.Atoi(input.ID)
	result := Category{ID: id, Name: input.Name}
	for _, child := range input.Children {
		result.Children = append(result.Children, convertCategory(child))
	}
	return result
}

func splitParams(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func yes(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return value == "yes" || value == "true" || value == "1"
}

func distinct(values []string) int {
	set := map[string]struct{}{}
	for _, value := range values {
		set[strings.ToLower(strings.TrimSpace(value))] = struct{}{}
	}
	return len(set)
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
