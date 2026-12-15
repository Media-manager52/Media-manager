package backups

import (
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres"
)

func TestPruneAutomaticRemovesOnlyAutomaticBackupFiles(t *testing.T) {
	directory := t.TempDir()
	automatic, owner, odd := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, name := range []string{automatic.String() + ".mmbackup", owner.String() + ".mmbackup", "other.mmbackup"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	service := &Service{Directory: directory}
	removed, err := service.PruneAutomatic([]postgres.BackupRecord{
		{ID: automatic, State: "verified", Filename: automatic.String() + ".mmbackup", Automatic: true},
		{ID: owner, State: "verified", Filename: owner.String() + ".mmbackup"},
		{ID: odd, State: "verified", Filename: "other.mmbackup", Automatic: true},
		{ID: uuid.NewV7(), State: "verified", Filename: "../escape.mmbackup", Automatic: true},
		{ID: uuid.NewV7(), State: "verified", Filename: uuid.NewV7().String() + ".mmbackup", Automatic: true},
	})
	if err != nil || removed != 1 {
		t.Fatalf("removed=%d err=%v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(directory, automatic.String()+".mmbackup")); !os.IsNotExist(err) {
		t.Fatal("the automatic backup's file must be removed")
	}
	for _, name := range []string{owner.String() + ".mmbackup", "other.mmbackup"} {
		if _, err := os.Stat(filepath.Join(directory, name)); err != nil {
			t.Fatalf("%s must stay: %v", name, err)
		}
	}
}

// A failed or unverified record is never allowed to delete a backup file, even
// when it names the file of a verified backup.
func TestPruneAutomaticNeverDeletesFilesForFailedOrUnverifiedRecords(t *testing.T) {
	directory := t.TempDir()
	verified, failed, queued, running := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, id := range []uuid.UUID{verified, failed, queued, running} {
		if err := os.WriteFile(filepath.Join(directory, id.String()+".mmbackup"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	service := &Service{Directory: directory}
	removed, err := service.PruneAutomatic([]postgres.BackupRecord{
		{ID: failed, State: "failed", Filename: failed.String() + ".mmbackup", Automatic: true},
		{ID: queued, State: "queued", Filename: queued.String() + ".mmbackup", Automatic: true},
		{ID: running, State: "running", Filename: running.String() + ".mmbackup", Automatic: true},
		{ID: verified, State: "failed", Filename: verified.String() + ".mmbackup", Automatic: true},
	})
	if err != nil || removed != 0 {
		t.Fatalf("removed=%d err=%v", removed, err)
	}
	for _, id := range []uuid.UUID{verified, failed, queued, running} {
		if _, err := os.Stat(filepath.Join(directory, id.String()+".mmbackup")); err != nil {
			t.Fatalf("file for %s must stay: %v", id, err)
		}
	}
}

func TestPruneAutomaticRefusesSymlinksLeavingTheDirectory(t *testing.T) {
	parent := t.TempDir()
	directory := filepath.Join(parent, "backups")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "outside.mmbackup")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := uuid.NewV7()
	link := filepath.Join(directory, id.String()+".mmbackup")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	service := &Service{Directory: directory}
	removed, err := service.PruneAutomatic([]postgres.BackupRecord{
		{ID: id, State: "verified", Filename: id.String() + ".mmbackup", Automatic: true},
	})
	if err != nil || removed != 0 {
		t.Fatalf("removed=%d err=%v", removed, err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink link info=%v err=%v", info, err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file must stay: %v", err)
	}
}
