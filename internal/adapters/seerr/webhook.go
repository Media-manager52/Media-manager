package seerr

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

func AuthenticateWebhook(authorization, secret string) error {
	const prefix = "Bearer "
	if !strings.HasPrefix(authorization, prefix) || len(secret) < 32 {
		return ErrUnauthorizedWebhook
	}
	actual, expected := sha256.Sum256([]byte(strings.TrimPrefix(authorization, prefix))), sha256.Sum256([]byte(secret))
	if subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
		return ErrUnauthorizedWebhook
	}
	return nil
}

func ParseWebhook(body []byte) (Webhook, error) {
	if len(body) == 0 || len(body) > 256<<10 {
		return Webhook{}, ErrInvalidWebhook
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.UseNumber()
	var event Webhook
	if err := decoder.Decode(&event); err != nil {
		return Webhook{}, ErrInvalidWebhook
	}
	requestID, err := strconv.ParseInt(event.RequestID.String(), 10, 64)
	if err != nil || requestID <= 0 || strings.TrimSpace(event.NotificationType) == "" || (event.MediaType != "movie" && event.MediaType != "tv") {
		return Webhook{}, ErrInvalidWebhook
	}
	return event, nil
}

// CheckAccess confirms the API key is accepted: Seerr answers
// GET /api/v1/auth/me with the key's user. It changes nothing.
func (client *Client) CheckAccess(ctx context.Context) error {
	endpoint := *client.base
	endpoint.Path = strings.TrimSuffix(client.base.Path, "/") + "/api/v1/auth/me"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return err
	}
	request.Header.Set("X-Api-Key", client.apiKey)
	request.Header.Set("Accept", "application/json")
	response, err := client.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, client.responseLimit))
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return errors.New("Seerr refused the API key")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Seerr returned HTTP %d", response.StatusCode)
	}
	return nil
}
