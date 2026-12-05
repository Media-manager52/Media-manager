package intake

import (
	"context"

	"github.com/media-manager/media-manager/internal/adapters/seerr"
	metadataservice "github.com/media-manager/media-manager/internal/metadata"
)

// SeerrDecision, SeerrDecisionApprove, SeerrDecisionDecline, SeerrTestNotificationType
// and ErrSeerrRequestNotFound expose the intake service's Seerr boundary so
// transport handlers do not import the Seerr adapter directly.
type SeerrDecision = seerr.RequestDecision
type SeerrRequestResult = seerr.Request
type SeerrWebhookEvent = seerr.Webhook

const (
	SeerrDecisionApprove      = seerr.DecisionApprove
	SeerrDecisionDecline      = seerr.DecisionDecline
	SeerrTestNotificationType = seerr.TestNotificationType
)

var ErrSeerrRequestNotFound = seerr.ErrRequestNotFound

// SeerrProvider is the discovery and request-decision surface provided by a
// configured Seerr client.
type SeerrProvider interface {
	metadataservice.DiscoveryProvider
	DecideRequest(ctx context.Context, id int64, decision SeerrDecision) (SeerrRequestResult, error)
}

// SeerrProviderOrNil avoids storing a typed-nil *seerr.Client inside the
// SeerrProvider interface when Seerr is disabled.
func SeerrProviderOrNil(client *seerr.Client) SeerrProvider {
	if client == nil {
		return nil
	}
	return client
}

func AuthenticateSeerrWebhook(authorizationHeader, secret string) error {
	return seerr.AuthenticateWebhook(authorizationHeader, secret)
}

func ParseSeerrWebhook(body []byte) (SeerrWebhookEvent, error) {
	return seerr.ParseWebhook(body)
}
