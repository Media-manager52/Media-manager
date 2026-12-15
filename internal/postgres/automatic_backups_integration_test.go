package postgres

import (
	"errors"
	"testing"
	"time"
	"uuid"
)

func TestAutomaticBackupIsQueuedOnlyWhenDueAndOnlyAutomaticOnesArePruned(t *testing.T) {
	store, ctx := isolatedCommissioningStore(t)
	now := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)

	first, err := store.QueueAutomaticBackup(ctx, now, 20*time.Hour, 6*time.Hour)
	if err != nil || !first.Automatic {
		t.Fatalf("first automatic backup=%+v err=%v", first, err)
	}
	// One is queued already: nothing more until it finishes.
	if _, err := store.QueueAutomaticBackup(ctx, now.Add(time.Minute), 20*time.Hour, 6*time.Hour); !errors.Is(err, ErrBackupInProgress) {
		t.Fatalf("second while queued err=%v", err)
	}
	if err := store.StartBackup(ctx, first.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.FailBackup(ctx, first.ID, "database dump failed", now); err != nil {
		t.Fatal(err)
	}
	// A failed automatic attempt is retried only after the retry gap.
	if _, err := store.QueueAutomaticBackup(ctx, now.Add(time.Hour), 20*time.Hour, 6*time.Hour); !errors.Is(err, ErrBackupNotDue) {
		t.Fatalf("retry too soon err=%v", err)
	}
	retry, err := store.QueueAutomaticBackup(ctx, now.Add(7*time.Hour), 20*time.Hour, 6*time.Hour)
	if err != nil {
		t.Fatalf("retry after gap err=%v", err)
	}
	completeTestBackup(t, store, retry.ID, now.Add(7*time.Hour))
	// A verified backup younger than the gap (the owner's counts too) holds the next one.
	if _, err := store.QueueAutomaticBackup(ctx, now.Add(20*time.Hour), 20*time.Hour, 6*time.Hour); !errors.Is(err, ErrBackupNotDue) {
		t.Fatalf("not yet due err=%v", err)
	}
	owner, err := store.CreateBackup(ctx, now.Add(25*time.Hour))
	if err != nil || owner.Automatic {
		t.Fatalf("owner backup=%+v err=%v", owner, err)
	}
	completeTestBackup(t, store, owner.ID, now.Add(25*time.Hour))
	if _, err := store.QueueAutomaticBackup(ctx, now.Add(30*time.Hour), 20*time.Hour, 6*time.Hour); !errors.Is(err, ErrBackupNotDue) {
		t.Fatalf("owner backup must hold the automatic one err=%v", err)
	}

	// Ten more daily automatic backups: with 3 daily + 1 weekly kept, the
	// oldest automatic ones are listed and the owner's never is.
	day := now.Add(48 * time.Hour)
	for i := 0; i < 10; i++ {
		item, err := store.QueueAutomaticBackup(ctx, day, 20*time.Hour, 6*time.Hour)
		if err != nil {
			t.Fatalf("day %d err=%v", i, err)
		}
		completeTestBackup(t, store, item.ID, day)
		day = day.Add(24 * time.Hour)
	}
	prune, err := store.AutomaticBackupsToPrune(ctx, 3, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(prune) == 0 {
		t.Fatal("old automatic backups must be listed")
	}
	for _, item := range prune {
		if !item.Automatic || item.ID == owner.ID {
			t.Fatalf("listed a backup that is not automatic: %+v", item)
		}
	}
	listed, err := store.ListBackups(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	automatic := 0
	for _, item := range listed {
		if item.Automatic {
			automatic++
		}
		if item.ID == owner.ID && item.Automatic {
			t.Fatal("the owner's backup is shown as automatic")
		}
	}
	// 11 verified automatic backups (one failed): the newest 3 (week 51) and
	// the newest of week 50 stay; the other 7 are listed.
	if automatic != 12 || len(prune) != 7 {
		t.Fatalf("automatic=%d prune=%d", automatic, len(prune))
	}
}

func completeTestBackup(t *testing.T, store *Store, id uuid.UUID, at time.Time) {
	t.Helper()
	if err := store.StartBackup(t.Context(), id, at); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteBackup(t.Context(), id, id.String()+".mmbackup", 10, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", CurrentSchemaVersion, at); err != nil {
		t.Fatal(err)
	}
}

// A failed or still unverified automatic backup must not take a retention slot
// and push a verified backup out of the newest seven.
func TestAutomaticBackupsToPruneIgnoresFailedAndUnverifiedBackups(t *testing.T) {
	store, ctx := isolatedCommissioningStore(t)
	now := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	failed, err := store.QueueAutomaticBackup(ctx, now, 20*time.Hour, 6*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StartBackup(ctx, failed.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.FailBackup(ctx, failed.ID, "database dump failed", now); err != nil {
		t.Fatal(err)
	}
	day := now.Add(24 * time.Hour)
	var verified []uuid.UUID
	for i := 0; i < 8; i++ {
		item, err := store.QueueAutomaticBackup(ctx, day, 20*time.Hour, 6*time.Hour)
		if err != nil {
			t.Fatalf("day %d err=%v", i, err)
		}
		completeTestBackup(t, store, item.ID, day)
		verified = append(verified, item.ID)
		day = day.Add(24 * time.Hour)
	}
	pending, err := store.QueueAutomaticBackup(ctx, day, 20*time.Hour, 6*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	prune, err := store.AutomaticBackupsToPrune(ctx, 7, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(prune) != 1 || prune[0].ID != verified[0] || prune[0].ID == failed.ID || prune[0].ID == pending.ID {
		t.Fatalf("prune=%+v want only oldest verified %s", prune, verified[0])
	}
}
