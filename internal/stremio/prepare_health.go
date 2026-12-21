package stremio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// A TV may still have a second card for a release hidden since the list
// was opened. Check after reusing any finished record and persisting intent,
// so a known failure can still use the normal single fallback reservation.
func (u *usenetService) prepareUnlessDead(ctx context.Context, id string) (string, error) {
	u.mu.Lock()
	key := u.choices[id].healthKey
	at, dead := u.dead[key]
	u.mu.Unlock()
	if key != "" && dead && time.Since(at) < deadReleaseTTL {
		if meter, _ := ctx.Value(measurementCostKey{}).(*measurementCost); meter != nil {
			meter.state.Store(costFree)
		}
		return "", &prepareFailure{message: "Dele af filen mangler på Usenet. Vælg en anden kilde.", safe: true, skipBlock: true}
	}
	return u.prepareUpstream(ctx, id)
}

var errBackgroundDeferred = errors.New("Klargøringen er udsat af hensyn til seernes reserve eller en udløbet cachepost")

// A server or transport failure says nothing about the release itself.
// Keep the original choice's failed attempt, without hiding the release
// in new search results or submitting a second NZB on an uncertain outcome.
func preparationHTTPError(response *http.Response) error {
	switch response.StatusCode {
	case http.StatusServiceUnavailable:
		code := mmErrorCode(response)
		if code == "streaming_background_deferred" {
			return errBackgroundDeferred
		}
		if code == "streaming_retrieval_unavailable" {
			return &prepareFailure{message: "Indexeren kunne ikke levere udgivelsen. Vælg en anden kilde.", safe: true}
		}
		return &prepareFailure{message: "Media Manager kan ikke klargøre lige nu. Åbn listen igen senere.", skipBlock: true}
	case http.StatusGone:
		return errors.New("Valget er udløbet. Åbn listen med kilder igen.")
	case http.StatusUnprocessableEntity:
		return fmt.Errorf("Udgivelsen kan ikke afspilles: %w", errDeadRelease)
	case http.StatusGatewayTimeout:
		return &prepareFailure{message: "Klargøringen blev ikke færdig i tide. Vælg en anden kilde.", skipBlock: true}
	case http.StatusBadGateway:
		code := mmErrorCode(response)
		if code == "streaming_release_failed" {
			// AltMount answered about this very release, so trying one
			// alternative cannot submit the same NZB twice.
			return &prepareFailure{message: "AltMount kunne ikke åbne udgivelsen. Vælg en anden kilde.", safe: true, countable: true}
		}
		if code == "streaming_episode_missing" {
			return &prepareFailure{message: "Udgivelsen indeholder ikke afsnittet. Vælg en anden kilde.", safe: true, skipBlock: true, episodeMissing: true}
		}
		if code == "streaming_release_ambiguous" {
			return errors.New("AltMount kunne ikke vælge én videofil. Vælg en anden kilde.")
		}
		if code == "streaming_preparation_failed" {
			return &prepareFailure{message: "Klargøringen mislykkedes. Åbn listen igen senere.", skipBlock: true, countable: true}
		}
	}
	return &prepareFailure{message: "Klargøringen mislykkedes. Åbn listen igen senere.", skipBlock: true}
}
