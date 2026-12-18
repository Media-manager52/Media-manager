package newznab

import (
	"encoding/xml"
	"errors"
	"strings"

	"github.com/media-manager/media-manager/internal/indexers"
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
