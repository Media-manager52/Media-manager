package newznab

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"
)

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
