package ownerdigest

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
)

// Source reads reports and self-healing actions in a time window.
type Source interface {
	OwnerDigest(ctx context.Context, since, until time.Time) ([]Report, []Action, error)
}

// Notifier delivers one digest through the existing notification
// destinations.
type Notifier interface {
	Notify(ctx context.Context, digest Digest, at time.Time) error
}

// Service builds and sends the owner's daily digest.
type Service struct {
	Source   Source
	Notifier Notifier
	Now      func() time.Time

	mu      sync.Mutex
	lastDay string
}

// NewService wires the production source and notification destinations.
func NewService(store *postgres.Store) *Service {
	return &Service{
		Source:   store,
		Notifier: StoreNotifier{Store: store},
		Now:      time.Now,
	}
}

// Send checks the last 24 hours and sends at most one digest per local day,
// only when there is something new.
func (s *Service) Send(ctx context.Context) error {
	if s == nil || s.Source == nil || s.Notifier == nil {
		return nil
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	now = now.UTC()
	day := digestDay(now)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastDay == day {
		return nil
	}
	since := now.Add(-24 * time.Hour)
	reports, actions, err := s.Source.OwnerDigest(ctx, since, now)
	if err != nil {
		return err
	}
	digest, ok := Build(reports, actions)
	if !ok {
		return nil
	}
	digest.Since, digest.Until = since, now
	if err := s.Notifier.Notify(ctx, digest, now); err != nil {
		return err
	}
	s.lastDay = day
	return nil
}

var copenhagen = func() *time.Location {
	if location, err := time.LoadLocation("Europe/Copenhagen"); err == nil {
		return location
	}
	return time.UTC
}()

func digestDay(now time.Time) string {
	return now.In(copenhagen).Format("2006-01-02")
}

// StoreNotifier records the digest as an audit event so the existing
// notification destinations receive it through the normal delivery queue.
// ClaimOwnerNoticeSend deduplicates it across processes per local day.
type StoreNotifier struct {
	Store *postgres.Store
}

// Notify queues one digest through the store's notification destinations.
func (notifier StoreNotifier) Notify(ctx context.Context, digest Digest, at time.Time) error {
	if notifier.Store == nil || notifier.Store.Pool == nil {
		return nil
	}
	detail, err := json.Marshal(digest)
	if err != nil {
		return err
	}
	_, err = notifier.Store.ClaimOwnerNoticeSend(ctx, DigestNoticeKey, digestDay(at), at, DigestAction, detail, "owner_digest", "")
	return err
}
