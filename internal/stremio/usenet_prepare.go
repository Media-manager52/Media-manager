package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"
)

func (u *usenetService) prepare(ctx context.Context, id string) (string, error) {
	// UUIDs are the only accepted identifiers; never use request paths as filenames.
	if !releaseIDPattern.MatchString(id) {
		return "", errors.New("Ugyldigt valg af udgivelse")
	}
	if err := u.dropStalePrepared(ctx, id); err != nil {
		return "", err
	}
	return u.waitForPreparation(ctx, id, true)
}

func (u *usenetService) waitForPreparation(ctx context.Context, id string, retry bool) (string, error) {
	p, err := u.startPreparation(ctx, id)
	if err != nil {
		return "", err
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-p.done:
	}
	if p.deferred {
		if retry && ctx.Value(measurementCostKey{}) == nil && ctx.Err() == nil {
			// A viewer sharing a declined cache-only request may use their own
			// reserve. The API has confirmed that no submission occurred.
			return u.waitForPreparation(ctx, id, false)
		}
		return "", &prepareFailure{message: errBackgroundDeferred.Error(), skipBlock: true, deferred: true}
	}
	if p.Error != "" {
		return "", &prepareFailure{
			message: preparedErrorMessage(p.Error), safe: p.FallbackSafe, skipBlock: p.SkipBlock,
			dead: p.Failure == failureDead, countable: p.Failure == failureFailed, episodeMissing: p.Failure == failureEpisode,
		}
	}
	if time.Since(p.At) > 24*time.Hour {
		return "", errors.New("Kilden er udløbet. Åbn listen med kilder igen.")
	}
	return p.URL, nil
}

// startPreparation returns the live record for id, creating and persisting a
// new preparation intent when none exists. The intent is written outside u.mu
// after the placeholder is registered, so concurrent requests wait for it.
// maxRecordReadAttempts bounds disk re-reads when unrelated record writes bump
// the service-wide epoch, so sustained activity cannot keep a request looping.
const maxRecordReadAttempts = 16

func (u *usenetService) startPreparation(ctx context.Context, id string) (*preparedStream, error) {
	u.expirePreparedRecords()
	for attempt := 0; ; attempt++ {
		if attempt >= maxRecordReadAttempts {
			return nil, &prepareFailure{message: "Kunne ikke læse klargøringen. Prøv igen.", skipBlock: true}
		}
		// A cancelled player request still starts the background preparation
		// on its first pass (finishPreparation has its own timeout). Only a
		// retry caused by concurrent record activity must stop on cancellation.
		if attempt > 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if err := u.waitRecordRemoval(ctx, id); err != nil {
			return nil, err
		}
		u.mu.Lock()
		if _, removing := u.recordRemoving[id]; removing {
			u.mu.Unlock()
			continue
		}
		if p, ok := u.streams[id]; ok {
			u.mu.Unlock()
			return p, nil
		}
		read := u.beginRecordReadLocked(id)
		u.mu.Unlock()

		raw, err := os.ReadFile(u.recordPath(id))
		if err == nil {
			p := &preparedStream{done: make(chan struct{})}
			if json.Unmarshal(raw, p) != nil {
				u.mu.Lock()
				u.finishRecordReadLocked(id, read)
				u.mu.Unlock()
				return nil, errors.New("Kunne ikke læse klargøringen. Prøv igen.")
			}
			if p.URL == "" && p.Error == "" {
				p.Error = "Klargøringen blev afbrudt. Opdatér listen og prøv igen."
			}
			p.Error = preparedErrorMessage(p.Error)
			close(p.done)
			u.mu.Lock()
			current := u.finishRecordReadLocked(id, read)
			if _, removing := u.recordRemoving[id]; removing {
				u.mu.Unlock()
				continue
			}
			if !current {
				u.mu.Unlock()
				continue
			}
			if existing := u.streams[id]; existing != nil {
				u.mu.Unlock()
				return existing, nil
			}
			u.trimFinishedLocked(1024)
			if len(u.streams) >= 1024 {
				u.mu.Unlock()
				return nil, &prepareFailure{message: "For mange klargøringer på én gang. Prøv igen om lidt.", skipBlock: true}
			}
			u.streams[id] = p
			u.mu.Unlock()
			return p, nil
		}
		if !os.IsNotExist(err) {
			u.mu.Lock()
			u.finishRecordReadLocked(id, read)
			u.mu.Unlock()
			return nil, errors.New("Kunne ikke læse klargøringen. Prøv igen.")
		}

		u.mu.Lock()
		current := u.finishRecordReadLocked(id, read)
		if _, removing := u.recordRemoving[id]; removing {
			u.mu.Unlock()
			continue
		}
		if !current {
			u.mu.Unlock()
			continue
		}
		if existing := u.streams[id]; existing != nil {
			u.mu.Unlock()
			return existing, nil
		}
		u.trimFinishedLocked(1024)
		if len(u.streams) >= 1024 {
			u.mu.Unlock()
			return nil, errors.New("For mange klargøringer på én gang. Prøv igen om lidt.")
		}
		// Persist intent before any grab/upload: an interrupted attempt is not
		// blindly repeated after addon restart. Register the placeholder first so
		// another request waits for it, then write the intent outside u.mu.
		p := &preparedStream{At: time.Now(), done: make(chan struct{})}
		if info := u.choices[id]; info.target.Kind != "" {
			selected := info.target
			p.Target = &selected
			p.Choice = storeChoice(info)
		}
		u.streams[id] = p
		intent := u.queueRecordLocked(id, p)
		u.mu.Unlock()
		if e := u.writeRecord(intent); e != nil {
			u.discardPreparationIntent(id, p, replacementCommitted(e))
			return nil, &prepareFailure{message: "Kunne ikke gemme klargøringen. Prøv igen.", skipBlock: true}
		}
		if meter, _ := ctx.Value(measurementCostKey{}).(*measurementCost); meter != nil {
			meter.state.Store(costUnknown)
		}
		go u.finishPreparation(context.WithoutCancel(ctx), id, p)
		return p, nil
	}
}
