package httpapi

import "testing"

func TestInternalURLUsesTheConfiguredOriginOrTheComposeName(t *testing.T) {
	for value, want := range map[string]string{
		"":                                 "http://media-manager-api-1:8080",
		"http://media-manager:8080":        "http://media-manager:8080",
		"http://media-manager:8080/":       "http://media-manager:8080",
		"https://mm.internal":              "https://mm.internal",
		"ftp://media-manager":              "http://media-manager-api-1:8080",
		"http://media-manager:8080/api":    "http://media-manager-api-1:8080",
		"http://user:pw@media-manager:808": "http://media-manager-api-1:8080",
		"media-manager:8080":               "http://media-manager-api-1:8080",
	} {
		t.Setenv("MEDIA_MANAGER_INTERNAL_URL", value)
		if got := internalURL(); got != want {
			t.Errorf("%q -> %q, want %q", value, got, want)
		}
	}
	t.Setenv("MEDIA_MANAGER_INTERNAL_URL", "")
	if got := suggestedSeerrWebhookURL(); got != "http://media-manager-api-1:8080/api/v1/integrations/seerr/webhook" {
		t.Fatalf("suggested=%q", got)
	}
}
