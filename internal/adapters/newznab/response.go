package newznab

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/media-manager/media-manager/internal/indexers"
)

func validationFailureOutcome(err error) indexers.Outcome {
	var provider ProviderError
	if errors.As(err, &provider) && (provider.Code == "100" || provider.Code == "101" || provider.Code == "102") {
		return indexers.OutcomeAuthFailed
	}
	return indexers.OutcomeSystemFailure
}

func providerErrorDocument(body []byte) (ProviderError, bool) {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	decoder.Strict = true
	for {
		token, err := decoder.Token()
		if err != nil {
			return ProviderError{}, false
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if !strings.EqualFold(start.Name.Local, "error") {
			return ProviderError{}, false
		}
		provider := ProviderError{}
		for _, attribute := range start.Attr {
			switch strings.ToLower(attribute.Name.Local) {
			case "code":
				provider.Code = attribute.Value
			case "description":
				provider.Description = attribute.Value
			}
		}
		return finalizeProviderError(provider), true
	}
}

func encode(params []Param, apiKey string) string {
	all := make([]Param, 0, len(params)+2)
	all = append(all, Param{Name: "apikey", Value: apiKey}, Param{Name: "o", Value: "xml"})
	all = append(all, params...)
	parts := make([]string, 0, len(all))
	for _, param := range all {
		if strings.TrimSpace(param.Name) == "" {
			continue
		}
		parts = append(parts, url.QueryEscape(param.Name)+"="+url.QueryEscape(param.Value))
	}
	return strings.Join(parts, "&")
}

func classify(status int) indexers.Outcome {
	switch {
	case status == http.StatusTooManyRequests:
		return indexers.OutcomeRateLimited
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return indexers.OutcomeAuthFailed
	case status < 200 || status >= 300:
		return indexers.OutcomeSystemFailure
	default:
		return indexers.OutcomeSuccess
	}
}

func readBounded(reader io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, ErrResponseTooLarge
	}
	return body, nil
}
