package newznab

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/releases"
)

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
