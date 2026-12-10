package newznab

import "github.com/media-manager/media-manager/internal/releases"

// SanitizeObservation removes credential-bearing URL query parameters before
// provider evidence can reach persistence, policy explanations, events, or API
// read models.
func SanitizeObservation(observation releases.Observation) releases.Observation {
	return releases.SanitizeObservation(observation)
}

// SanitizeObservationWithCredential additionally removes provider-specific
// query parameters whose decoded value contains the configured source credential.
func SanitizeObservationWithCredential(observation releases.Observation, credential string) releases.Observation {
	return releases.SanitizeObservationWithCredential(observation, credential)
}

// SanitizeRawFields returns a detached copy of sanitized raw provider fields.
func SanitizeRawFields(fields []releases.RawField) []releases.RawField {
	return releases.SanitizeRawFields(fields)
}

// SanitizeProviderValue strips credential-bearing query parameters from URLs.
func SanitizeProviderValue(value string) string {
	return releases.SanitizeProviderValue(value)
}
