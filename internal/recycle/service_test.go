package recycle

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/postgres"
)

type fakeRecycleStore struct {
	entry        postgres.RecycleEntry
	retained     bool
	restored     bool
	awaitingPlex bool
	purged       bool
	failedDetail string
}

func (f *fakeRecycleStore) LoadRecycleEntry(_ context.Context, _ uuid.UUID) (postgres.RecycleEntry, error) {
	return f.entry, nil
}
func (f *fakeRecycleStore) MarkRecycleRetained(_ context.Context, _ uuid.UUID, _ time.Time) error {
	f.retained = true
	return nil
}
func (f *fakeRecycleStore) MarkRecycleRestored(_ context.Context, _ postgres.RecycleEntry, _ time.Time) error {
	f.restored = true
	return nil
}
func (f *fakeRecycleStore) FailAdoptedRestore(_ context.Context, _ uuid.UUID, detail string, _ time.Time) error {
	f.failedDetail = detail
	return nil
}
func (f *fakeRecycleStore) MarkAdoptedRestoreAwaitingPlex(_ context.Context, _ uuid.UUID, _ time.Time) error {
	f.awaitingPlex = true
	return nil
}
func (f *fakeRecycleStore) MarkRecyclePurged(_ context.Context, _ uuid.UUID, _ time.Time) error {
	f.purged = true
	return nil
}

