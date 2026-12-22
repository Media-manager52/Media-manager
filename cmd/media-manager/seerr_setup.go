package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"uuid"

	seerradapter "github.com/media-manager/media-manager/internal/adapters/seerr"
	"github.com/media-manager/media-manager/internal/integrationsecrets"
	"github.com/media-manager/media-manager/internal/postgres"
)

// websiteSeerr is the Seerr intake configuration taken from the Seerr
// connection saved on the website.
type websiteSeerr struct {
	enabled       bool
	baseURL       string
	apiKey        string
	instanceID    string
	webhookSecret string
	allowHTTP     bool
}

type integrationLister interface {
	ListIntegrations(ctx context.Context) ([]postgres.Integration, error)
}

// seerrWebhookLabel names the derived webhook secret of a Seerr connection.
func seerrWebhookLabel(instanceID string) string {
	return "seerr-webhook:" + instanceID
}

// seerrFromWebsite uses the enabled default Seerr connection when no SEERR_*
// environment values are set. Its API key is resolved like every other
// connection secret, and its webhook secret is derived from the server key, so
// nothing extra is stored. A reason is returned when a saved connection
// cannot be used; Seerr intake then stays off and startup continues.
func seerrFromWebsite(ctx context.Context, store integrationLister, resolveSecret func(string) (string, error), secrets *integrationsecrets.Service) (websiteSeerr, string) {
	integrations, err := store.ListIntegrations(ctx)
	if err != nil {
		return websiteSeerr{}, "the Seerr connection could not be loaded"
	}
	for _, integration := range integrations {
		if integration.Kind != "seerr" || !integration.Enabled || !integration.Default {
			continue
		}
		var config struct {
			BaseURL   string `json:"base_url"`
			AllowHTTP bool   `json:"allow_http"`
		}
		if json.Unmarshal(integration.Config, &config) != nil || strings.TrimSpace(config.BaseURL) == "" {
			return websiteSeerr{}, "the Seerr connection has no address"
		}
		if !postgres.ValidServiceURL(config.BaseURL, config.AllowHTTP) {
			return websiteSeerr{}, "the address of the Seerr connection must start with https:// or http://; correct it under Forbindelser"
		}
		if strings.TrimSpace(integration.SecretRef) == "" {
			return websiteSeerr{}, "the Seerr connection has no API key"
		}
		if secrets == nil {
			return websiteSeerr{}, "set SECRET_ENCRYPTION_KEY so the Seerr webhook secret can be derived"
		}
		key, err := resolveSecret(integration.SecretRef)
		if err != nil || strings.TrimSpace(key) == "" {
			return websiteSeerr{}, "the Seerr API key could not be read"
		}
		instanceID := integration.ID.String()
		return websiteSeerr{enabled: true, baseURL: strings.TrimSpace(config.BaseURL), apiKey: strings.TrimSpace(key), instanceID: instanceID, webhookSecret: secrets.Derive(seerrWebhookLabel(instanceID)), allowHTTP: config.AllowHTTP}, ""
	}
	return websiteSeerr{}, ""
}

// seerrSettings is how Seerr requests come in, if at all.
type seerrSettings struct {
	Enabled       bool
	InstanceID    string
	WebhookSecret string
	Client        *seerradapter.Client
}

// loadSeerr takes Seerr from the SEERR_* settings (all four together) or,
// without them, from the Seerr connection saved on the website, and checks
// that it names an enabled Seerr connection.
func loadSeerr(store *postgres.Store, resolveSecret func(string) (string, error), integrationSecrets *integrationsecrets.Service) (seerrSettings, error) {
	baseURL, apiKey := strings.TrimSpace(os.Getenv("SEERR_BASE_URL")), optionalSecret("SEERR_API_KEY")
	instance, webhookSecret := strings.TrimSpace(os.Getenv("SEERR_INSTANCE_ID")), optionalSecret("SEERR_WEBHOOK_SECRET")
	values := []string{baseURL, apiKey, instance, webhookSecret}
	configured := 0
	for _, value := range values {
		if value != "" {
			configured++
		}
	}
	if configured != 0 && configured != len(values) {
		return seerrSettings{}, errors.New("Seerr requires SEERR_BASE_URL, SEERR_API_KEY, SEERR_INSTANCE_ID, and SEERR_WEBHOOK_SECRET together")
	}
	enabled := configured == len(values)
	allowHTTP := strings.EqualFold(os.Getenv("SEERR_ALLOW_HTTP"), "true")
	if configured == 0 {
		website, reason := seerrFromWebsite(context.Background(), store, resolveSecret, integrationSecrets)
		if website.enabled {
			baseURL, apiKey, instance, webhookSecret, allowHTTP = website.baseURL, website.apiKey, website.instanceID, website.webhookSecret, website.allowHTTP
			enabled = true
		} else if reason != "" {
			slog.Warn("Seerr intake is off", "reason", reason)
		}
	}
	if !enabled {
		return seerrSettings{}, nil
	}
	if len(webhookSecret) < 32 {
		return seerrSettings{}, errors.New("SEERR_WEBHOOK_SECRET must contain at least 32 bytes")
	}
	instanceID, err := uuid.Parse(instance)
	if err != nil {
		return seerrSettings{}, errors.New("SEERR_INSTANCE_ID must be a valid UUID")
	}
	integration, err := store.Integration(context.Background(), instanceID)
	if err != nil || integration.Kind != "seerr" {
		return seerrSettings{}, errors.New("SEERR_INSTANCE_ID must reference a Seerr integration")
	}
	if !integration.Enabled {
		// Switched off on the website, which must not keep everything from starting.
		slog.Warn("Seerr intake is off", "reason", "the Seerr connection in SEERR_INSTANCE_ID is switched off")
		return seerrSettings{}, nil
	}
	client, err := seerradapter.New(seerradapter.Config{BaseURL: baseURL, APIKey: apiKey, AllowHTTP: allowHTTP}, nil)
	if err != nil {
		return seerrSettings{}, err
	}
	return seerrSettings{Enabled: true, InstanceID: instance, WebhookSecret: webhookSecret, Client: client}, nil
}
