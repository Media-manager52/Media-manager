package acquisition

import (
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

// A viewer waits for the stream list. After browseSoftDeadline the list is
// answered with the providers that have replied, unless no release with
// Danish subtitles or audio has arrived yet or OldBoys (Danish dubs) is still
// on its first page; then up to browseDanishDeadline. Slower providers finish
// in the background: their answer is kept and the cached list dropped, so the
// next open (the addon keeps a deferred list for 30 seconds) includes them.
var (
	browseSoftDeadline   = 2500 * time.Millisecond
	browseDanishDeadline = 4500 * time.Millisecond
)

type browseCandidate struct {
	choice  browseChoice
	release BrowseRelease
}

type providerAnswer struct {
	provider   BrowseProvider
	candidates []browseCandidate
	until      time.Time
}

// waitForBrowseProviders returns when every provider answered, at the soft
// deadline when keepWaiting reports false, and at the Danish deadline at the
// latest.
func waitForBrowseProviders(allDone <-chan struct{}, started time.Time, keepWaiting func() bool) {
	soft := time.NewTimer(time.Until(started.Add(browseSoftDeadline)))
	defer soft.Stop()
	select {
	case <-allDone:
		return
	case <-soft.C:
	}
	hard := time.NewTimer(time.Until(started.Add(browseDanishDeadline)))
	defer hard.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for keepWaiting() {
		select {
		case <-allDone:
			return
		case <-hard.C:
			return
		case <-tick.C:
		}
	}
}

// hasDanishCandidate reports a release with Danish subtitles or audio named
// by a provider (observed or inferred from the release name).
func hasDanishCandidate(candidates []browseCandidate) bool {
	for _, candidate := range candidates {
		for _, fact := range candidate.release.Facts {
			if (fact.Name != "subtitle_languages" && fact.Name != "audio_languages") || (fact.State != releases.FactObserved && fact.State != releases.FactInferred) {
				continue
			}
			for _, value := range fact.Values {
				if value == "da" {
					return true
				}
			}
		}
	}
	return false
}

// providerAnswerKey includes the provider's configuration fingerprint, so a
// changed indexer setting or key never reuses an old answer.
func providerAnswerKey(integration postgres.Integration, in BrowseInput) string {
	key, _ := json.Marshal(in)
	fingerprint := postgres.IntegrationFingerprint(integration)
	return integration.ID.String() + "|" + hex.EncodeToString(fingerprint[:]) + "|" + string(key)
}

func (s *BrowseService) storeProviderAnswer(integration postgres.Integration, in BrowseInput, provider BrowseProvider, candidates []browseCandidate) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.answers == nil {
		s.answers = map[string]providerAnswer{}
	}
	for key, answer := range s.answers {
		if now.After(answer.until) {
			delete(s.answers, key)
		}
	}
	if len(s.answers) >= maxBrowseCache*16 {
		return
	}
	s.answers[providerAnswerKey(integration, in)] = providerAnswer{provider: provider, candidates: append([]browseCandidate(nil), candidates...), until: now.Add(providerAnswerTTL)}
}

// providerAnswer returns a provider's recent answer for in, with its choices
// moved to the new list's expiry.
func (s *BrowseService) providerAnswer(integration postgres.Integration, in BrowseInput, expires time.Time) (providerAnswer, bool) {
	s.mu.Lock()
	answer, ok := s.answers[providerAnswerKey(integration, in)]
	s.mu.Unlock()
	if !ok || time.Now().After(answer.until) {
		return providerAnswer{}, false
	}
	moved := make([]browseCandidate, len(answer.candidates))
	for n, candidate := range answer.candidates {
		candidate.choice.expires = expires
		moved[n] = candidate
	}
	answer.candidates = moved
	return answer, true
}
