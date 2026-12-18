package catalog

import (
	"strings"
	"time"
	"uuid"
)

func New(kind MediaKind, title string, year *uint16, identities []ExternalIdentity, now time.Time) (MediaItem, error) {
	if kind != KindMovie && kind != KindSeries {
		return MediaItem{}, ErrInvalidMediaKind
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return MediaItem{}, ErrTitleRequired
	}
	if year != nil && (*year < 1800 || *year > 9999) {
		return MediaItem{}, ErrInvalidYear
	}
	identities, err := canonicalIdentities(kind, identities)
	if err != nil {
		return MediaItem{}, err
	}
	return MediaItem{
		ID:         uuid.NewV7(),
		Kind:       kind,
		Title:      title,
		Year:       year,
		Identities: append([]ExternalIdentity(nil), identities...),
		Revision:   1,
		CreatedAt:  now.UTC(),
		UpdatedAt:  now.UTC(),
	}, nil
}

func ValidateIdentities(kind MediaKind, identities []ExternalIdentity) error {
	_, err := canonicalIdentities(kind, identities)
	return err
}

func canonicalIdentities(kind MediaKind, identities []ExternalIdentity) ([]ExternalIdentity, error) {
	seen := make(map[string]string, len(identities))
	unique := make(map[string]struct{}, len(identities))
	result := make([]ExternalIdentity, 0, len(identities))
	for _, identity := range identities {
		namespace := strings.ToLower(strings.TrimSpace(identity.Namespace))
		value := strings.TrimSpace(identity.Value)
		if namespace == "" || value == "" || identity.State != IdentityVerified && identity.State != IdentityUnverified && identity.State != IdentityNeedsAttention {
			return nil, ErrIdentityConflict
		}
		if identity.State == IdentityVerified && ((namespace == "tmdb" || namespace == "tvdb") && !numericProviderID.MatchString(value) || namespace == "imdb" && !imdbProviderID.MatchString(strings.ToLower(value))) {
			return nil, ErrInvalidIdentity
		}
		if namespace == "imdb" {
			value = strings.ToLower(value)
		}
		key := string(kind) + ":" + namespace
		if previous, exists := seen[key]; exists && previous != value {
			return nil, ErrIdentityConflict
		}
		seen[key] = value
		identity.Namespace = namespace
		identity.Value = value
		identity.Source = strings.TrimSpace(identity.Source)
		exact := key + "\x00" + value
		if _, duplicate := unique[exact]; duplicate {
			continue
		}
		unique[exact] = struct{}{}
		result = append(result, identity)
	}
	return result, nil
}
