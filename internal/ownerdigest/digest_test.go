package ownerdigest

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeSource struct {
	reports []Report
	actions []Action
	since   time.Time
	until   time.Time
	calls   int
}

func (source *fakeSource) OwnerDigest(_ context.Context, since, until time.Time) ([]Report, []Action, error) {
	source.calls++
	source.since, source.until = since, until
	return source.reports, source.actions, nil
}

type fakeNotifier struct {
	digests []Digest
	times   []time.Time
}

func (notifier *fakeNotifier) Notify(_ context.Context, digest Digest, at time.Time) error {
	notifier.digests = append(notifier.digests, digest)
	notifier.times = append(notifier.times, at)
	return nil
}

func TestSendSkipsWhenNothingNew(t *testing.T) {
	source := &fakeSource{}
	notifier := &fakeNotifier{}
	now := time.Date(2026, 12, 15, 7, 0, 0, 0, time.UTC)
	service := &Service{Source: source, Notifier: notifier, Now: func() time.Time { return now }}
	if err := service.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.digests) != 0 || source.calls != 1 {
		t.Fatalf("digests=%d source calls=%d, want none", len(notifier.digests), source.calls)
	}
	if source.until.Sub(source.since) != 24*time.Hour || !source.until.Equal(now) {
		t.Fatalf("window=%v..%v, want last 24h", source.since, source.until)
	}
}

func TestSendBuildsPlainDanishDigestOncePerDay(t *testing.T) {
	source := &fakeSource{
		reports: []Report{{
			Title: "Frost", Category: "danish_audio", Message: "Ingen dansk lyd", Viewer: "Liv", Season: 1, Episode: 2,
			CreatedAt: time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC),
		}},
		actions: []Action{{
			ReportTitle: "Frost", Category: "danish_audio", Kind: "ban_release", Status: "applied",
			Release:   "Frost.2013.ENGLISH.1080p",
			Detail:    "Udgaven har ingen dansk tale og er skjult for denne titel, indtil du fortryder.",
			CreatedAt: time.Date(2026, 12, 15, 2, 1, 0, 0, time.UTC),
		}},
	}
	notifier := &fakeNotifier{}
	now := time.Date(2026, 12, 15, 7, 0, 0, 0, time.UTC)
	service := &Service{Source: source, Notifier: notifier, Now: func() time.Time { return now }}
	if err := service.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.digests) != 1 {
		t.Fatalf("digests=%d, want 1", len(notifier.digests))
	}
	digest := notifier.digests[0]
	for _, want := range []string{
		"Daglig oversigt fra Media Manager",
		"Nye fejlrapporter det seneste døgn (1)",
		"Frost S1E2 (Mangler dansk tale) fra Liv: Ingen dansk lyd",
		"Automatiske handlinger det seneste døgn (1)",
		"Frost: Udgaven har ingen dansk tale",
	} {
		if !strings.Contains(digest.Title+"\n"+digest.Body, want) {
			t.Fatalf("digest missing %q:\n%s\n%s", want, digest.Title, digest.Body)
		}
	}
	if digest.Reports != 1 || digest.Actions != 1 || !digest.Since.Equal(now.Add(-24*time.Hour)) || !digest.Until.Equal(now) {
		t.Fatalf("digest=%+v", digest)
	}

	// Same local day: still one notification.
	now = now.Add(2 * time.Hour)
	if err := service.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.digests) != 1 || source.calls != 1 {
		t.Fatalf("same day digests=%d source calls=%d, want 1", len(notifier.digests), source.calls)
	}

	// Next local day: new reports get another digest.
	now = now.Add(24 * time.Hour)
	if err := service.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.digests) != 2 || source.calls != 2 {
		t.Fatalf("next day digests=%d source calls=%d, want 2", len(notifier.digests), source.calls)
	}
}

func TestBuildUsesFallbackWhenActionDetailIsEmpty(t *testing.T) {
	digest, ok := Build(nil, []Action{{ReportTitle: "Frost", Kind: "language_check", Status: "no_change"}})
	if !ok || !strings.Contains(digest.Body, "Frost: Målingen viste dansk tale") {
		t.Fatalf("digest=%+v ok=%t", digest, ok)
	}
	if _, ok := Build(nil, nil); ok {
		t.Fatal("empty digest must not be sent")
	}
}