// TestRecycleMoveRestoreAndPurgeRequireExactTargetAndFingerprint proves S03
// for internal/recycle: destructive link and real-file moves, restores, and
// purges verify the exact recorded target or size/mtime fingerprint and never
// touch real media behind a symlink.
func TestRecycleMoveRestoreAndPurgeRequireExactTargetAndFingerprint(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	altmount := t.TempDir()

	// Real media behind symlink must remain untouched across move, restore, and purge.
	realMedia := filepath.Join(altmount, "movie.mkv")
	if err := os.WriteFile(realMedia, []byte("precious-altmount-media"), 0o644); err != nil {
		t.Fatal(err)
	}
	origLink := filepath.Join(root, "Movie (2025)", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(origLink), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realMedia, origLink); err != nil {
		t.Fatal(err)
	}

	// Wrong expected target must fail closed without touching link or real media.
	wrongTargetStore := &fakeRecycleStore{entry: postgres.RecycleEntry{
		ID:               uuid.NewV7(),
		State:            "planned",
		EntryKind:        "link",
		DestinationRoot:  root,
		OriginalRelative: "Movie (2025)/movie.mkv",
		RecycleRelative:  ".mm-recycle/movie.mkv",
		ExpectedTarget:   filepath.Join(altmount, "other.mkv"),
	}}
	svc := &Service{Store: wrongTargetStore}
	if err := svc.HandleMove(ctx, postgres.OutboxEvent{AggregateID: wrongTargetStore.entry.ID}); !errors.Is(err, library.ErrCollision) {
		t.Fatalf("HandleMove with wrong target err = %v, want ErrCollision", err)
	}
	if wrongTargetStore.retained {
		t.Fatal("MarkRecycleRetained called despite target mismatch")
	}

	// Exact target succeeds: move -> restore -> move -> purge.
	linkStore := &fakeRecycleStore{entry: postgres.RecycleEntry{
		ID:               uuid.NewV7(),
		State:            "planned",
		EntryKind:        "link",
		DestinationRoot:  root,
		OriginalRelative: "Movie (2025)/movie.mkv",
		RecycleRelative:  ".mm-recycle/movie.mkv",
		ExpectedTarget:   realMedia,
	}}
	svc = &Service{Store: linkStore}
	if err := svc.HandleMove(ctx, postgres.OutboxEvent{AggregateID: linkStore.entry.ID}); err != nil {
		t.Fatalf("HandleMove(link): %v", err)
	}
	if !linkStore.retained {
		t.Fatal("expected MarkRecycleRetained")
	}

	linkStore.entry.State = "restore_planned"
	if err := svc.HandleRestore(ctx, postgres.OutboxEvent{AggregateID: linkStore.entry.ID}); err != nil {
		t.Fatalf("HandleRestore(link): %v", err)
	}
	if !linkStore.restored {
		t.Fatal("expected MarkRecycleRestored")
	}

	// Move back and purge symlink; real media behind symlink must still exist.
	linkStore.entry.State = "planned"
	if err := svc.HandleMove(ctx, postgres.OutboxEvent{AggregateID: linkStore.entry.ID}); err != nil {
		t.Fatalf("HandleMove(link 2): %v", err)
	}
	linkStore.entry.State = "purge_planned"
	if err := svc.HandlePurge(ctx, postgres.OutboxEvent{AggregateID: linkStore.entry.ID}); err != nil {
		t.Fatalf("HandlePurge(link): %v", err)
	}
	if !linkStore.purged {
		t.Fatal("expected MarkRecyclePurged")
	}
	if data, err := os.ReadFile(realMedia); err != nil || string(data) != "precious-altmount-media" {
		t.Fatalf("real media behind symlink was modified or removed: err=%v data=%q", err, string(data))
	}

	// Real-file operations require exact size & mtime fingerprint and reject missing metadata.
	adoptedPath := filepath.Join(root, "Adopted (2024)", "adopted.mkv")
	if err := os.MkdirAll(filepath.Dir(adoptedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(adoptedPath, []byte("adopted-video"), 0o644); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(adoptedPath)
	if err != nil {
		t.Fatal(err)
	}
	size := stat.Size()
	modNS := stat.ModTime().UnixNano()
	wrongSize := size + 1

	missingMetaStore := &fakeRecycleStore{entry: postgres.RecycleEntry{
		ID:               uuid.NewV7(),
		State:            "planned",
		EntryKind:        "real_file",
		DestinationRoot:  root,
		OriginalRelative: "Adopted (2024)/adopted.mkv",
		RecycleRelative:  ".mm-recycle/adopted.mkv",
	}}
	if err := (&Service{Store: missingMetaStore}).HandleMove(ctx, postgres.OutboxEvent{}); !errors.Is(err, postgres.ErrConcurrentModification) {
		t.Fatalf("HandleMove(real_file without fingerprint) = %v, want ErrConcurrentModification", err)
	}

	wrongSizeStore := &fakeRecycleStore{entry: postgres.RecycleEntry{
		ID:                uuid.NewV7(),
		State:             "planned",
		EntryKind:         "real_file",
		DestinationRoot:   root,
		OriginalRelative:  "Adopted (2024)/adopted.mkv",
		RecycleRelative:   ".mm-recycle/adopted.mkv",
		ExpectedSize:      &wrongSize,
		ExpectedModTimeNS: &modNS,
	}}
	if err := (&Service{Store: wrongSizeStore}).HandleMove(ctx, postgres.OutboxEvent{}); !errors.Is(err, library.ErrCollision) {
		t.Fatalf("HandleMove(real_file wrong size) = %v, want ErrCollision", err)
	}

	realStore := &fakeRecycleStore{entry: postgres.RecycleEntry{
		ID:                uuid.NewV7(),
		State:             "planned",
		EntryKind:         "real_file",
		Purpose:           "upgrade_displacement",
		DestinationRoot:   root,
		OriginalRelative:  "Adopted (2024)/adopted.mkv",
		RecycleRelative:   ".mm-recycle/adopted.mkv",
		ExpectedSize:      &size,
		ExpectedModTimeNS: &modNS,
	}}
	svc = &Service{Store: realStore}
	if err := svc.HandleMove(ctx, postgres.OutboxEvent{}); err != nil {
		t.Fatalf("HandleMove(real_file): %v", err)
	}
	// Idempotent no-op when state already transitioned.
	realStore.entry.State = "retained"
	if err := svc.HandleMove(ctx, postgres.OutboxEvent{}); err != nil {
		t.Fatalf("HandleMove(retained no-op): %v", err)
	}

	// Restore collision records FailAdoptedRestore instead of overwriting.
	if err := os.WriteFile(adoptedPath, []byte("conflicting-file"), 0o644); err != nil {
		t.Fatal(err)
	}
	realStore.entry.State = "restore_planned"
	if err := svc.HandleRestore(ctx, postgres.OutboxEvent{}); err != nil {
		t.Fatalf("HandleRestore(real_file collision): %v", err)
	}
	if realStore.failedDetail == "" || realStore.awaitingPlex {
		t.Fatalf("expected FailAdoptedRestore on collision, got detail=%q awaiting=%v", realStore.failedDetail, realStore.awaitingPlex)
	}
	_ = os.Remove(adoptedPath)

	// Clean restore moves file back and awaits Plex confirmation.
	realStore.failedDetail = ""
	if err := svc.HandleRestore(ctx, postgres.OutboxEvent{}); err != nil {
		t.Fatalf("HandleRestore(real_file): %v", err)
	}
	if !realStore.awaitingPlex {
		t.Fatal("expected MarkAdoptedRestoreAwaitingPlex")
	}

	// Move back and purge with exact fingerprint.
	realStore.entry.State = "planned"
	if err := svc.HandleMove(ctx, postgres.OutboxEvent{}); err != nil {
		t.Fatalf("HandleMove(real_file 2): %v", err)
	}
	realStore.entry.State = "purge_planned"
	if err := svc.HandlePurge(ctx, postgres.OutboxEvent{}); err != nil {
		t.Fatalf("HandlePurge(real_file): %v", err)
	}
	if !realStore.purged {
		t.Fatal("expected MarkRecyclePurged for real file")
	}
}
